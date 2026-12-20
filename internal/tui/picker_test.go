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
	}}
	p.Update(tea.WindowSizeMsg{Width: 30, Height: 3})
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	p.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if view := p.View().Content; !strings.Contains(view, "修复测试") || strings.Contains(view, "old") {
		t.Fatal(view)
	}
	if _, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEsc}); cmd == nil || p.selected != "" {
		t.Fatal("cancel should dismiss the picker")
	}
	if _, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd == nil || p.selected != "def" {
		t.Fatal("Enter should resume the highlighted session")
	}
}
