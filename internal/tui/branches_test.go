package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
)

func TestTreePicker(t *testing.T) {
	points := []session.Point{
		{Seq: 1, Role: "user", Text: "start", Active: true},
		{Seq: 2, Parent: 1, Role: "tool", Text: "pwd", Active: true},
		{Seq: 3, Parent: 2, Role: "assistant", Text: "context", Active: true},
		{Seq: 4, Parent: 3, Role: "user", Text: "same question"},
		{Seq: 5, Parent: 4, Role: "assistant", Text: "old answer"},
		{Seq: 6, Parent: 3, Role: "user", Text: "same question", Active: true},
		{Seq: 7, Parent: 6, Role: "assistant", Text: "new answer", Active: true, Current: true},
	}
	var chosen int64
	m := newModel(t.Context(), Config{
		SessionID: "session", Tree: func(bool) ([]session.Point, error) { return points, nil },
		Navigate: func(p session.Point, fork bool) (Destination, error) {
			chosen = p.Seq
			if fork {
				t.Fatal("unexpected fork")
			}
			return Destination{Session: session.Session{ID: "session", Input: 100}, Draft: p.Text,
				History: []provider.Message{{Role: "assistant", Content: "context"}}}, nil
		},
	})
	m.Init()
	open := func() { m.input.SetValue("/tree"); m.Update(enter) }
	display := func() string { return ansi.Strip(m.View().Content) }
	open()
	view := display()
	for _, want := range []string{"Session tree", "(5/7)", "• user: start", "bash: pwd", "├─ • user: same question", "● assistant: new answer", "└─   user: same question"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
	if strings.Index(view, "new answer") > strings.Index(view, "old answer") || strings.Contains(view, "tip ") {
		t.Fatal(view)
	}
	m.Update(enter)
	if chosen != 0 || m.choices != nil {
		t.Fatal("current node should be a no-op")
	}
	open()
	m.Update(ctrl('p'))
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	m.Update(tab)
	if strings.Contains(display(), "new answer") || !strings.Contains(display(), "old answer") {
		t.Fatal(display())
	}
	m.Update(tab)
	m.Update(ctrl('t'))
	if strings.Contains(display(), "bash:") {
		t.Fatal(display())
	}
	m.Update(ctrl('t'))
	if strings.Contains(display(), "assistant:") {
		t.Fatal(display())
	}
	m.Update(ctrl('g'))
	if chosen != 0 || m.input.Value() != "" {
		t.Fatal("cancel navigated")
	}
	open()
	m.Update(tea.PasteMsg{Content: "question same"})
	m.Update(ctrl('n'))
	m.Update(enter)
	if chosen != 4 || m.input.Value() != "same question" || m.cfg.SessionID != "session" || m.cfg.Usage.Input != 100 {
		t.Fatal(chosen, m.input.Value())
	}
	if strings.Contains(display(), "Session session") {
		t.Fatal("unnecessary navigation notice")
	}
	open()
	for _, w := range []int{10, 24, 60} {
		m.resize(w, 8)
		rows := strings.Split(display(), "\n")
		if len(rows) != 8 {
			t.Fatal(rows)
		}
		for _, r := range rows {
			if ansi.StringWidth(r) > w {
				t.Fatal(r)
			}
		}
	}
}

func TestForkPicker(t *testing.T) {
	p := session.Point{Seq: 9, Role: "user", Text: "original", Current: true, Active: true}
	m := newModel(t.Context(), Config{SessionID: "before", Tree: func(fork bool) ([]session.Point, error) {
		if !fork {
			t.Fatal("wrong selector")
		}
		return []session.Point{p}, nil
	}, Navigate: func(point session.Point, fork bool) (Destination, error) {
		if !fork || point.Seq != p.Seq {
			t.Fatal(point)
		}
		return Destination{Session: session.Session{ID: "after"}, Draft: p.Text}, nil
	}})
	m.input.SetValue("/fork")
	m.Update(enter)
	m.Update(enter)
	if m.cfg.SessionID != "after" || m.input.Value() != "original" {
		t.Fatal(m.cfg.SessionID, m.input.Value())
	}
}
