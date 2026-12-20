package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func ctrl(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl} }
func alt(code rune) tea.KeyPressMsg  { return tea.KeyPressMsg{Code: code, Mod: tea.ModAlt} }

func TestEditorSlashCompletion(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.Init()
	menu := func() string { return ansi.Strip(strings.Join(m.editor.menu(m.input.Value(), 60, 5), "\n")) }
	m.input.SetValue("/")
	if !strings.Contains(menu(), "› /help") || strings.Count(menu(), "\n") != 4 {
		t.Fatal(menu())
	}
	m.edit(ctrl('p'))
	if !strings.Contains(menu(), "› /quit") {
		t.Fatal(menu())
	}
	m.edit(ctrl('n'))
	m.edit(ctrl('n'))
	m.edit(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.input.Value() != "/usage" || menu() != "" {
		t.Fatal(m.input.Value(), menu())
	}
	m.edit(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.input.Value() != "" {
		t.Fatal("completed command wasn't submitted")
	}
	m.input.SetValue("/mo")
	if !strings.Contains(menu(), "› /model") || strings.Contains(menu(), "/new") {
		t.Fatal(menu())
	}
	m.edit(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.input.Value() != "/model " || menu() != "" {
		t.Fatal(m.input.Value(), menu())
	}
	m.input.SetValue("/d")
	m.edit(ctrl('g'))
	if menu() != "" || m.input.Value() != "/d" {
		t.Fatal("C-g discarded the draft or left menu open")
	}
	m.edit(tea.KeyPressMsg{Code: tea.KeyTab})
	if !strings.Contains(menu(), "/diff") {
		t.Fatal(menu())
	}
	for _, text := range []string{"/model selected", "/etc/passwd", "say /help", "/unknown", "/help\n"} {
		if xs := m.editor.menu(text, 60, 5); len(xs) > 0 {
			t.Fatal(xs)
		}
	}
	for w := 1; w <= 45; w++ {
		xs := m.editor.menu("/", w, 2)
		if len(xs) != 2 {
			t.Fatal(w, xs)
		}
		for _, x := range xs {
			if ansi.StringWidth(x) > w {
				t.Errorf("width %d: %s", w, x)
			}
		}
	}
}

func TestEditorEmacsMotion(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.Init()
	m.input.SetValue("one 二三")
	m.edit(alt('b'))
	if col := m.input.Column(); col != 4 {
		t.Fatalf("M-b at %d", col)
	}
	m.edit(ctrl('f'))
	m.edit(ctrl('d'))
	if got := m.input.Value(); got != "one 二" {
		t.Fatal(got)
	}
	m.edit(ctrl('b'))
	m.edit(ctrl('k'))
	if got := m.input.Value(); got != "one " {
		t.Fatal(got)
	}
	m.edit(ctrl('y'))
	m.edit(ctrl('a'))
	m.edit(tea.KeyPressMsg{Code: tea.KeyEsc})
	m.edit(tea.KeyPressMsg{Code: 'f', Text: "f"})
	if col := m.input.Column(); col != 3 {
		t.Fatalf("Esc f at %d", col)
	}
	m.edit(ctrl('e'))
	m.edit(ctrl('w'))
	if m.input.Value() != "one " {
		t.Fatal(m.input.Value())
	}
	m.edit(ctrl('y'))
	m.edit(ctrl('u'))
	if m.input.Value() != "" {
		t.Fatal(m.input.Value())
	}
	m.edit(ctrl('y'))
	if m.input.Value() != "one 二" {
		t.Fatal(m.input.Value())
	}
	m.edit(ctrl('j'))
	m.edit(tea.KeyPressMsg{Code: 'a', Text: "a"})
	if m.input.Value() != "one 二\na" {
		t.Fatal(m.input.Value())
	}
	m.edit(ctrl('p'))
	if m.input.Line() != 0 {
		t.Fatal("C-p")
	}
	m.edit(ctrl('n'))
	if m.input.Line() != 1 {
		t.Fatal("C-n")
	}
	m.edit(ctrl('p'))
	m.edit(ctrl('e'))
	m.edit(ctrl('b'))
	m.edit(ctrl('d'))
	if m.input.Value() != "one \na" {
		t.Fatal("C-d changed the following line", m.input.Value())
	}
	m.input.SetValue("one\ntwo")
	m.edit(ctrl('p'))
	m.edit(ctrl('a'))
	m.edit(ctrl('k'))
	m.edit(ctrl('k'))
	m.edit(ctrl('k'))
	m.edit(ctrl('y'))
	if m.input.Value() != "one\ntwo" {
		t.Fatal("C-y dropped a consecutive kill", m.input.Value())
	}
}

func TestEditorHistoryPaging(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.Init()
	m.input.SetValue("draft")
	m.log.SetContent(strings.Repeat("entry\n", 100))
	m.log.GotoBottom()
	m.edit(tea.KeyPressMsg{Code: tea.KeyPgUp})
	m.edit(tea.KeyPressMsg{Code: tea.KeyLeft})
	if !m.log.AtBottom() || m.input.Column() != 5 {
		t.Fatal("legacy navigation moved the cursor")
	}
	m.edit(tea.KeyPressMsg{Code: tea.KeyEsc})
	m.edit(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if m.log.AtBottom() {
		t.Fatal("Esc v did not page back")
	}
	m.edit(ctrl('v'))
	if !m.log.AtBottom() {
		t.Fatal("C-v did not page forward")
	}
	m.edit(alt('<'))
	if !m.log.AtTop() {
		t.Fatal("M-< did not go to the top")
	}
	m.edit(alt('>'))
	if !m.log.AtBottom() || m.input.Value() != "draft" {
		t.Fatal("M-> did not return to the bottom")
	}
	cancelled := false
	m.cancel = func() { cancelled = true }
	m.edit(ctrl('g'))
	if !cancelled {
		t.Fatal("C-g should cancel a request")
	}
	m.cancel = nil
	m.input.Reset()
	if m.edit(ctrl('d')) == nil {
		t.Fatal("C-d on an empty draft should quit")
	}
}

func TestCommandColumns(t *testing.T) {
	e := editor{extra: []slashCommand{{"/skill:commit", "Draft a message"}, {"/skill:" + strings.Repeat("a", 50), "Long skill"}}}
	for _, width := range []int{32, 80} {
		col := -1
		for i, item := range e.matches("/") {
			e.selected = i
			for _, row := range e.menu("/", width, 5) {
				line := ansi.Strip(row)
				if ansi.StringWidth(line) > width {
					t.Fatal(line)
				}
				if !strings.HasPrefix(line, "› ") {
					continue
				}
				at := strings.Index(line, strings.Fields(item.desc)[0])
				if at < 0 {
					t.Fatal(line)
				}
				got := ansi.StringWidth(line[:at])
				if col != -1 && col != got {
					t.Fatal(line, got, col)
				}
				col = got
			}
		}
	}
}
