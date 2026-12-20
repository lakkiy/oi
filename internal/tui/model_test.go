package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/agent"
	"github.com/lakkiy/oi/internal/provider"
)

func TestSetupAndLocalCommands(t *testing.T) {
	model := newModel(t.Context(), Config{Model: "openai/some-model", Workspace: "~/code", Hint: "Configure a provider first"})
	model.Init()
	if text := model.View().Content; strings.Contains(text, model.cfg.Hint) || len(model.entries) != 0 {
		t.Fatalf("unexpected startup hint\n%s", text)
	}
	for _, command := range []string{"/help", "/usage"} {
		model.input.SetValue(command)
		if model.submit() != nil || model.input.Value() != "" {
			t.Fatalf("failed to handle %q locally", command)
		}
	}
	text := ansi.Strip(model.log.GetContent())
	if !strings.Contains(text, "Ctrl+J") || !strings.Contains(text, "0 cached") {
		t.Fatal(text)
	}
	model.input.SetValue("draft")
	model.submit()
	if model.input.Value() != "draft" || !strings.Contains(model.log.GetContent(), model.cfg.Hint) {
		t.Fatal("expected the unsent draft and a setup hint")
	}
}

func TestStream(t *testing.T) {
	model := newModel(t.Context(), Config{
		Usage: provider.Usage{Input: 5},
		Send: func(_ context.Context, text string, emit func(agent.Event)) error {
			if text != "你好\nworld" {
				return errors.New("unexpected prompt")
			}
			emit(agent.Event{Kind: "warning", Text: "Invalid transcript"})
			emit(agent.Event{Kind: "delta", Text: "Looking…"})
			emit(agent.Event{Kind: "tool", Text: "ls -la"})
			emit(agent.Event{Kind: "result", Text: "README.md\n[exit 0]"})
			for range 300 {
				emit(agent.Event{Kind: "delta", Text: "文"})
			}
			emit(agent.Event{Kind: "usage", Usage: provider.Usage{Input: 12, Cached: 10, Output: 300}})
			return nil
		},
	})
	model.Init()
	model.Update(tea.PasteMsg{Content: "你好"})
	model.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	model.Update(tea.PasteMsg{Content: "world"})
	_, cmd := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	for cmd != nil {
		_, cmd = model.Update(cmd())
	}
	text := ansi.Strip(model.log.GetContent())
	for _, want := range []string{"你好", "world", "Invalid transcript", "Looking…", " ls -la", "README.md", "exit 0"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
	if strings.Count(text, "文") != 300 || model.totals() != "17 in · 10 cached · 300 out" || model.cancel != nil {
		t.Fatalf("%s\n%s", text, model.totals())
	}
	if !model.log.AtBottom() {
		t.Error("stream lost follow mode")
	}
}

func TestCancelAndError(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		model := newModel(t.Context(), Config{
			Send: func(ctx context.Context, _ string, _ func(agent.Event)) error {
				if cancel {
					<-ctx.Done()
					return ctx.Err()
				}
				return errors.New("example error")
			},
		})
		model.input.SetValue("first")
		cmd := model.submit()
		model.input.SetValue("next")
		if model.submit() != nil || model.input.Value() != "next" {
			t.Fatal("overlapping turns")
		}
		want := "example error"
		if cancel {
			model.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
			want = "Request cancelled"
		}
		model.Update(cmd())
		if text := ansi.Strip(model.log.GetContent()); !strings.Contains(text, want) || model.cancel != nil {
			t.Fatal(text)
		}
	}
}

func TestHistoryScrollAndResize(t *testing.T) {
	model := newModel(t.Context(), Config{History: []provider.Message{
		{Role: "user", Content: "first line\n" + strings.Repeat("中文\n", 50)},
		{Role: "assistant", Calls: []provider.Call{{Name: "bash", Arguments: "{\"command\":\"ls\"}"}}},
		{Role: "tool", Content: "[exit 0]"},
		{Role: "assistant", Content: "last\x1b]52;c;paste\a"},
	}})
	if text := ansi.Strip(model.log.GetContent()); !strings.Contains(text, " ls") || strings.Contains(text, "paste") {
		t.Fatal(text)
	}
	model.Update(alt('v'))
	if model.log.AtBottom() {
		t.Fatal("cannot scroll history")
	}
	for _, size := range [][]int{{1, 1}, {12, 5}, {21, 7}, {80, 24}} {
		model.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		rows := strings.Split(model.View().Content, "\n")
		if len(rows) > size[1] {
			t.Errorf("height %d exceeded at %v", len(rows), size)
		}
		for _, row := range rows {
			if ansi.StringWidth(row) > size[0] {
				t.Errorf("width exceeded at %v: %q", size, row)
			}
		}
	}
}
