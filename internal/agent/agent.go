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
	"time"

	"github.com/lakkiy/oi/internal/config"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
	"github.com/lakkiy/oi/internal/skill"
	"github.com/lakkiy/oi/internal/tool"
)

//go:embed prompt.md
var prompt string

type Agent struct {
	Skills                    []skill.Skill
	Config                    config.Config
	Store                     *session.Store
	ID, Model, Workspace, Dir string
	Interactive               bool
	retryRevision             int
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
	return a.turn(ctx, text, -1, emit)
}

// ContinueAfterTools resumes a failed model step without appending the
// previous question again or repeating any saved tool call.
func (a *Agent) ContinueAfterTools(ctx context.Context, count int, emit func(Event)) (string, error) {
	if count < 0 {
		return "", errors.New("invalid tool checkpoint")
	}
	return a.turn(ctx, "", count, emit)
}

func (a *Agent) turn(ctx context.Context, text string, resumeCount int, emit func(Event)) (string, error) {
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
	goal, err := a.Store.Goal(a.ID)
	if err != nil {
		return "", err
	}
	var pending []provider.Message
	if resumeCount >= 0 {
		if a.retryRevision != s.Revision || s.Count != resumeCount || len(s.Messages) == 0 || s.Messages[len(s.Messages)-1].Role != "tool" {
			return "", errors.New("conversation changed since the failed request, resume it before sending another message")
		}
	} else {
		pending = []provider.Message{{Role: "user", Content: text}}
		input := pending[0]
		name, _, _ := strings.Cut(text, " ")
		for _, sk := range a.Skills {
			if name == sk.Command() {
				input.Content, err = sk.Expand(text)
				if err != nil {
					return "", err
				}
				break
			}
		}
		s.Messages = append(s.Messages, input)
	}
	showSummary := a.Interactive && spec.Effort != "" && spec.Effort != "none"
	if enabled := a.Config.Providers[spec.Provider].ReasoningSummary; enabled != nil {
		showSummary = a.Interactive && *enabled
	}
	bash := tool.Bash{Dir: a.Dir, SessionDir: dir, Secrets: a.Config.Secrets()}
	for step := 0; step < a.Config.MaxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		// The pinned goal stays user input, outside editable history. A
		// later user request can change direction without editing the prompt.
		messages := s.Messages
		if goal.Status == "active" {
			messages = append([]provider.Message{{Role: "user", Content: "Ongoing session goal (follow later user instructions first): " + goal.Text}}, messages...)
		}
		req := provider.Request{Model: spec.Model, Effort: spec.Effort, SessionID: a.ID, Instructions: instructions,
			Messages: messages, Bash: a.Config.Bash, Summary: showSummary,
			Report: func(kind, text string) { emit(Event{Kind: kind, Text: text}) }}
		emit(Event{Kind: "thinking"})
		resp, err := provider.Generate(ctx, cfg, req, func(delta string) { emit(Event{Kind: "delta", Text: delta}) })
		if err != nil {
			if ctx.Err() == nil {
				// A gateway failure after a tool must continue from that result.
				count := -1
				if len(pending) == 0 {
					count = s.Count
					a.retryRevision = s.Revision
				}
				emit(Event{Kind: "interrupted", Checkpoint: count})
			}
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
				result := runTool(ctx, bash, a.Config.Bash, call, emit)
				batch = append(batch, result)
				emit(Event{Kind: "result", Text: result.Content, ToolDuration: result.ToolDuration})
			}
			if edited, e := readSnapshot(path); e == nil && edited.Count == s.Count {
				edited.Revision = s.Revision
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

func runTool(ctx context.Context, bash tool.Bash, enabled bool, call provider.Call, emit func(Event)) provider.Message {
	result := provider.Message{Role: "tool", CallID: call.ID}
	if !enabled || call.Name != "bash" {
		result.Content = "Tool unavailable"
		return result
	}
	args := struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout_s"`
	}{Timeout: 120}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		result.Content = "Invalid bash arguments"
		return result
	}
	if ctx.Err() != nil {
		result.Content = "Cancelled"
		return result
	}
	emit(Event{Kind: "tool", Text: args.Command})
	start := time.Now()
	out, err := bash.Run(ctx, args.Command, args.Timeout)
	result.ToolDuration = time.Since(start)
	switch {
	case errors.Is(err, context.Canceled):
		result.Content = "Cancelled"
	case err != nil:
		result.Content = "bash: " + err.Error()
	default:
		result.Content = out
	}
	return result
}
