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
	strong    = lipgloss.NewStyle().Bold(true)
	accent    = strong.Foreground(lipgloss.Color("42"))
	user      = lipgloss.NewStyle().Foreground(lipgloss.Color("111"))
	muted     = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	thinking  = lipgloss.NewStyle().Foreground(lipgloss.Color("140"))
	amber     = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	failure   = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	added     = lipgloss.NewStyle().Foreground(lipgloss.Color("77"))
	hunk      = lipgloss.NewStyle().Foreground(lipgloss.Color("38"))
	band      = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("254"))
	errorBand = lipgloss.NewStyle().Background(lipgloss.Color("52")).Foreground(lipgloss.Color("224"))
	comment   = muted.Italic(true)
	rule      = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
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
	commands := make(map[string]string)
	for _, msg := range history {
		switch msg.Role {
		case "user":
			m.userMessage(msg.Content)
		case "assistant":
			if msg.Content != "" {
				m.note("oi", msg.Content)
			}
			for _, call := range msg.Calls {
				var args struct{ Command string }
				if json.Unmarshal([]byte(call.Arguments), &args) == nil {
					commands[call.ID] = args.Command
				}
			}
		case "tool":
			if cmd, ok := commands[msg.CallID]; ok {
				m.command(cmd)
				delete(commands, msg.CallID)
			}
			m.result(msg.Content, msg.ToolDuration)
		}
	}
}

type entry struct {
	text  string
	kind  string
	lines []string
	tool  *toolView
}

func (m *model) userMessage(text string) {
	m.entries = append(m.entries, entry{kind: "user", text: plain(text)})
}

func summaryEntry(text string) entry {
	return entry{kind: "comment", text: strings.TrimSpace(plain(text))}
}

// Add the gutter and background after wrapping so that continuation rows
// keep the same indentation and fill the terminal even after a resize.
func (e entry) render(width int) []string {
	switch e.kind {
	case "user", "error":
		style := band
		if e.kind == "error" {
			style = errorBand
		}
		rows := wrap(e.text, max(1, width-2))
		for i, line := range rows {
			rows[i] = style.Render(" " + line + strings.Repeat(" ", max(0, width-1-ansi.StringWidth(line))))
		}
		pad := style.Render(strings.Repeat(" ", width))
		return append(append([]string{pad}, rows...), pad)
	case "assistant", "comment":
		w := max(1, width-2)
		var rows []string
		if e.kind == "assistant" {
			rows = markdown(e.text, w)
		} else {
			rows = wrap(e.text, w)
		}
		for i, line := range rows {
			if line == "" {
				continue
			}
			if e.kind == "comment" {
				line = comment.Render(line)
			}
			rows[i] = " " + line
		}
		return rows
	default:
		return wrap(e.text, width)
	}
}

func (m *model) note(label, body string) {
	if label == "Error" {
		m.entries = append(m.entries, entry{kind: "error", text: "Error\n" + strings.TrimSpace(plain(body))})
		return
	}
	if label == "oi" {
		m.entries = append(m.entries, entry{kind: "assistant", text: plain(body)})
		return
	}
	m.entries = append(m.entries, entry{text: card(label, body)})
}

func card(label, body string) string {
	body = strings.TrimSpace(plain(body))
	style := strong
	switch label {
	case "Stopped", "Warning", "Retry", "Setup":
		style = amber.Bold(true)
	case "Diff":
		style, body = hunk.Bold(true), highlightDiff(body)
	}
	return style.Render(inline(label)) + "\n" + body
}

func diffStyle(line string, base lipgloss.Style) lipgloss.Style {
	switch {
	case strings.HasPrefix(line, "diff --git "), strings.HasPrefix(line, "+++ "), strings.HasPrefix(line, "--- "):
		return base.Bold(true)
	case strings.HasPrefix(line, "@@"):
		return base.Inherit(hunk)
	case strings.HasPrefix(line, "+"):
		return base.Inherit(added)
	case strings.HasPrefix(line, "-"):
		return base.Inherit(failure)
	case strings.HasPrefix(line, "index "):
		return base.Inherit(muted)
	}
	return base
}

func highlightDiff(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = diffStyle(line, lipgloss.NewStyle()).Render(line)
	}
	return strings.Join(lines, "\n")
}

func (m *model) finishSummary() {
	if m.summary.Len() > 0 {
		m.entries = append(m.entries, summaryEntry(m.summary.String()))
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
	m.input.SetWidth(m.width)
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
		if strings.HasPrefix(line, "\x1b[") && strings.Count(line, "\x1b[") == 2 {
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
	lastKind := ""
	appendRows := func(kind string, lines []string) {
		if len(lines) == 0 {
			return
		}
		lastKind = kind
		if len(rows) > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, lines...)
	}
	for i := range m.entries {
		e := &m.entries[i]
		if e.lines == nil {
			if e.tool != nil {
				e.lines = e.tool.render(m.width, m.expandTools)
			} else {
				e.lines = e.render(m.width)
			}
		}
		appendRows(e.kind, e.lines)
	}
	if m.summary.Len() > 0 {
		summary := summaryEntry(m.summary.String())
		appendRows(summary.kind, summary.render(m.width))
	}
	if m.reply.Len() > 0 {
		reply := entry{kind: "assistant", text: plain(m.reply.String())}
		appendRows(reply.kind, reply.render(m.width))
	}
	// Keep the final text off the rule without doubling the gap when
	// another message arrives.
	if lastKind == "assistant" && rows[len(rows)-1] != "" {
		rows = append(rows, "")
	}
	m.log.SetContentLines(rows)
	m.layout(follow)
}

func (m *model) contextLabel() string {
	label := fmt.Sprintf("context %d", m.cfg.ContextInput)
	if m.cfg.Window != nil {
		if n := m.cfg.Window(m.cfg.Model); n > 0 {
			label += fmt.Sprintf("/%d", n)
		}
	}
	return label
}

func tokens(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	divisor, unit := 1000, "k"
	if n >= 999950 {
		divisor, unit = 1000000, "M"
	}
	value := fmt.Sprintf("%.1f", float64(n)/float64(divisor))
	return strings.TrimSuffix(value, ".0") + unit
}

func modelLabel(name string) string {
	spec, err := provider.ParseModel(name)
	if err != nil {
		return inline(name)
	}
	label := "(" + spec.Provider + ") " + spec.Model
	if spec.Effort != "" {
		label += " • " + spec.Effort
	}
	return label
}

func speedLabel(rate float64) string {
	if rate < 1 {
		return "<1 tok/s"
	}
	return fmt.Sprintf("%.0f tok/s", rate)
}

func (m *model) footer() string {
	u := m.cfg.Usage
	rate := 0.0
	if u.Input > 0 {
		rate = 100 * float64(u.Cached) / float64(u.Input)
	}
	used := m.cfg.ContextInput
	ctx := tokens(used) + "/?"
	if m.cfg.Window != nil {
		if limit := m.cfg.Window(m.cfg.Model); limit > 0 {
			ctx = fmt.Sprintf("%.1f%%/%s", 100*float64(used)/float64(limit), tokens(limit))
		}
	}
	counts := fmt.Sprintf("↑%s ↓%s", tokens(u.Input), tokens(u.Output))
	stats := fmt.Sprintf(" CH%.0f%% %s", rate, ctx)
	project := ""
	if m.cfg.Workspace != "" {
		project = "   " + user.Bold(true).Render(inline(filepath.Base(m.cfg.Workspace)))
	}
	branch := ""
	if m.branch != "" {
		branch = muted.Render(" (") + added.Render(m.branch) + muted.Render(")")
	}
	model := modelLabel(m.cfg.Model)
	// Drop the branch before the speed if both would crowd out the model.
	if u.OutputRate > 0 {
		speed := " " + speedLabel(u.OutputRate)
		space := m.width - ansi.StringWidth(counts+speed+stats+project+model) - 2
		if space >= 0 {
			counts += speed
			if space < ansi.StringWidth(branch) {
				branch = ""
			}
		}
	}
	left := muted.Render(counts+stats) + project + branch
	room := m.width - ansi.StringWidth(left)
	if room < 14 || m.cfg.Model == "" {
		return ansi.Truncate(left, m.width, "…")
	}
	right := thinking.Render(ansi.Truncate(model, room-2, "…"))
	return left + strings.Repeat(" ", room-ansi.StringWidth(right)) + right
}

func (m *model) menu() []string {
	// Leave at least one line of history visible above the composer.
	limit := m.height - m.input.Height() - 4
	if m.choices != nil {
		if m.choices.tree != nil {
			return nil
		}
		return m.choices.menu(m.input.Value(), m.width, limit)
	}
	return m.editor.menu(m.input.Value(), m.width, limit)
}

func (m *model) layout(follow bool) {
	// Reserve the separator, a blank row below the draft and the footer.
	height := m.height - m.input.Height() - 3 - len(m.menu())
	m.log.SetHeight(max(1, height))
	if follow || m.log.PastBottom() {
		m.log.GotoBottom()
	}
}

func (m *model) separator() string {
	var parts []string
	if m.cancel != nil {
		elapsed := time.Since(m.started)
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		spinner := frames[int(elapsed/(150*time.Millisecond))%len(frames)]
		parts = append(parts, thinking.Render(fmt.Sprintf("%c %s  %ds", spinner, m.activity, int(elapsed.Seconds()))), muted.Render("C-g stop"))
	}
	if m.cfg.Goal.Text != "" {
		parts = append(parts, muted.Render("Goal · "+m.cfg.Goal.Status+"  "+inline(m.cfg.Goal.Text)))
	}
	if !m.log.AtBottom() {
		parts = append(parts, muted.Render("M-> follow"))
	}
	if len(parts) == 0 {
		return rule.Render(strings.Repeat("─", m.width))
	}
	label := ansi.Truncate(strings.Join(parts, "   "), m.width-6, "…")
	tail := m.width - 4 - ansi.StringWidth(label)
	return rule.Render("──") + " " + label + " " + rule.Render(strings.Repeat("─", tail))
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
	if m.choices != nil && m.choices.tree != nil {
		return m.treeView()
	}
	rows := []string{m.log.View()}
	rows = append(rows, m.menu()...)
	rows = append(rows, m.separator())
	if m.login != nil {
		field := m.login.field
		field.SetWidth(m.width - 3)
		rows = append(rows, field.View(), "", m.loginPrompt())
		v := screen(strings.Join(rows, "\n"))
		v.Cursor = field.Cursor()
		if v.Cursor != nil {
			v.Cursor.Y = m.height - 3
		}
		return v
	}
	rows = append(rows, m.input.View(), "", m.footer())
	v := screen(strings.Join(rows, "\n"))
	v.MouseMode = tea.MouseModeCellMotion
	v.Cursor = m.input.Cursor()
	if v.Cursor != nil {
		v.Cursor.Y += m.height - 2 - m.input.Height()
	}
	return v
}
