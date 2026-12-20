package config

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var providerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func ValidName(name string) bool {
	return providerName.MatchString(name) && name != "custom" && !strings.HasSuffix(name, ".")
}

func (c Config) LoginNames() []string {
	names := []string{"openrouter", "deepseek", "custom"}
	var custom []string
	for name := range c.Providers {
		if ValidName(name) && !slices.Contains(names, name) {
			custom = append(custom, name)
		}
	}
	slices.Sort(custom)
	return append(names, custom...)
}

func (c Config) ConnectionFor(name string) Connection {
	if conn, ok := c.Providers[name]; ok {
		return conn
	}
	switch name {
	case "openrouter":
		return Connection{BaseURL: "https://openrouter.ai/api/v1", Type: "openai-chat", KeyEnv: "OPENROUTER_API_KEY"}
	case "deepseek":
		return Connection{BaseURL: "https://api.deepseek.com/v1", Type: "openai-chat", KeyEnv: "DEEPSEEK_API_KEY"}
	}
	return Connection{}
}

func ValidateURL(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("expected an HTTP(S) base URL without credentials, query or fragment")
	}
	return nil
}

// Keep the credential and its destination together. An edit to config.json
// must never redirect a saved key to another endpoint.
type loginRecord struct {
	Connection
	Token   string         `json:"api_key"`
	Windows map[string]int `json:"context_windows,omitempty"`
}

func (c *Config) applyLogin(name string, r loginRecord) error {
	if !ValidName(name) || ValidateURL(r.BaseURL) != nil || r.Type != "openai-chat" && r.Type != "openai-responses" ||
		r.Token == "" || strings.IndexFunc(r.Token, unicode.IsSpace) >= 0 || strings.IndexFunc(r.Token, unicode.IsControl) >= 0 {
		return errors.New("invalid login settings")
	}
	if c.Providers == nil {
		c.Providers = map[string]Connection{}
	}
	r.Connection.key = r.Token
	c.Providers[name] = r.Connection
	for model, n := range r.Windows {
		if c.ContextWindows == nil {
			c.ContextWindows = map[string]int{}
		}
		if _, exists := c.ContextWindows[name+"/"+model]; !exists {
			c.ContextWindows[name+"/"+model] = n
		}
	}
	return nil
}

func (c *Config) loadLogins() error {
	dir := filepath.Join(c.Home, "logins")
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, file := range files {
		name, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !file.Type().IsRegular() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			return err
		}
		var record loginRecord
		if json.Unmarshal(data, &record) != nil || c.applyLogin(name, record) != nil {
			return errors.New("invalid provider login in " + dir)
		}
	}
	return nil
}

func (c *Config) Login(name string, conn Connection, key string) error {
	record := loginRecord{Connection: conn, Token: strings.TrimSpace(key)}
	dir := filepath.Join(c.Home, "logins")
	path := filepath.Join(dir, name+".json")
	var tmp Config
	if err := tmp.applyLogin(name, record); err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil {
		var previous loginRecord
		if json.Unmarshal(old, &previous) == nil && previous.BaseURL == conn.BaseURL {
			record.Windows = previous.Windows
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".login-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(record)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	return c.applyLogin(name, record)
}
