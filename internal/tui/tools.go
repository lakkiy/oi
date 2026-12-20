package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type toolView struct {
	command, output, status string
	elapsed                 time.Duration
}

func (m *model) command(cmd string) {
	m.entries = append(m.entries, entry{tool: &toolView{command: plain(cmd)}})
}

func (m *model) result(text string, elapsed time.Duration) {
	// A restored history can start midway through a batch of calls.
	n := len(m.entries)
	if n == 0 || m.entries[n-1].tool == nil || m.entries[n-1].tool.status != "" {
		m.command("")
	}
	e := &m.entries[len(m.entries)-1]
	e.lines = nil
	t := e.tool
	t.elapsed = elapsed
	text = strings.TrimRight(text, "\n")
	i := strings.LastIndexByte(text, '\n')
	t.status = inline(text[i+1:])
	if i >= 0 {
		t.output = plain(text[:i])
	}
}

func (t *toolView) render(width int, expanded bool) []string {
	w := max(1, width-2)
	var rows []string
	command := wrap(t.command, w)
	long := len(command) > 2
	if long && !expanded {
		command = []string{command[0], ansi.Truncate(command[1]+"…", w, "…")}
	}
	color, bg, mark := failure, lipgloss.Color("#391e23"), "✗ "
	switch {
	case t.status == "":
		bg = lipgloss.Color("#282a30")
	case strings.HasPrefix(t.status, "[exit 0]"):
		color, bg, mark = added, lipgloss.Color("#152c23"), "✓ "
	}
	base := lipgloss.NewStyle().Background(bg)
	label := color.Background(bg)
	output := base.Foreground(lipgloss.Color("250"))
	row := func(style lipgloss.Style, line string) {
		rows = append(rows, style.Render(" "+line+strings.Repeat(" ", max(0, width-1-ansi.StringWidth(line)))))
	}
	row(base, "")
	if t.command != "" {
		for _, line := range command {
			row(base.Bold(true).Foreground(lipgloss.Color("254")), line)
		}
		row(base, "")
	}
	if t.status == "" {
		return rows
	}

	const edge = 3
	if t.output != "" {
		lines := wrap(t.output, w)
		diff := strings.HasPrefix(t.output, "diff --git ")
		if len(lines) > 2*edge {
			long = true
			if !expanded {
				hidden := fmt.Sprintf("… %d more lines", len(lines)-2*edge)
				preview := append(lines[:edge:edge], ansi.Truncate(hidden, w, "…"))
				lines = append(preview, lines[len(lines)-edge:]...)
			}
		}
		for _, line := range lines {
			style := output
			if diff {
				style = diffStyle(line, base)
			}
			row(style, line)
		}
		row(base, "")
	}
	status := mark + t.status
	if t.elapsed > 0 {
		duration := t.elapsed.Round(time.Millisecond).String()
		if t.elapsed < time.Millisecond {
			duration = "<1ms"
		}
		status += " · " + duration
	}
	if long {
		if expanded {
			status += " · C-o collapse"
		} else {
			status += " · C-o expand"
		}
	}
	for _, line := range wrap(status, w) {
		row(label, line)
	}
	row(base, "")
	return rows
}

// Keep the same entry visible when tools above the viewport change height.
func (m *model) toggleTools() {
	follow, top := m.log.AtBottom(), m.log.YOffset()
	m.expandTools = !m.expandTools
	offset := 0
	for i := range m.entries {
		e := &m.entries[i]
		before := len(e.lines)
		if e.tool != nil {
			e.lines = e.tool.render(m.width, m.expandTools)
			if offset+before <= top {
				top += len(e.lines) - before
			} else if top >= offset {
				top = offset + min(top-offset, len(e.lines)-1)
			}
		}
		offset += len(e.lines) + 1
	}
	m.refresh(follow)
	if !follow {
		m.log.SetYOffset(top)
	}
}
