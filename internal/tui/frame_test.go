package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/agent"
	"github.com/lakkiy/oi/internal/provider"
)

// The provider cannot complete until the UI has actually drawn a partial reply.
func TestPaintBeforeCompletion(t *testing.T) {
	finish := make(chan struct{})
	m := newModel(t.Context(), Config{
		Model: "test/proxy:high", Workspace: "/dev/repo",
		Usage: provider.Usage{Input: 8}, Window: func(string) int { return 8192 },
		Send: func(ctx context.Context, _ string, emit func(agent.Event)) error {
			emit(agent.Event{Kind: "summary", Text: "Checking files"})
			emit(agent.Event{Kind: "delta", Text: "first part"})
			select {
			case <-finish:
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
				return errors.New("no frame before completion")
			}
			emit(agent.Event{Kind: "delta", Text: ", second part"})
			emit(agent.Event{Kind: "usage", Usage: provider.Usage{Input: 35, Output: 10, Cached: 30}})
			return nil
		},
	})
	m.Init()
	m.Update(branchMsg("topic"))
	m.input.SetValue("question")
	cmd := m.submit()
	if !strings.Contains(m.View().Content, "Thinking") {
		t.Fatal("missing progress")
	}
	for m.reply.Len() == 0 && cmd != nil {
		_, cmd = m.Update(cmd())
	}
	v := ansi.Strip(m.View().Content)
	if cmd == nil || !strings.Contains(v, "Checking files") || !strings.Contains(v, "first part") ||
		!strings.Contains(v, "Writing") || strings.Contains(v, "second part") {
		t.Fatal(v)
	}
	close(finish)
	for cmd != nil {
		_, cmd = m.Update(cmd())
	}
	v = ansi.Strip(m.View().Content)
	if !strings.HasPrefix(v, "You") || strings.Count(v, "first part, second part") != 1 {
		t.Fatal(v)
	}
	for _, item := range []string{"repo", "topic", "test/proxy:high", "in 43", "out 10", "cache 30", "ctx 35/8192"} {
		if strings.Index(v, item) < strings.Index(v, "╰") {
			t.Fatalf("footer missing %q\n%s", item, v)
		}
	}

}

func TestToolAndDiffColors(t *testing.T) {
	m := newModel(t.Context(), Config{})
	const diff = "diff --git a/a b/a\n@@ -1 +1 @@\n-old\n+new"
	m.note("You", "hello")
	m.note("oi", "world")
	m.command("git diff")
	m.result(diff + "\n[exit 0]")
	m.command("false")
	m.result("problem\x1b]52;c;inject\a\n[exit 1]")
	m.Update(diffMsg{patch: diff})
	m.note("oi", "```diff\n"+diff+"\n```")
	m.refresh(true)
	v := m.log.GetContent()
	for _, item := range []string{user.Render("hello"), accent.Render("oi"), amber.Render("$ git diff"), added.Render("✓ [exit 0]"), failure.Render("✗ [exit 1]"), "problem"} {
		if !strings.Contains(v, item) {
			t.Fatalf("missing style for %q in %q", item, v)
		}
	}
	if strings.Count(v, added.Render("+new")) != 3 || strings.Count(v, failure.Render("-old")) != 3 ||
		strings.Count(v, hunk.Render("@@ -1 +1 @@")) != 3 || strings.Contains(v, "inject") {
		t.Fatal(v)
	}
}

func TestRetryAndReset(t *testing.T) {
	var calls, continues int
	var reset bool
	m := newModel(t.Context(), Config{
		Model: "p/m",
		ChangeModel: func(s string) error {
			if s == "p/new:high" {
				return nil
			}
			return errors.New("unknown provider")
		},
		New: func() { reset = true },
		Send: func(_ context.Context, text string, emit func(agent.Event)) error {
			calls++
			if text != "question" {
				return errors.New("wrong input")
			}
			emit(agent.Event{Kind: "session", Text: "123"})
			emit(agent.Event{Kind: "retry", Text: "HTTP 502 · retry 1/2"})
			checkpoint := -1
			if calls == 2 {
				checkpoint = 3
			}
			emit(agent.Event{Kind: "interrupted", Checkpoint: checkpoint})
			return errors.New("HTTP 502")
		},
		Continue: func(_ context.Context, count int, emit func(agent.Event)) error {
			if count != 3 {
				return errors.New("lost checkpoint")
			}
			continues++
			emit(agent.Event{Kind: "delta", Text: "recovered"})
			return nil
		},
	})
	send := func(s string) {
		m.input.SetValue(s)
		cmd := m.submit()
		for cmd != nil {
			_, cmd = m.Update(cmd())
		}
	}
	send("question")
	if !strings.Contains(m.log.GetContent(), "/retry") || !strings.Contains(m.log.GetContent(), "retry 1/2") {
		t.Fatal(m.entries)
	}
	send("/retry")
	send("/model bad")
	if m.cfg.Model != "p/m" {
		t.Fatal(m.cfg.Model)
	}
	send("/model p/new:high")
	send("/retry")
	send("/retry")
	if calls != 2 || continues != 1 || !strings.Contains(m.log.GetContent(), "recovered") ||
		strings.Count(m.log.GetContent(), "question") != 1 || m.cfg.Model != "p/new:high" {
		t.Fatal(m.entries)
	}
	send("/clear")
	if len(m.entries) > 0 || reset || m.cfg.SessionID != "123" {
		t.Fatal("clear changed the session")
	}
	send("/new")
	if !reset || m.cfg.SessionID != "" || m.retryable {
		t.Fatal("failed to start a new session")
	}
}

func TestComposerAndMenuFit(t *testing.T) {
	m := newModel(t.Context(), Config{Workspace: "/demo/project", Model: "mycodex/gpt-6.3-astra:high"})
	m.Init()
	m.Update(branchMsg("a-very-long-topic-name"))
	for _, width := range []int{10, 12, 27, 60, 80, 120} {
		for _, height := range []int{5, 7, 8, 12, 24} {
			for _, draft := range []string{"/", "", strings.Repeat("中文123\n", 10)} {
				m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				m.input.SetValue(draft)
				m.layout(true)
				rows := strings.Split(m.View().Content, "\n")
				if len(rows) != height {
					t.Fatalf("%dx%d rows=%d draft=%q\n%s", width, height, len(rows), draft, ansi.Strip(m.View().Content))
				}
				for _, row := range rows {
					if ansi.StringWidth(row) > width {
						t.Fatalf("row too wide for %d: %q", width, row)
					}
				}
				if draft == "/" && height >= 12 && !strings.Contains(ansi.Strip(m.View().Content), "/help") {
					t.Fatal(rows)
				}
			}
		}
	}
}

func TestWideGraphemeAndScroll(t *testing.T) {
	m := newModel(t.Context(), Config{})
	body := "x" + strings.Repeat("中文🙂", 600)
	m.note("oi", body)
	for _, w := range []int{20, 41, 60, 119} {
		m.resize(w, 15)
		text := ansi.Strip(m.log.GetContent())
		if strings.ReplaceAll(text, "\n", "") != "oi"+body {
			t.Fatal("lost a character when wrapping")
		}
		for _, row := range strings.Split(text, "\n") {
			if ansi.StringWidth(row) > w {
				t.Fatalf("overflow at width %d", w)
			}
		}
	}
	m.Update(alt('v'))
	top := m.log.YOffset()
	m.reply.WriteString("partial")
	m.refresh(m.log.AtBottom())
	if m.log.YOffset() != top || m.log.AtBottom() {
		t.Fatal("lost scroll position")
	}
	m.Update(alt('>'))
	if !m.log.AtBottom() {
		t.Fatal("failed to resume following")
	}
}

func TestDismissPendingDiff(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.input.SetValue("/diff")
	if cmd := m.submit(); cmd == nil {
		t.Fatal("no diff command")
	}
	generation := m.diffGeneration
	m.input.SetValue("/new")
	m.submit()
	m.Update(diffMsg{generation: generation, patch: "old diff"})
	if strings.Contains(m.View().Content, "old diff") {
		t.Fatal("stale diff shown in new session")
	}
}
