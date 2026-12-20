package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type editor struct {
	extra     []slashCommand
	selected  int
	dismissed string
	meta      bool
	killed    string
	killing   bool
}

type slashCommand struct{ name, desc string }

var commands = []slashCommand{
	{"/help", "Show keys and commands"},
	{"/usage", "Show token counts"},
	{"/model", "Switch model"},
	{"/login", "Connect a provider"},
	{"/thinking", "Set reasoning effort"},
	{"/goal", "Show or set the session goal"},
	{"/compact", "Summarize working context"},
	{"/diff", "Show working tree changes"},
	{"/retry", "Retry the last request"},
	{"/tree", "Navigate conversation branches"},
	{"/fork", "Fork at a previous prompt"},
	{"/name", "Set session display name"},
	{"/new", "Start a new session"},
	{"/clear", "Clear the display"},
	{"/quit", "Exit oi"},
}

func configureEditor(input *textarea.Model) {
	// Bind our own map so a library upgrade cannot reclaim a chord such
	// as C-v for clipboard paste or C-g for select-all.
	bind := func(keys ...string) key.Binding { return key.NewBinding(key.WithKeys(keys...)) }
	input.KeyMap = textarea.KeyMap{
		CharacterBackward:          bind("ctrl+b"),
		CharacterForward:           bind("ctrl+f"),
		WordBackward:               bind("alt+b"),
		WordForward:                bind("alt+f"),
		LineNext:                   bind("ctrl+n"),
		LinePrevious:               bind("ctrl+p"),
		LineStart:                  bind("ctrl+a"),
		LineEnd:                    bind("ctrl+e"),
		DeleteWordBackward:         bind("ctrl+w", "alt+backspace"),
		DeleteWordForward:          bind("alt+d"),
		DeleteAfterCursor:          bind("ctrl+k"),
		DeleteBeforeCursor:         bind("ctrl+u"),
		DeleteCharacterBackward:    bind("backspace", "shift+backspace", "ctrl+h"),
		SelectCharacterForward:     bind("ctrl+d", "delete"),
		TransposeCharacterBackward: bind("ctrl+t"),
		InsertNewline:              bind("ctrl+j", "shift+enter", "alt+enter"),
	}
}

// Some terminals report Meta as a separate Escape followed by a printable
// key. Normalize it before passing the chord through Bubbles' key map.
func metaKey(k tea.KeyPressMsg, pending *bool) tea.KeyPressMsg {
	prefix := *pending
	*pending = k.Code == tea.KeyEsc
	if (prefix && k.Mod == 0 && strings.ContainsRune("bfvd<>", k.Code)) || k.Mod&tea.ModMeta != 0 {
		k.Mod = k.Mod&^tea.ModMeta | tea.ModAlt
		k.Text = ""
	}
	return k
}

func (e editor) matches(text string) []slashCommand {
	if !strings.HasPrefix(text, "/") || text == e.dismissed {
		return nil
	}
	var hits []slashCommand
	for _, cmd := range append(commands[:len(commands):len(commands)], e.extra...) {
		if strings.HasPrefix(cmd.name, text) {
			hits = append(hits, cmd)
		}
	}
	return hits
}

func (e editor) menu(text string, width, maxRows int) []string {
	hits := e.matches(text)
	n := min(maxRows, 5, len(hits))
	if n <= 0 || width < 1 {
		return nil
	}
	cursor := min(e.selected, len(hits)-1)
	start := min(max(0, cursor-n/2), len(hits)-n)
	rows := make([]string, 0, n)
	// Measure all matches so scrolling does not shift the descriptions.
	column := 0
	for _, c := range hits {
		column = max(column, ansi.StringWidth(c.name))
	}
	column = min(column, max(9, width/2))
	for i, c := range hits[start : start+n] {
		prefix, style := "  ", muted
		if start+i == cursor {
			prefix, style = "› ", accent
		}
		name := ansi.Truncate(c.name, column, "…")
		row := prefix + name + strings.Repeat(" ", column-ansi.StringWidth(name)+2) + c.desc
		rows = append(rows, style.Render(ansi.Truncate(row, width, "…")))
	}
	return rows
}

func (m *model) edit(k tea.KeyPressMsg) tea.Cmd {
	e := &m.editor
	k = metaKey(k, &e.meta)
	chord := k.String()
	before := m.input.Value()
	continuing := e.killing
	e.killing = false
	if m.choices != nil && !strings.HasPrefix(before, m.choices.command+" ") {
		m.closeChoices()
	}
	if c := m.choices; c != nil {
		if handled, cmd := m.choose(chord); handled {
			return cmd
		}
		defer func() {
			value := m.input.Value()
			if !strings.HasPrefix(value, c.command+" ") {
				m.closeChoices()
			} else if value != before {
				c.index = 0
			}
		}()
	}
	if hits := e.matches(before); len(hits) > 0 {
		e.selected = min(e.selected, len(hits)-1)
		switch chord {
		case "ctrl+n":
			e.selected = (e.selected + 1) % len(hits)
			return nil
		case "ctrl+p", "shift+tab":
			e.selected = (e.selected + len(hits) - 1) % len(hits)
			return nil
		case "ctrl+g", "esc":
			e.dismissed = before
			e.selected = 0
			e.meta = false
			return nil
		case "tab", "ctrl+i", "enter", "ctrl+m":
			cmd := hits[e.selected].name
			tab := chord == "tab" || chord == "ctrl+i"
			if (cmd == "/model" || cmd == "/thinking" || cmd == "/login") && m.cancel == nil {
				e.selected, e.dismissed = 0, ""
				if cmd == "/login" {
					return m.beginLogin("")
				}
				return m.openChoices(cmd)
			}
			if tab && (cmd == "/goal" || cmd == "/name" || strings.HasPrefix(cmd, "/skill:")) {
				cmd += " "
			}
			m.input.SetValue(cmd)
			e.selected = 0
			if tab {
				e.dismissed = cmd
				return nil
			}
			return m.submit()
		}
	}
	switch chord {
	case "tab", "ctrl+i":
		e.dismissed = ""
		return nil
	case "esc":
		return nil
	case "ctrl+c", "ctrl+g":
		if m.cancel != nil {
			m.cancel()
			return nil
		}
		if chord == "ctrl+c" {
			return tea.Quit
		}
		m.input.ClearSelection()
		return nil
	case "ctrl+d":
		if before == "" {
			if m.cancel != nil {
				m.cancel()
				return nil
			}
			return tea.Quit
		}
	case "ctrl+o":
		m.toggleTools()
		return nil
	case "ctrl+l":
		return tea.ClearScreen
	case "alt+v":
		m.log.PageUp()
		return nil
	case "ctrl+v":
		m.log.PageDown()
		return nil
	case "alt+<", "alt+shift+,":
		m.log.GotoTop()
		return nil
	case "alt+>", "alt+shift+.":
		m.log.GotoBottom()
		return nil
	case "ctrl+y":
		if e.killed == "" {
			return nil
		}
		e.dismissed = ""
		e.selected = 0
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(tea.PasteMsg{Content: e.killed})
		return cmd
	case "enter", "ctrl+m":
		e.dismissed = ""
		e.selected = 0
		return m.submit()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	switch chord {
	case "ctrl+d", "delete":
		// Select then delete exactly one grapheme. DeleteCharacterForward
		// can also remove the newline when deleting a line's last glyph.
		m.input.DeleteSelection()
		m.input.SetWidth(m.width)
	case "ctrl+k", "ctrl+u", "ctrl+w", "alt+d", "alt+backspace":
		e.rememberKill(before, &m.input, continuing, chord == "ctrl+k" || chord == "alt+d")
	}
	if m.input.Value() != before {
		e.dismissed = ""
		e.selected = 0
	}
	return cmd
}

func (e *editor) rememberKill(before string, input *textarea.Model, continuing, forward bool) {
	// Bubbles owns Unicode-aware deletion. Its resulting cursor is the
	// start of the removed range, including a newline at a line boundary.
	old, now := []rune(before), []rune(input.Value())
	count := len(old) - len(now)
	if count <= 0 {
		return
	}
	row, start := input.Line(), input.Column()
	for i := 0; row > 0; i++ {
		start++
		if now[i] == '\n' {
			row--
		}
	}
	removed := string(old[start : start+count])
	switch {
	case !continuing:
		e.killed = removed
	case forward:
		e.killed += removed
	default:
		e.killed = removed + e.killed
	}
	e.killing = true
}
