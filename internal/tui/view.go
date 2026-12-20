package tui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/provider"
)

var (
	strong   = lipgloss.NewStyle().Bold(true)
	accent   = strong.Foreground(lipgloss.Color("42"))
	user     = lipgloss.NewStyle().Foreground(lipgloss.Color("111"))
	muted    = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	thinking = lipgloss.NewStyle().Foreground(lipgloss.Color("140"))
	amber    = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	failure  = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	added    = lipgloss.NewStyle().Foreground(lipgloss.Color("77"))
	hunk     = lipgloss.NewStyle().Foreground(lipgloss.Color("38"))
	frame    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("68"))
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

type entry struct {
	text    string
	command bool
	lines   []string
}

func (m *model) note(label, body string) {
	m.entries = append(m.entries, entry{text: card(label, body)})
}

func card(label, body string) string {
	body = strings.TrimSpace(plain(body))
	style := strong
	switch label {
	case "oi":
		style, body = accent, highlight(body, false)
	case "You":
		style, body = user.Bold(true), coloredLines(user, body)
	case "Thinking":
		style, body = thinking.Bold(true), coloredLines(muted, body)
	case "Error":
		style, body = failure.Bold(true), coloredLines(failure, body)
	case "Stopped", "Warning", "Retry", "Setup":
		style = amber.Bold(true)
	case "Diff":
		style, body = hunk.Bold(true), highlight(body, true)
	}
	return style.Render(inline(label)) + "\n" + body
}

// Style lines separately so a long paragraph cannot pad every other line.
func coloredLines(style lipgloss.Style, text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = style.Render(line)
	}
	return strings.Join(lines, "\n")
}

func highlight(text string, patch bool) string {
	lines := strings.Split(text, "\n")
	inDiff, fenced := patch, false
	for i, line := range lines {
		switch {
		case !patch && strings.HasPrefix(strings.TrimSpace(line), "```"):
			tag := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "```"))
			fenced = !fenced
			inDiff = fenced && (tag == "diff" || tag == "patch")
			lines[i] = muted.Render(line)
		case !inDiff:
			if !fenced && strings.HasPrefix(line, "#") && strings.Contains(line, " ") {
				lines[i] = strong.Render(line)
			}
		case strings.HasPrefix(line, "diff --git "), strings.HasPrefix(line, "+++ "), strings.HasPrefix(line, "--- "):
			lines[i] = strong.Render(line)
		case strings.HasPrefix(line, "@@"):
			lines[i] = hunk.Render(line)
		case strings.HasPrefix(line, "+"):
			lines[i] = added.Render(line)
		case strings.HasPrefix(line, "-"):
			lines[i] = failure.Render(line)
		case strings.HasPrefix(line, "index "):
			lines[i] = muted.Render(line)
		}
	}
	return strings.Join(lines, "\n")
}

func (m *model) command(cmd string) {
	m.entries = append(m.entries, entry{text: amber.Render("$ " + ansi.Truncate(inline(cmd), 220, "…")), command: true})
}

func (m *model) result(s string) {
	lines := strings.Split(strings.TrimSpace(plain(s)), "\n")
	status := ansi.Truncate(lines[len(lines)-1], 120, "…")
	lines = lines[:len(lines)-1]
	ok := strings.HasPrefix(status, "[exit 0]")
	result := failure.Render("✗ " + status)
	if ok {
		result = added.Render("✓ " + status)
	}
	switch {
	case len(lines) > 0 && strings.HasPrefix(lines[0], "diff --git "):
		preview := highlight(strings.Join(lines[:min(len(lines), 18)], "\n"), true)
		if len(lines) > 18 {
			preview += "\n" + muted.Render("…  /diff for tracked changes")
		}
		result += "\n" + preview
	case !ok && len(lines) > 0:
		for _, line := range lines[max(0, len(lines)-3):] {
			result += "\n" + muted.Render(ansi.Truncate(line, 180, "…"))
		}
	}
	// Keep the status attached to its command even when restoring history.
	if n := len(m.entries); n > 0 && m.entries[n-1].command {
		e := &m.entries[n-1]
		e.text += "\n" + result
		e.command, e.lines = false, nil
	} else {
		m.entries = append(m.entries, entry{text: result})
	}
}

func (m *model) finishSummary() {
	if m.summary.Len() > 0 {
		m.note("Thinking", m.summary.String())
		m.summary.Reset()
	}
}

func (m *model) finishReply() {
	m.finishSummary()
	if m.reply.Len() > 0 {
		m.note("oi", m.reply.String())
		m.reply.Reset()
	}
}

func (m *model) resize(width, height int) {
	follow := m.width == 0 || m.log.AtBottom()
	m.width, m.height = max(1, width), max(1, height)
	m.input.MaxHeight = min(6, max(1, height/4))
	m.input.SetWidth(max(1, m.width-2))
	if m.width != m.log.Width() {
		for i := range m.entries {
			m.entries[i].lines = nil
		}
	}
	m.log.SetWidth(m.width)
	m.refresh(follow)
}

// Wrap whole graphemes once at each width. Cutting at fixed cell offsets
// can drop a wide character at the edge of a row.
func wrap(text string, width int) []string {
	var rows []string
	for line := range strings.SplitSeq(text, "\n") {
		if len(line) <= width {
			rows = append(rows, line)
			continue
		}
		wrapped := ansi.Hardwrap(line, width, true)
		// Our styled lines have a single leading style. Preserve it when the
		// viewport starts halfway through a paragraph.
		if strings.HasPrefix(line, "\x1b[") {
			if style, _, ok := strings.Cut(line, "m"); ok {
				wrapped = strings.ReplaceAll(wrapped, "\n", "\x1b[m\n"+style+"m")
			}
		}
		rows = append(rows, strings.Split(wrapped, "\n")...)
	}
	return rows
}

func (m *model) refresh(follow bool) {
	var rows []string
	appendRows := func(lines []string) {
		if len(rows) > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, lines...)
	}
	for i := range m.entries {
		e := &m.entries[i]
		if e.lines == nil {
			e.lines = wrap(e.text, m.width)
		}
		appendRows(e.lines)
	}
	if m.summary.Len() > 0 {
		appendRows(wrap(card("Thinking", m.summary.String()), m.width))
	}
	if m.reply.Len() > 0 {
		appendRows(wrap(card("oi", m.reply.String()), m.width))
	}
	m.log.SetContentLines(rows)
	m.layout(follow)
}

func (m *model) contextLabel() string {
	label := fmt.Sprintf("ctx %d", m.cfg.ContextInput)
	if m.cfg.Window != nil {
		if n := m.cfg.Window(m.cfg.Model); n > 0 {
			label += fmt.Sprintf("/%d", n)
		}
	}
	return label
}

func (m *model) footer() []string {
	project := user.Bold(true).Render(inline(filepath.Base(m.cfg.Workspace)))
	if m.branch != "" {
		project += muted.Render("  ⎇ ") + added.Render(m.branch)
	}
	left := project + "   " + thinking.Render(inline(m.cfg.Model))
	u := m.cfg.Usage
	right := fmt.Sprintf("in %d  out %d  cache %d  %s", u.Input, u.Output, u.Cached, m.contextLabel())
	if gap := m.width - ansi.StringWidth(left) - ansi.StringWidth(right); gap >= 3 {
		return []string{left + strings.Repeat(" ", gap) + muted.Render(right)}
	}
	rows := []string{ansi.Truncate(left, m.width, "…")}
	if m.height >= 7 {
		rows = append(rows, muted.Render(ansi.Truncate(right, m.width, "…")))
	}
	return rows
}

func (m *model) menu() []string {
	// Leave at least one line of history visible above the composer.
	return m.editor.menu(m.input.Value(), m.width, m.height-m.input.Height()-6)
}

func (m *model) layout(follow bool) {
	height := m.height - m.input.Height() - 2 - len(m.footer()) - len(m.menu())
	if m.height >= 8 {
		height--
	}
	m.log.SetHeight(max(1, height))
	if follow || m.log.PastBottom() {
		m.log.GotoBottom()
	}
}

func (m *model) status() string {
	var parts []string
	if m.cancel != nil {
		elapsed := time.Since(m.started)
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		spinner := frames[int(elapsed/(150*time.Millisecond))%len(frames)]
		parts = append(parts, thinking.Render(fmt.Sprintf("%c %s  %ds", spinner, m.activity, int(elapsed.Seconds()))), muted.Render("C-g stop"))
	}
	if !m.log.AtBottom() {
		parts = append(parts, muted.Render("M-> follow"))
	}
	return ansi.Truncate(strings.Join(parts, "   "), m.width, "…")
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
	rows := []string{m.log.View()}
	if m.height >= 8 {
		rows = append(rows, m.status())
	}
	rows = append(rows, m.menu()...)
	rows = append(rows, frame.Width(m.width).Render(m.input.View()))
	rows = append(rows, m.footer()...)
	return screen(strings.Join(rows, "\n"))
}
