package agent

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/lakkiy/oi/internal/config"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
	"github.com/lakkiy/oi/internal/tool"
)

//go:embed prompt.md
var prompt string

type Agent struct {
	Config                    config.Config
	Store                     *session.Store
	ID, Model, Workspace, Dir string
}

func (a *Agent) instructions() (string, error) {
	var b strings.Builder
	b.WriteString(prompt)
	fmt.Fprintf(&b, "\nWorking directory: %s\n", a.Dir)
	for _, name := range []string{"oi.md", "AGENTS.md", "CLAUDE.md"} {
		path := filepath.Join(a.Workspace, name)
		file, err := os.Open(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s is not a regular file", name)
		}
		data, err := io.ReadAll(io.LimitReader(file, (256<<10)+1))
		if err != nil {
			return "", err
		}
		if len(data) > 256<<10 {
			return "", fmt.Errorf("%s exceeds 256 KiB", name)
		}
		fmt.Fprintf(&b, "\nProject instructions from %s:\n%s", name, data)
		break
	}
	return b.String(), nil
}

func (a *Agent) Run(ctx context.Context, text string, emit func(Event)) (string, error) {
	spec, cfg, err := a.Config.Resolve(a.Model)
	if err != nil {
		return "", err
	}
	if emit == nil {
		emit = func(Event) {}
	}
	unlock, err := a.Store.Lock(a.ID)
	if err != nil {
		return "", err
	}
	defer unlock()
	instructions, err := a.instructions()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(a.Config.Home, "sessions", a.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "transcript.json")
	s, err := a.load(path, emit)
	if err != nil {
		return "", err
	}
	pending := []provider.Message{{Role: "user", Content: text}}
	s.Messages = append(s.Messages, pending...)
	bash := tool.Bash{Dir: a.Dir, SessionDir: dir, Secrets: a.Config.Secrets()}
	for step := 0; step < a.Config.MaxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		req := provider.Request{Model: spec.Model, Effort: spec.Effort, SessionID: a.ID, Instructions: instructions,
			Messages: s.Messages, Bash: a.Config.Bash}
		resp, err := provider.Generate(ctx, cfg, req, func(delta string) { emit(Event{Kind: "delta", Text: delta}) })
		if err != nil {
			return "", err
		}
		emit(Event{Kind: "usage", Usage: resp.Usage})
		batch := []provider.Message{resp.Message}
		calls := resp.Message.Calls
		if len(calls) > 0 {
			// The in-flight user message is visible to a command but is only committed
			// together with a complete assistant/tool batch.
			if err := s.save(path); err != nil {
				return "", err
			}
			for _, call := range calls {
				out := runTool(ctx, bash, a.Config.Bash, call, emit)
				batch = append(batch, provider.Message{Role: "tool", Content: out, CallID: call.ID})
				emit(Event{Kind: "result", Text: out})
			}
			if edited, e := readSnapshot(path, s.Count); e == nil && edited.Count == s.Count {
				s = edited
			} else {
				emit(Event{Kind: "warning", Text: "Ignored invalid transcript edit."})
			}
		}
		rows := append(pending, batch...)
		if err := a.Store.Append(a.ID, a.Model, rows, resp.Usage); err != nil {
			return "", err
		}
		pending = nil
		s.Messages = append(s.Messages, batch...)
		s.Count += len(rows)
		if err := s.save(path); err != nil {
			return "", err
		}
		if len(calls) == 0 {
			return resp.Message.Content, nil
		}
	}
	return "", fmt.Errorf("reached max_steps (%d)", a.Config.MaxSteps)
}

func runTool(ctx context.Context, bash tool.Bash, enabled bool, call provider.Call, emit func(Event)) string {
	if !enabled || call.Name != "bash" {
		return "Tool unavailable"
	}
	args := struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout_s"`
	}{Timeout: 120}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return "Invalid bash arguments"
	}
	if ctx.Err() != nil {
		return "Cancelled"
	}
	emit(Event{Kind: "tool", Text: args.Command})
	out, err := bash.Run(ctx, args.Command, args.Timeout)
	if errors.Is(err, context.Canceled) {
		return "Cancelled"
	}
	if err != nil {
		return "bash: " + err.Error()
	}
	return out
}
