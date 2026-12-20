package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/lakkiy/oi/internal/session"
)

func (m *model) goal(arg string) tea.Cmd {
	g := m.cfg.Goal
	var start string
	switch arg {
	case "", "status":
		body := "No session goal."
		if g.Text != "" {
			body = g.Status + " · " + g.Text
		}
		m.note("Goal", body+"\n/goal <objective> · /goal pause · resume · done · clear")
		return nil
	case "clear", "off":
		g = session.Goal{}
	case "pause", "resume", "done":
		if g.Text == "" {
			m.note("Goal", "No session goal.")
			return nil
		}
		switch arg {
		case "resume":
			g.Status = "active"
			start = "Resume the session goal from the saved progress."
		case "pause":
			g.Status = "paused"
		case "done":
			g.Status = "done"
		}
	default:
		text := strings.TrimSpace(strings.TrimPrefix(arg, "set "))
		g = session.Goal{Text: text, Status: "active"}
		start = text
	}
	if m.cfg.SaveGoal == nil {
		return nil
	}
	if g.Text == "" && m.cfg.SessionID == "" {
		m.note("Goal", "No session goal.")
		return nil
	}
	id, err := m.cfg.SaveGoal(g)
	if err != nil {
		m.note("Error", err.Error())
		return nil
	}
	m.cfg.SessionID, m.cfg.Goal = id, g
	if g.Text == "" {
		m.note("Goal", "Cleared.")
		return nil
	}
	if start == "" {
		m.note("Goal", g.Status+" · "+g.Text)
		return nil
	}
	if m.cfg.Hint != "" || m.cfg.Send == nil {
		m.note("Goal", "Saved. Select a model and use /goal resume.")
		return nil
	}
	m.userMessage(start)
	return m.start(start, -1)
}
