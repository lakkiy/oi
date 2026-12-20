package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/agent"
	"github.com/lakkiy/oi/internal/config"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
	"github.com/lakkiy/oi/internal/skill"
)

var enter = tea.KeyPressMsg{Code: tea.KeyEnter}

func TestQuietModelChanges(t *testing.T) {
	m := newModel(t.Context(), Config{Model: "p/a:low", Hint: "Missing test credential"})
	m.Init()
	for _, command := range []string{"/model p/b:low", "/thinking high"} {
		m.input.SetValue(command)
		m.Update(enter)
		if m.cfg.Hint != "" || len(m.entries) != 0 {
			t.Fatal("setting changed the conversation", command, m.log.GetContent())
		}
	}
	if !strings.Contains(ansi.Strip(m.footer()), "(p) b • high") {
		t.Fatal(m.footer())
	}
}

func TestModelAndEffortMenus(t *testing.T) {
	var changed string
	m := newModel(t.Context(), Config{Model: "p/a:low", Models: []string{"p/a", "p/team/b:8b"}, ChangeModel: func(s string) error { changed = s; return nil }})
	m.Init()
	m.input.SetValue("/model")
	m.Update(enter)
	if !strings.Contains(m.View().Content, "p/team/b:8b") {
		t.Fatal(m.View().Content)
	}
	m.Update(ctrl('n'))
	m.Update(enter)
	if changed != "p/team/b:8b:high" {
		t.Fatal(changed)
	}
	m.input.SetValue("/thinking")
	m.Update(enter)
	m.Update(ctrl('n'))
	m.Update(enter)
	if changed != "p/team/b:8b:xhigh" {
		t.Fatal(changed)
	}
	m.input.SetValue("/thinking incorrect")
	m.submit()
	if changed != "p/team/b:8b:xhigh" {
		t.Fatal(changed)
	}
	m.input.SetValue("/thinking default")
	m.submit()
	if changed != "p/team/b:8b:default" {
		t.Fatal(changed)
	}
	m.input.SetValue("/model other/y")
	m.submit()
	if changed != "other/y:high" {
		t.Fatal(changed)
	}
}

func TestLoginEditor(t *testing.T) {
	settings := &config.Config{Home: t.TempDir()}
	m := newModel(t.Context(), Config{Settings: settings})
	m.Init()
	m.input.SetValue("/login")
	m.Update(enter)
	if !strings.Contains(m.View().Content, "openrouter") || !strings.Contains(m.View().Content, "deepseek") {
		t.Fatal(m.menu())
	}
	m.Update(ctrl('n'))
	m.Update(ctrl('n'))
	m.Update(enter)
	for _, input := range []string{"mine", "https://example.invalid/v1", "2", "test-placeholder"} {
		if m.login == nil {
			t.Fatal("unexpected login completion")
		}
		for _, r := range input {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		if strings.Contains(m.View().Content, "test-placeholder") {
			t.Fatal("unmasked input")
		}
		m.Update(enter)
	}
	if m.login != nil || strings.Contains(m.log.GetContent(), "test-placeholder") {
		t.Fatal("login not saved or displayed secret")
	}
	_, conn, err := settings.Resolve("mine/m")
	if err != nil || conn.Type != "openai-responses" || conn.APIKey != "test-placeholder" {
		t.Fatal("wrong login")
	}
	m.Update(ctrl('g'))
	m.input.SetValue("/login mine")
	m.submit()
	m.Update(tea.PasteMsg{Content: "another-placeholder"})
	if m.login.field.Value() != "another-placeholder" || strings.Contains(m.View().Content, "another-placeholder") {
		t.Fatal("secret paste")
	}
	m.Update(ctrl('g'))
	if m.login != nil || m.input.Value() != "" {
		t.Fatal("did not cancel cleanly")
	}
}

func TestCommandsAndGoal(t *testing.T) {
	dir := t.TempDir()
	sk := filepath.Join(dir, ".agents", "skills", "commit")
	if err := os.MkdirAll(sk, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sk, "SKILL.md"), []byte("Draft a commit message"), 0600); err != nil {
		t.Fatal(err)
	}
	var sent string
	var goal session.Goal
	m := newModel(t.Context(), Config{Skills: skill.Discover(t.TempDir(), dir),
		Rename:   func(name string) (string, error) { return "sid", nil },
		SaveGoal: func(g session.Goal) (string, error) { goal = g; return "sid", nil },
		Compact: func(ctx context.Context, focus string, emit func(agent.Event)) error {
			emit(agent.Event{Kind: "compacted", Text: "smaller " + focus})
			return nil
		},
		Send: func(ctx context.Context, text string, emit func(agent.Event)) error { sent = text; return nil },
	})
	m.Init()
	send := func(s string) {
		m.input.SetValue(s)
		_, cmd := m.Update(enter)
		for cmd != nil {
			_, cmd = m.Update(cmd())
		}
	}
	m.input.SetValue("/skill:comm")
	if !strings.Contains(m.View().Content, "/skill:commit") {
		t.Fatal(m.menu())
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.input.Value() != "/skill:commit " || sent != "" {
		t.Fatal("expected a completed skill ready for arguments", m.input.Value())
	}
	for _, item := range m.editor.matches("/") {
		if item.name == "/exit" {
			t.Fatal("duplicate exit")
		}
	}
	send("/name session name")
	if m.cfg.Title != "session name" || m.cfg.SessionID != "sid" {
		t.Fatal(m.cfg.Title)
	}
	send("/goal write tests")
	if goal.Status != "active" || sent != "write tests" {
		t.Fatal(goal, sent)
	}
	send("/goal pause")
	if goal.Status != "paused" {
		t.Fatal(goal)
	}
	send("/goal resume")
	if goal.Status != "active" || !strings.HasPrefix(sent, "Resume") {
		t.Fatal(goal, sent)
	}
	send("/compact decisions")
	if !strings.Contains(m.log.GetContent(), "smaller decisions") || m.compacting {
		t.Fatal(m.log.GetContent())
	}
	send("/goal clear")
	if goal.Text != "" {
		t.Fatal(goal)
	}
	send("/skill:commit staged")
	if sent != "/skill:commit staged" {
		t.Fatal(sent)
	}
}

func TestMarkdownTableAndWheel(t *testing.T) {
	table := "## 结果\n| **项目** | Value |\n|:---|---:|\n| 你好 | 3 |\n| `a|b` | 25 |\n| emoji 🙂 | 100 |"
	for _, w := range []int{10, 15, 45} {
		lines := markdown(table, w)
		col := -1
		for _, line := range lines {
			text := ansi.Strip(line)
			if ansi.StringWidth(line) > w || strings.Contains(text, "**") {
				t.Fatal(w, text)
			}
			if prefix, _, found := strings.Cut(text, "│"); found {
				x := ansi.StringWidth(prefix)
				if col < 0 {
					col = x
				}
				if x != col {
					t.Fatal("misaligned column", w, lines)
				}
			}
		}
		if col < 0 {
			t.Fatal(lines)
		}
	}
	m := newModel(t.Context(), Config{})
	m.note("oi", strings.Repeat(table+"\n\n", 15))
	m.refresh(true)
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("wheel not enabled")
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.log.AtBottom() {
		t.Fatal("wheel did not scroll")
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if !m.log.AtBottom() {
		t.Fatal("did not scroll back")
	}
}

func TestUnknownModelRecovery(t *testing.T) {
	const bad = "mygrok/grok4.7-build-fast:high"
	const good = "mygrok/grok-4.7-build-fast:high"
	attempts := 0
	m := newModel(t.Context(), Config{
		Model: bad, Models: []string{"elsewhere/grok-4.7-build-fast", bad},
		Send: func(_ context.Context, text string, emit func(agent.Event)) error {
			attempts++
			if text != "介绍一下这个项目" {
				t.Errorf("unexpected prompt %q", text)
			}
			if attempts == 1 {
				emit(agent.Event{Kind: "interrupted", Checkpoint: -1})
				return provider.ErrUnknownModel
			}
			emit(agent.Event{Kind: "delta", Text: "Done"})
			return nil
		},
	})
	if got := m.suggestedModel(); got != "" {
		t.Fatal("cross-provider suggestion", got)
	}
	m.catalog = []string{"mygrok/grok-4.7-build-fast"}
	m.cfg.Models = append(m.cfg.Models, m.catalog...)
	send := func(text string) {
		m.input.SetValue(text)
		for cmd := m.submit(); cmd != nil; {
			_, cmd = m.Update(cmd())
		}
	}
	send("介绍一下这个项目")
	view := ansi.Strip(m.log.GetContent())
	if m.cfg.Model != bad || !strings.Contains(view, "/model "+good) || !strings.Contains(view, "/retry") {
		t.Fatal(view)
	}
	m.catalog = append(m.catalog, "mygrok/grok-4.7-buildfast")
	if got := m.suggestedModel(); got != "" {
		t.Fatal("ambiguous suggestion", got)
	}
	send("/model " + good)
	send("/retry")
	if attempts != 2 || m.cfg.Model != good || !strings.Contains(m.log.GetContent(), "Done") {
		t.Fatal(m.cfg.Model, attempts)
	}
}
