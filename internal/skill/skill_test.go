package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectSkill(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	for _, root := range []string{filepath.Join(home, "skills"), filepath.Join(ws, ".agents", "skills")} {
		dir := filepath.Join(root, "commit-message")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: commit-message\ndescription: write a message\n---\n"+root), 0600); err != nil {
			t.Fatal(err)
		}
	}
	skills := Discover(home, ws)
	if len(skills) != 1 || skills[0].Description != "write a message" {
		t.Fatal(skills)
	}
	text, err := skills[0].Expand("/commit-message scope")
	if err != nil || !strings.Contains(text, ws) || !strings.Contains(text, "scope") || strings.Contains(text, home) {
		t.Fatal(err, text)
	}
}
