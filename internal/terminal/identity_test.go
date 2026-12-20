package terminal

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIdentity(t *testing.T) {
	env := map[string]string{"OI_SHELL_ID": "a", "TMUX_PANE": "%3", "TMUX": "/tmp/socket,12,0", "TERM_SESSION_ID": "abc"}
	id := func(interactive bool) string {
		return identity(func(key string) string { return env[key] }, interactive, func() string { return "parent" })
	}
	if got := id(true); got != "shell:a" {
		t.Fatal(got)
	}
	delete(env, "OI_SHELL_ID")
	a := id(true)
	env["TMUX_PANE"] = "%4"
	if got := id(true); got == a || got == "" {
		t.Fatal("panes collided", got)
	}
	delete(env, "TMUX_PANE")
	if got := id(true); got != "TERM_SESSION_ID:abc" {
		t.Fatal(got)
	}
	if got := id(false); got != "" {
		t.Fatal("noninteractive process adopted a binding", got)
	}
	delete(env, "TERM_SESSION_ID")
	if got := id(true); got != "parent" {
		t.Fatal(got)
	}
	env["CI"] = "true"
	if got := id(true); got != "" {
		t.Fatal("CI adopted a binding", got)
	}
}

func TestWorkspace(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if got := Workspace(sub); got != sub {
		t.Fatal(got)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := Workspace(sub); got != root {
		t.Fatal(got)
	}
	wt := filepath.Dir(sub)
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: elsewhere\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := Workspace(sub); got != wt {
		t.Fatal(got)
	}
}
