// Package config reads user-owned settings. A project cannot override
// the endpoint to which a user's credentials are sent.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/lakkiy/oi/internal/provider"
)

type Connection struct {
	key              string
	Models           []string `json:"models,omitempty"`
	Type             string   `json:"type"`
	BaseURL          string   `json:"base_url"`
	KeyEnv           string   `json:"api_key_env"`
	ReasoningSummary *bool    `json:"reasoning_summary,omitempty"`
}

type Telegram struct {
	TokenEnv string  `json:"token_env"`
	Allowed  []int64 `json:"allowed_users"`
	Bash     bool    `json:"bash"`
}

type Price struct {
	Input  float64 `json:"input"`
	Cached float64 `json:"cached"`
	Output float64 `json:"output"`
}

type Config struct {
	Home           string                `json:"-"`
	Model          string                `json:"model"`
	Providers      map[string]Connection `json:"providers"`
	Prices         map[string]Price      `json:"prices,omitempty"`
	Telegram       Telegram              `json:"telegram"`
	ContextWindows map[string]int        `json:"context_windows,omitempty"`
	MaxSteps       int                   `json:"max_steps"`
	Bash           bool                  `json:"bash"`
}

func Load() (Config, error) {
	home := os.Getenv("OI_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return Config{}, err
		}
		home = filepath.Join(dir, ".oi")
	}
	if !filepath.IsAbs(home) {
		return Config{}, errors.New("OI_HOME must be absolute")
	}
	c := Config{Home: home, Bash: true, MaxSteps: 50, Telegram: Telegram{TokenEnv: "OI_TELEGRAM_TOKEN"},
		Providers: map[string]Connection{"openai": {Type: "openai-responses", BaseURL: "https://api.openai.com/v1", KeyEnv: "OPENAI_API_KEY"}}}
	path := filepath.Join(home, "config.json")
	data, err := os.ReadFile(path)
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF {
			return Config{}, fmt.Errorf("invalid settings in %s (check JSON and field names)", path)
		}
	} else if !os.IsNotExist(err) {
		return Config{}, err
	}
	if c.MaxSteps < 1 {
		return Config{}, errors.New("max_steps must be positive")
	}
	if v := os.Getenv("OI_MODEL"); v != "" {
		c.Model = v
	}
	if err := c.loadLogins(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) Resolve(name string) (provider.ModelSpec, provider.Config, error) {
	var empty provider.Config
	if name == "" {
		return provider.ModelSpec{}, empty, fmt.Errorf("choose a model with -m provider/model or set model in %s", filepath.Join(c.Home, "config.json"))
	}
	spec, err := provider.ParseModel(name)
	if err != nil {
		return spec, empty, err
	}
	conn, ok := c.Providers[spec.Provider]
	if !ok {
		return spec, empty, fmt.Errorf("unknown provider %q in %s", spec.Provider, filepath.Join(c.Home, "config.json"))
	}
	if conn.BaseURL == "" || (conn.Type != "openai-responses" && conn.Type != "openai-chat") {
		return spec, empty, fmt.Errorf("check type and base_url for provider %s", spec.Provider)
	}
	cfg := provider.Config{Type: conn.Type, BaseURL: conn.BaseURL, APIKey: conn.key}
	if cfg.APIKey == "" && conn.KeyEnv != "" {
		cfg.APIKey = strings.TrimSpace(os.Getenv(conn.KeyEnv))
		if cfg.APIKey == "" {
			return spec, empty, fmt.Errorf("set %s for provider %s", conn.KeyEnv, spec.Provider)
		}
	}
	return spec, cfg, nil
}

func (c Config) Secrets() []string {
	names := []string{c.Telegram.TokenEnv}
	for _, p := range c.Providers {
		names = append(names, p.KeyEnv)
	}
	return names
}

func (c Config) Cost(model string, u provider.Usage) (float64, bool) {
	spec, err := provider.ParseModel(model)
	if err != nil {
		return 0, false
	}
	rate, ok := c.Prices[spec.Provider+"/"+spec.Model]
	return (float64(max(0, u.Input-u.Cached))*rate.Input + float64(u.Cached)*rate.Cached + float64(u.Output)*rate.Output) / 1e6, ok
}

func (c Config) Window(name string) int {
	spec, err := provider.ParseModel(name)
	if err != nil {
		return 0
	}
	if limit, ok := c.ContextWindows[spec.Provider+"/"+spec.Model]; ok {
		return limit
	}
	// Use the default context window from the Codex model catalog. The
	// maximum available with an extended-context configuration can differ.
	if spec.Model == "gpt-6.3-astra" {
		return 272000
	}
	return 0
}
