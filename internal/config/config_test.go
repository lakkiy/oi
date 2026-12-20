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
