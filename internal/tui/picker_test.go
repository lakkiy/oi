package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/lakkiy/oi/internal/session"
)

func TestPicker(t *testing.T) {
	p := &picker{items: []session.Session{
		{Title: "old", ID: "abc"},
		{Title: "修复测试", ID: "def"},
		{Title: "new", ID: "ghi"},
	}}
	p.Update(tea.WindowSizeMsg{Width: 30, Height: 2})
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if p.cursor != 0 {
		t.Fatal("legacy binding selected a session")
	}
	p.Update(ctrl('n'))
	if view := p.View().Content; !strings.Contains(view, "修复测试") || strings.Contains(view, "old") {
		t.Fatal(view)
	}
	p.Update(ctrl('v'))
	if p.cursor != 2 {
		t.Fatal("C-v")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	p.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if p.cursor != 1 {
		t.Fatal("Esc v")
	}
	p.Update(ctrl('p'))
	if p.cursor != 0 {
		t.Fatal("C-p")
	}
	p.Update(ctrl('n'))
	if _, cmd := p.Update(ctrl('g')); cmd == nil || p.selected != "" {
		t.Fatal("C-g should dismiss the picker")
	}
	if _, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd == nil || p.selected != "def" {
		t.Fatal("Enter should resume the highlighted session")
	}
}
