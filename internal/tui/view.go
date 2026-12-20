package tui

import (
	"encoding/json"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/provider"
)

var (
	accent = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("37"))
	muted  = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	strong = lipgloss.NewStyle().Bold(true)
)

// Untrusted text must not be able to issue commands to the terminal.
func plain(s string) string {
	s = strings.ReplaceAll(ansi.Strip(s), "\t", "    ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, s)
}

func inline(s string) string { return strings.ReplaceAll(plain(s), "\n", " ") }

func (m *model) restore(history []provider.Message) {
	for _, msg := range history {
		switch msg.Role {
		case "user":
			m.note("You", msg.Content)
		case "assistant":
			if msg.Content != "" {
				m.note("oi", msg.Content)
			}
			for _, call := range msg.Calls {
				var args struct{ Command string }
				if json.Unmarshal([]byte(call.Arguments), &args) == nil {
					m.command(args.Command)
				}
			}
		case "tool":
			m.result(msg.Content)
		}
	}
}

func (m *model) note(label, body string) {
	m.entries = append(m.entries, card(label, body))
}

func card(label, body string) string {
	style := strong
	if label == "oi" {
		style = accent
	}
	return style.Render(inline(label)) + "\n" + strings.TrimSpace(plain(body))
}

func (m *model) command(cmd string) {
	m.entries = append(m.entries, muted.Render("$ "+ansi.Truncate(inline(cmd), 180, "…")))
}

func (m *model) result(s string) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	m.entries = append(m.entries, muted.Render("  "+ansi.Truncate(inline(s), 100, "…")))
}

func (m *model) finishReply() {
	if m.reply.Len() > 0 {
		m.note("oi", m.reply.String())
		m.reply.Reset()
	}
}

func (m *model) resize(width, height int) {
	m.width, m.height = max(1, width), max(1, height)
	m.input.SetWidth(m.width)
	m.input.SetHeight(min(3, max(1, height-4)))
	m.log.SetHeight(max(1, height-m.input.Height()-3))
	m.log.SetWidth(m.width)
	m.refresh(true)
}

func (m *model) refresh(follow bool) {
	lines := m.entries
	if m.reply.Len() > 0 {
		lines = append(lines, card("oi", m.reply.String()))
	}
	m.log.SetContent(strings.Join(lines, "\n\n"))
	if follow {
		m.log.GotoBottom()
	}
}

func screen(content string) tea.View {
	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

func (m *model) View() tea.View {
	if m.height < 5 || m.width < 10 {
		return screen(ansi.Truncate("oi · Resize terminal", m.width, ""))
	}
	title := accent.Render("oi") + "  " + strong.Render(inline(m.cfg.Model)) + "  " + muted.Render(inline(m.cfg.Workspace))
	status := "/help · Ctrl+C quit"
	if m.cancel != nil {
		status = "Working · Ctrl+C stop"
	}
	if !m.log.AtBottom() {
		status = "↑ PgDn to follow · " + status
	}
	footer := status + "    " + m.totals()
	return screen(strings.Join([]string{
		ansi.Truncate(title, m.width, "…"),
		m.log.View(),
		muted.Render(strings.Repeat("─", m.width)),
		m.input.View(),
		muted.Render(ansi.Truncate(footer, m.width, "…")),
	}, "\n"))
}
