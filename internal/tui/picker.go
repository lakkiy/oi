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
	meta                  bool
}

func (*picker) Init() tea.Cmd { return nil }

func (p *picker) rows() int { return min(max(1, p.height-1), len(p.items)) }

func (p *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = max(1, msg.Width), max(1, msg.Height)
	case tea.KeyPressMsg:
		switch metaKey(msg, &p.meta).String() {
		case "q", "ctrl+c", "ctrl+g", "ctrl+d":
			return p, tea.Quit
		case "enter", "ctrl+m":
			p.selected = p.items[p.cursor].ID
			return p, tea.Quit
		case "ctrl+p":
			p.cursor = max(0, p.cursor-1)
		case "ctrl+n":
			p.cursor = min(len(p.items)-1, p.cursor+1)
		case "alt+v":
			p.cursor = max(0, p.cursor-p.rows())
		case "ctrl+v":
			p.cursor = min(len(p.items)-1, p.cursor+p.rows())
		case "alt+<", "alt+shift+,":
			p.cursor = 0
		case "alt+>", "alt+shift+.":
			p.cursor = len(p.items) - 1
		}
	}
	return p, nil
}

func (p *picker) View() tea.View {
	n := p.rows()
	start := min(max(0, p.cursor-n/2), len(p.items)-n)
	rows := make([]string, 0, n+1)
	for i, s := range p.items[start : start+n] {
		title := inline(s.Title)
		if title == "" {
			title = "Untitled"
		}
		if p.width >= 40 {
			title = s.Updated.Local().Format("01/02 15:04") + "   " + title
		}
		text := "  " + title
		if start+i == p.cursor {
			text = accent.Render("› " + title)
		}
		rows = append(rows, ansi.Truncate(text, p.width, "…"))
	}
	if p.height > 1 {
		s := p.items[p.cursor]
		hint := "C-p/n move · Enter resume · C-g cancel    " + inline(s.Model+"  "+s.ID)
		rows = append(rows, muted.Render(ansi.Truncate(hint, p.width, "…")))
	}
	return screen(strings.Join(rows, "\n"))
}
