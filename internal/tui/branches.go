package tui

import (
	"fmt"
	"strings"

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
	c := &choices{command: command, points: map[string]session.Point{}, hint: "Select a prompt to edit or a reply to branch · C-g cancel"}
	if command == "/fork" {
		c.hint = "Fork before a prompt · Enter to edit · C-g cancel"
	}
	for i, p := range points {
		text := ansi.Truncate(inline(p.Text), 140, "…")
		role := p.Role
		if p.Role == "tip" {
			role = "tip " + p.ID[:min(len(p.ID), 7)]
		}
		indent := ""
		if p.Depth > 0 {
			indent = strings.Repeat("│ ", min(p.Depth-1, 7))
			switch {
			case p.Role == "tip":
				indent += "└─ "
			case i == 0 || points[i-1].Depth < p.Depth:
				indent += "├─ "
			default:
				indent += "│  "
			}
		}
		row := fmt.Sprintf("%s%d %s  %s", indent, i+1, role, text)
		if p.ID == m.cfg.SessionID {
			c.index = i
			if p.Role == "tip" {
				c.current = row
			}
		}
		c.items = append(c.items, row)
		c.points[row] = p
	}
	m.choices = c
	m.input.SetValue(command + " ")
}

func (m *model) moveTo(p session.Point, fork bool) {
	m.closeChoices()
	m.input.Reset()
	defer m.refresh(true)
	d, err := m.cfg.Split(p, fork)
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
	m.note("Session", s.Title+" · "+s.ID[:min(7, len(s.ID))])
	m.input.SetValue(plain(d.Draft))
}
