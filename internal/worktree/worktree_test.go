package worktree

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func repo(t *testing.T) (string, func(...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git unavailable")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		for _, kv := range cmd.Environ() {
			if !strings.HasPrefix(kv, "GIT_") {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("config", "user.name", "oi")
	run("config", "user.email", "oi@example.invalid")
	return dir, run
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestWorktree(t *testing.T) {
	ctx := t.Context()
	dir, run := repo(t)
	if got := Branch(ctx, dir); got != "main" {
		t.Fatalf("unborn branch %q", got)
	}
	write(t, dir, "untracked", "invisible\n")
	if got, err := Diff(ctx, dir); err != nil || got != "" {
		t.Fatal(got, err)
	}
	write(t, dir, "a", "base\n")
	run("add", "a")
	write(t, dir, "a", "base\nmore\n")
	if got, err := Diff(ctx, dir); err != nil || !strings.Contains(got, "+base\n+more") || strings.Contains(got, "untracked") {
		t.Fatal(got, err)
	}
	write(t, dir, "b", "old\n")
	run("add", "a", "b")
	run("commit", "-qm", "Base")
	if got, err := Diff(ctx, dir); err != nil || got != "" {
		t.Fatal(got, err)
	}
	run("checkout", "--detach", "-q")
	if got, want := Branch(ctx, dir), run("rev-parse", "--short", "HEAD"); got != want {
		t.Fatalf("detached head %q, want %q", got, want)
	}
	write(t, dir, "a", "staged\n")
	run("add", "a")
	write(t, dir, "b", "unstaged\n")
	write(t, dir, ".gitattributes", "a diff=example\n")
	run("config", "color.ui", "always")
	run("config", "diff.relative", "true")
	run("config", "diff.external", "must-not-run")
	run("config", "diff.example.textconv", "must-not-run")
	sub := filepath.Join(dir, "nested")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", sub)
	got, err := Diff(ctx, sub)
	if err != nil || !strings.Contains(got, "+staged") || !strings.Contains(got, "+unstaged") || strings.Contains(got, "\x1b") {
		t.Fatal(got, err)
	}
}

func TestDiffLimit(t *testing.T) {
	dir, run := repo(t)
	write(t, dir, "large", strings.Repeat("中文", maxDiff))
	run("add", "large")
	got, err := Diff(t.Context(), dir)
	if err != nil || !strings.Contains(got, "diff truncated") || !utf8.ValidString(got) || len(got) > maxDiff+64 {
		t.Fatal(len(got), err)
	}
}

func TestMissingRepoAndCancellation(t *testing.T) {
	dir := t.TempDir()
	if got := Branch(t.Context(), dir); got != "" {
		t.Fatal(got)
	}
	if _, err := Diff(t.Context(), dir); err == nil {
		t.Fatal("expected error outside a repository")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := Branch(ctx, dir); got != "" {
		t.Fatal(got)
	}
	if _, err := Diff(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
