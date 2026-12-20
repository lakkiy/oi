package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
)

type Destination struct {
	Session session.Session
	Goal    session.Goal
	History []provider.Message
	Draft   string
}

func (m *model) branchMenu(command string) {
	if m.cfg.Tree == nil || m.cfg.SessionID == "" {
		m.note("History", "No messages yet.")
		return
	}
	points, err := m.cfg.Tree(command == "/fork")
	if err != nil {
		m.note("Error", err.Error())
		return
	}
	if len(points) == 0 {
		m.note("History", "No messages yet.")
		return
	}
	for i := range points {
		points[i].Text = strings.Join(strings.Fields(inline(points[i].Text)), " ")
	}
	c := &choices{command: command, tree: &treePicker{points: points, fork: command == "/fork", folded: map[int64]bool{}}}
	m.choices = c
	m.input.SetValue(command + " ")
	for i, r := range c.treeRows(m.input.Value()) {
		if r.Current || c.tree.fork && r.Active {
			c.index = i
		}
	}
}

func (m *model) moveTo(p session.Point, fork bool) {
	m.closeChoices()
	m.input.Reset()
	if !fork && p.Current && p.Role != "user" {
		return
	}
	defer m.refresh(true)
	d, err := m.cfg.Navigate(p, fork)
	if err != nil {
		m.note("Error", err.Error())
		return
	}
	s := d.Session
	m.cfg.Model, m.cfg.SessionID, m.cfg.Title, m.cfg.Goal = s.Model, s.ID, s.Title, d.Goal
	m.cfg.Usage = provider.Usage{Input: s.Input, Output: s.Output, Cached: s.Cached}
	m.cfg.ContextInput = s.ContextInput
	m.retryable, m.lastPrompt = false, ""
	m.entries = nil
	m.diffGeneration++
	m.restore(d.History)
	m.cfg.Hint = ""
	if m.cfg.Settings != nil {
		if _, _, err := m.cfg.Settings.Resolve(s.Model); err != nil {
			m.cfg.Hint = err.Error()
			m.note("Setup", m.cfg.Hint)
		}
	}
	if fork {
		m.note("Fork", s.Title+" · "+s.ID[:min(7, len(s.ID))])
	}
	m.input.SetValue(plain(d.Draft))
}

type treePicker struct {
	points []session.Point
	fork   bool
	folded map[int64]bool
	filter int
	rows   []treeRow
	query  string
}

type treeRow struct {
	session.Point
	prefix   string
	children bool
}

// Attach matches to the nearest visible ancestor. Keep identical message
// previews distinct by carrying the id through search and selection.
func (c *choices) treeRows(value string) []treeRow {
	t := c.tree
	query := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(value, c.command)))
	if t.rows != nil && t.query == query {
		return t.rows
	}
	t.query = query
	t.rows = make([]treeRow, 0, len(t.points))
	words := strings.Fields(query)
	visible := map[int64]int64{}
	children := map[int64][]session.Point{}
	for _, p := range t.points {
		parent := visible[p.Parent]
		visible[p.Seq] = parent
		if t.filter == 1 && p.Role == "tool" || t.filter == 2 && p.Role != "user" {
			continue
		}
		match := true
		if len(words) > 0 {
			text := strings.ToLower(p.Role + " " + p.Text)
			for _, word := range words {
				if !strings.Contains(text, word) {
					match = false
					break
				}
			}
		}
		if !match {
			continue
		}
		if t.fork {
			t.rows = append(t.rows, treeRow{Point: p})
			continue
		}
		visible[p.Seq] = p.Seq
		kids := append(children[parent], p)
		if p.Active && len(kids) > 1 {
			copy(kids[1:], kids[:len(kids)-1])
			kids[0] = p
		}
		children[parent] = kids
	}
	// A linear conversation keeps the same indent. Only actual siblings
	// introduce another gutter.
	var visit func(int64, string)
	visit = func(id int64, indent string) {
		for len(children[id]) == 1 {
			p := children[id][0]
			t.rows = append(t.rows, treeRow{p, indent, len(children[p.Seq]) > 0})
			if t.folded[p.Seq] && query == "" {
				return
			}
			id = p.Seq
		}
		kids := children[id]
		for i, p := range kids {
			prefix, next := "├─ ", "│  "
			if i == len(kids)-1 {
				prefix, next = "└─ ", "   "
			}
			t.rows = append(t.rows, treeRow{p, indent + prefix, len(children[p.Seq]) > 0})
			if !t.folded[p.Seq] || query != "" {
				next = indent + next
				visit(p.Seq, ansi.TruncateLeft(next, max(0, ansi.StringWidth(next)-60), ""))
			}
		}
	}
	if !t.fork {
		visit(0, "")
	}
	return t.rows
}

func (m *model) treePage() int { return max(1, m.height-m.input.Height()-3) }

func (m *model) choosePoint(chord string) bool {
	c := m.choices
	t := c.tree
	rows := c.treeRows(m.input.Value())
	n := len(rows)
	switch chord {
	case "esc", "ctrl+g", "ctrl+c":
		m.closeChoices()
		m.input.Reset()
		return true
	case "ctrl+t":
		if !t.fork {
			t.filter = (t.filter + 1) % 3
			t.rows = nil
			c.index = 0
			for i, r := range c.treeRows(m.input.Value()) {
				if r.Active {
					c.index = i
				}
			}
		}
		return true
	}
	if n == 0 {
		return chord == "enter" || chord == "ctrl+m" || chord == "tab" || chord == "ctrl+i"
	}
	c.index = min(n-1, c.index)
	r := rows[c.index]
	switch chord {
	case "ctrl+p", "shift+tab":
		c.index = (c.index + n - 1) % n
	case "ctrl+n":
		c.index = (c.index + 1) % n
	case "alt+v":
		c.index = max(0, c.index-m.treePage())
	case "ctrl+v":
		c.index = min(n-1, c.index+m.treePage())
	case "alt+<", "alt+shift+,":
		c.index = 0
	case "alt+>", "alt+shift+.":
		c.index = n - 1
	case "tab", "ctrl+i":
		if r.children && t.query == "" {
			t.folded[r.Seq] = !t.folded[r.Seq]
			t.rows = nil
		}
	case "enter", "ctrl+m":
		m.moveTo(r.Point, t.fork)
	default:
		return false
	}
	return true
}

func (m *model) treeView() tea.View {
	c := m.choices
	t := c.tree
	rows := c.treeRows(m.input.Value())
	index := min(c.index, len(rows)-1)
	title := "Session tree"
	keys := "Enter navigate · Tab fold · C-t filter · C-g cancel"
	if t.fork {
		title = "Fork session"
		keys = "Enter fork before prompt · C-g cancel"
	} else {
		title += " · " + []string{"all", "no tools", "user only"}[t.filter]
	}
	title = fmt.Sprintf(" %s  (%d/%d)", title, index+1, len(rows))
	w := m.width
	lines := []string{accent.Render(ansi.Truncate(title, w, "…"))}
	n := m.treePage()
	start := max(0, min(index-n/2, len(rows)-n))
	for i, r := range rows[start:min(start+n, len(rows))] {
		marker := "  "
		if r.Active {
			marker = "• "
		}
		if r.Current {
			marker = "● "
		}
		if t.folded[r.Seq] && t.query == "" && r.children {
			marker = "⊞ "
		}
		if t.fork {
			marker = ""
		}
		prefix := ansi.TruncateLeft(r.prefix, max(0, ansi.StringWidth(r.prefix)-max(0, w/2-6)), "")
		kind := r.Role + ": "
		style := added
		switch r.Role {
		case "user":
			style = user
		case "tool":
			style = muted
			kind = "bash: "
		}
		var line string
		if start+i == index {
			line = ansi.Truncate("› "+prefix+marker+kind+r.Text, w, "…")
			line = strong.Background(lipgloss.Color("237")).Foreground(lipgloss.Color("255")).Render(line + strings.Repeat(" ", w-ansi.StringWidth(line)))
		} else {
			line = ansi.Truncate("  "+muted.Render(prefix)+accent.Render(marker)+style.Render(kind)+r.Text, w, "…")
		}
		lines = append(lines, line)
	}
	if len(rows) == 0 {
		lines = append(lines, muted.Render(ansi.Truncate(" No matching messages", w, "…")))
	}
	for len(lines) < n+1 {
		lines = append(lines, "")
	}
	lines = append(lines, rule.Render(strings.Repeat("─", w)), m.input.View(), muted.Render(ansi.Truncate(" "+keys, w, "…")))
	v := screen(strings.Join(lines, "\n"))
	v.MouseMode = tea.MouseModeCellMotion
	v.Cursor = m.input.Cursor()
	if v.Cursor != nil {
		v.Cursor.Y += n + 2
	}
	return v
}
