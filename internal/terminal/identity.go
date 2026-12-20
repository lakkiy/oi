// Package terminal identifies the interactive conversation context without a daemon.
package terminal

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

// Workspace uses the nearest worktree marker. A linked worktree has a .git
// file, so two checkouts backed by the same repository stay independent.
func Workspace(cwd string) string {
	if abs, err := filepath.Abs(cwd); err == nil {
		cwd = abs
	}
	if dir, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = dir
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		marker, err := os.Stat(filepath.Join(dir, ".git"))
		if err == nil && (marker.IsDir() || marker.Mode().IsRegular()) {
			return dir
		}
		if dir == filepath.Dir(dir) {
			return cwd
		}
	}
}

// Identity returns "" when there is no reliable automatic binding. In a
// pipeline stdin can be a pipe even though stdout or stderr is a terminal.
func Identity() string {
	interactive := term.IsTerminal(int(os.Stdin.Fd())) || term.IsTerminal(int(os.Stdout.Fd())) ||
		term.IsTerminal(int(os.Stderr.Fd()))
	raw := identity(os.Getenv, interactive, parentIdentity)
	if raw == "" {
		return ""
	}
	// Store opaque IDs, not tmux socket paths or inherited environment values.
	return fmt.Sprintf("term:%x", sha256.Sum256([]byte(raw)))
}

func identity(getenv func(string) string, interactive bool, parent func() string) string {
	if id := getenv("OI_SHELL_ID"); id != "" {
		return "shell:" + id
	}
	if !interactive || getenv("CI") != "" {
		return ""
	}
	// A tmux pane can inherit the outer terminal's ID. Pane numbers are
	// scoped to the tmux server, not globally unique.
	if id := getenv("TMUX_PANE"); id != "" {
		if server := getenv("TMUX"); server != "" {
			return "tmux:" + server + ":" + id
		}
		return parent()
	}
	for _, name := range []string{"ITERM_SESSION_ID", "TERM_SESSION_ID", "WT_SESSION"} {
		if id := getenv(name); id != "" {
			return name + ":" + id
		}
	}
	return parent()
}

func shell(name string) bool {
	switch strings.TrimPrefix(name, "-") {
	case "sh", "dash", "ash", "bash", "zsh", "fish", "ksh", "tcsh", "csh", "nu", "pwsh":
		return true
	}
	return false
}
