package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/session"
)

// Pick returns the empty string when the user dismisses the session picker.
func Pick(ctx context.Context, items []session.Session) (string, error) {
	if len(items) == 0 {
		return "", nil
	}
	p := &picker{items: items, width: 80, height: 24}
	_, err := tea.NewProgram(p, tea.WithContext(ctx)).Run()
	return p.selected, err
}

type picker struct {
	items                 []session.Session
	cursor, width, height int
	selected              string
}

func (*picker) Init() tea.Cmd { return nil }

func (p *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "q", "ctrl+c", "ctrl+d":
			return p, tea.Quit
		case "enter":
			p.selected = p.items[p.cursor].ID
			return p, tea.Quit
		case "up", "k":
			p.cursor = max(0, p.cursor-1)
		case "down", "j":
			p.cursor = min(len(p.items)-1, p.cursor+1)
		}
	}
	return p, nil
}

func (p *picker) View() tea.View {
	n := min(max(1, p.height-2), len(p.items))
	start := min(max(0, p.cursor-n/2), len(p.items)-n)
	rows := []string{accent.Render(ansi.Truncate("oi  Resume session", p.width, "…"))}
	for i, s := range p.items[start : start+n] {
		title := inline(s.Title)
		if title == "" {
			title = "Untitled"
		}
		text := s.Updated.Local().Format("01/02 15:04") + "   " + title
		if p.width < 40 {
			text = title
		}
		text = ansi.Truncate(text, max(1, p.width-2), "…")
		if start+i == p.cursor {
			rows = append(rows, accent.Render("› "+text))
		} else {
			rows = append(rows, "  "+text)
		}
	}
	s := p.items[p.cursor]
	hint := "Enter resume · Esc cancel    " + inline(s.Model+"  "+s.ID)
	rows = append(rows, muted.Render(ansi.Truncate(hint, p.width, "…")))
	return screen(strings.Join(rows, "\n"))
}
