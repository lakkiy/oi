package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lakkiy/oi/internal/provider"
)

func TestConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OI_HOME", dir)
	t.Setenv("OI_MODEL", "override/name:high")
	t.Setenv("OPENAI_API_KEY", "")
	b := []byte(`{"model":"other/default","providers":{"override":{"type":"openai-responses","base_url":"https://example.invalid/v1"}}}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	spec, p, err := c.Resolve(c.Model)
	if err != nil || spec.Effort != "high" || p.APIKey != "" || p.BaseURL != "https://example.invalid/v1" {
		t.Fatal("bad override")
	}
	if _, _, err = c.Resolve("openai/example"); err == nil {
		t.Fatal("missing key accepted")
	}
	if _, ok := c.Cost(c.Model, provider.Usage{}); ok {
		t.Fatal("invented cost")
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"bad_field":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestTerminalModelSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OI_HOME", dir)
	t.Setenv("OI_MODEL", "")
	settings := `{
		"providers": {
			"proxy": {"type": "openai-responses", "reasoning_summary": false},
			"other": {"type": "openai-responses", "reasoning_summary": true}
		},
		"context_windows": {"proxy/team/model": 128000, "proxy/qwen:8b": 32000, "proxy/gpt-6.3-astra": 1000000}
	}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Providers["openai"].ReasoningSummary != nil {
		t.Error("missing setting should leave the effort-based default intact")
	}
	for name, want := range map[string]bool{"proxy": false, "other": true} {
		if got := c.Providers[name].ReasoningSummary; got == nil || *got != want {
			t.Errorf("%s summary override, want %t", name, want)
		}
	}
	for name, want := range map[string]int{
		"proxy/team/model:high":    128000,
		"proxy/team/model":         128000,
		"proxy/qwen:8b":            32000,
		"proxy/gpt-6.3-astra:high": 1000000,
		"other/gpt-6.3-astra:high": 272000,
		"other/team/model":         0,
		"proxy/unknown":            0,
		"malformed":                0,
	} {
		if got := c.Window(name); got != want {
			t.Errorf("Window(%q) = %d, want %d", name, got, want)
		}
	}
}
