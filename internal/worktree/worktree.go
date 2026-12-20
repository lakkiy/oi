// Package worktree reads Git state for the terminal interface.
package worktree

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const maxDiff = 96 << 10

// Branch returns the current branch, a short detached commit ID, or "".
func Branch(ctx context.Context, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	name, err := git(ctx, dir, "branch", "--show-current")
	if err == nil && name == "" {
		name, err = git(ctx, dir, "rev-parse", "--short", "HEAD")
	}
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}

// Diff compares all tracked files in the worktree with the last commit.
// A new file must have entered the index before Git can show its changes.
func Diff(ctx context.Context, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	base, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		// With an unborn HEAD, ask Git for the current repository's empty tree
		// hash (SHA-1 or SHA-256). Without -w this leaves no objects behind.
		base, err = git(ctx, dir, "hash-object", "-t", "tree", "--stdin")
	}
	if err != nil {
		return "", fmt.Errorf("cannot determine Git HEAD in this workspace: %w", err)
	}
	return git(ctx, dir, "diff", "--no-color", "--no-ext-diff", "--no-textconv",
		"--no-relative", "--patch", strings.TrimSpace(base), "--")
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	opts := []string{"--no-pager", "--no-optional-locks", "-c", "color.ui=false",
		"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false"}
	cmd := exec.CommandContext(ctx, "git", append(opts, args...)...)
	cmd.Dir = dir
	// An inherited GIT_DIR or GIT_WORK_TREE could select an unrelated repo.
	env := cmd.Environ()
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	// A Git child may inherit the pipe and outlive the main process.
	stop := context.AfterFunc(ctx, func() { stdout.Close() })
	data, readErr := io.ReadAll(io.LimitReader(stdout, maxDiff+1))
	stop()
	stdout.Close()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if readErr != nil {
		return "", readErr
	}
	if len(data) > maxDiff {
		// Closing the pipe early may cause Git to exit on SIGPIPE.
		return strings.ToValidUTF8(string(data[:maxDiff]), "�") + "\n… [diff truncated at 96 KiB]\n", nil
	}
	return string(data), err
}
