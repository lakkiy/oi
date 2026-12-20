package config

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCustomLoginsAndDiscovery(t *testing.T) {
	t.Setenv("OI_HOME", t.TempDir())
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OI_MODEL", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer local-placeholder" || r.URL.Path != "/v1/models" {
			t.Error("wrong request")
		}
		fmt.Fprint(w, `{"data":[{"id":"family/a"},{"id":"bad name"},{"id":"family/a"},{"id":"b:8b"}]}`)
	}))
	defer srv.Close()
	for _, name := range []string{"mycodex", "mygrok"} {
		err = c.Login(name, Connection{Type: "openai-responses", BaseURL: srv.URL + "/v1"}, "local-placeholder")
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Stat(filepath.Join(c.Home, "logins", name+".json"))
		if err != nil || runtime.GOOS != "windows" && f.Mode().Perm() != 0600 {
			t.Fatal("insecure login file")
		}
	}
	c, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	names := c.LoginNames()
	for _, id := range []string{"openrouter", "deepseek", "custom", "mycodex", "mygrok"} {
		if !slices.Contains(names, id) {
			t.Fatal(names)
		}
	}
	if c.ConnectionFor("deepseek").Type != "openai-chat" || c.ConnectionFor("openrouter").BaseURL != "https://openrouter.ai/api/v1" {
		t.Fatal("preset endpoints")
	}
	if b, _ := json.Marshal(c); strings.Contains(string(b), "local-placeholder") {
		t.Fatal("credential in config")
	}
	got, err := c.DiscoverAll(t.Context())
	if err != nil || !slices.Equal(got, []string{"mycodex/b:8b", "mycodex/family/a", "mygrok/b:8b", "mygrok/family/a"}) {
		t.Fatal(got, err)
	}
	if err := c.Login("../bad", c.ConnectionFor("deepseek"), "placeholder"); err == nil {
		t.Fatal("unsafe name")
	}
	if err := c.Login("mygrok", c.ConnectionFor("mygrok"), "updated"); err != nil {
		t.Fatal(err)
	}
	_, conn, err := c.Resolve("mygrok/b:8b")
	if err != nil || conn.APIKey != "updated" {
		t.Fatal("relogin failed")
	}
}
