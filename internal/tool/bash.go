// Package tool runs model commands with the caller's privileges.
package tool

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Bash struct {
	Dir, SessionDir string
	Secrets         []string
}

func (b Bash) Run(ctx context.Context, command string, seconds int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if seconds < 1 || seconds > 86400 {
		return "", errors.New("timeout_s must be in 1..86400")
	}
	if strings.TrimSpace(command) == "" {
		return "", errors.New("command is required")
	}
	dir := filepath.Join(b.SessionDir, "outputs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "bash-*.txt")
	if err != nil {
		return "", err
	}
	defer f.Close()
	child, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(child, "bash", "-c", command)
	cmd.Dir = b.Dir
	cmd.Env = b.env(cmd.Environ())
	configureProcess(cmd)
	out := &limitedWriter{f: f, left: 32 << 20}
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	status := "[exit 0]"
	var exit *exec.ExitError
	switch {
	case child.Err() != nil:
		status = fmt.Sprintf("[timeout after %ds]", seconds)
	case errors.As(err, &exit):
		status = fmt.Sprintf("[exit %d]", exit.ExitCode())
	case err != nil:
		return "", err
	}
	if out.truncated {
		status += " [log capped at 32 MiB]"
	}
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	const half = 20000
	n := info.Size()
	var text string
	if n <= 2*half {
		data := make([]byte, n)
		if _, err := f.ReadAt(data, 0); err != nil {
			return "", err
		}
		text = string(data)
	} else {
		head, tail := make([]byte, half), make([]byte, half)
		if _, err := f.ReadAt(head, 0); err != nil {
			return "", err
		}
		if _, err := f.ReadAt(tail, n-half); err != nil {
			return "", err
		}
		text = string(head) + "\n… [see " + f.Name() + "] …\n" + string(tail)
	}
	text = strings.ToValidUTF8(text, "�")
	return strings.TrimRight(text, "\n") + "\n" + status, nil
}

// Continue draining the child after reaching the disk quota.
type limitedWriter struct {
	f         io.Writer
	left      int
	truncated bool
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	n := min(w.left, len(p))
	if n > 0 {
		written, err := w.f.Write(p[:n])
		if err != nil {
			return written, err
		}
		if written < n {
			return written, io.ErrShortWrite
		}
	}
	w.left -= n
	if n < len(p) {
		w.truncated = true
	}
	return len(p), nil
}

func (b Bash) env(parent []string) []string {
	exclude := map[string]bool{"OI_TRANSCRIPT": true, "BASH_ENV": true}
	for _, key := range b.Secrets {
		exclude[strings.ToUpper(key)] = true
	}
	var env []string
	for _, v := range parent {
		k, _, _ := strings.Cut(v, "=")
		k = strings.ToUpper(k)
		if exclude[k] || strings.Contains(k, "TOKEN") || strings.Contains(k, "SECRET") || strings.Contains(k, "API_KEY") {
			continue
		}
		env = append(env, v)
	}
	return append(env, "OI_TRANSCRIPT="+filepath.Join(b.SessionDir, "transcript.json"))
}
