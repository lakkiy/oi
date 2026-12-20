package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
)

type choices struct {
	points                 map[string]session.Point
	command, current, hint string
	items                  []string
	index                  int
}

func (m *model) closeChoices() { m.choices = nil }

func (m *model) openChoices(command string) tea.Cmd {
	m.closeChoices()
	spec, _ := provider.ParseModel(m.cfg.Model)
	c := &choices{command: command}
	m.choices = c
	m.input.SetValue(command + " ")
	if command == "/login" {
		c.items = m.cfg.Settings.LoginNames()
		c.hint = "OpenRouter · DeepSeek · Custom or saved connection"
		return nil
	}
	if command == "/thinking" {
		c.items = append([]string{"default"}, provider.Efforts()...)
		c.current = spec.Effort
		if c.current == "" {
			c.current = "default"
		}
		c.index = max(0, slices.Index(c.items, c.current))
		return nil
	}
	if spec.Model != "" {
		c.current = spec.Provider + "/" + spec.Model
		c.items = []string{c.current}
	}
	c.add(m.cfg.Models)
	c.add(m.catalog)
	c.hint = m.catalogHint
	if len(m.catalog) == 0 && m.catalogHint != "Loading models…" {
		return m.refreshCatalog()
	}
	return nil
}

func (c *choices) add(items []string) {
	seen := make(map[string]bool, len(c.items))
	for _, item := range c.items {
		seen[item] = true
	}
	for _, item := range items {
		if _, err := provider.ParseModel(item); err == nil && !seen[item] {
			c.items = append(c.items, item)
			seen[item] = true
		}
	}
}

func (c *choices) matches(value string) []string {
	query := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(value, c.command)))
	if query == "" {
		return c.items
	}
	var rows []string
	for _, item := range c.items {
		if strings.Contains(strings.ToLower(item), query) {
			rows = append(rows, item)
		}
	}
	return rows
}

func (c *choices) menu(value string, width, limit int) []string {
	if limit < 1 {
		return nil
	}
	hits := c.matches(value)
	var rows []string
	if c.hint != "" && limit > 1 {
		rows = append(rows, muted.Render(ansi.Truncate(c.hint, width, "…")))
		limit--
	}
	if len(hits) == 0 {
		hint := "Type provider/model and press Enter"
		if c.points != nil {
			hint = "No matching messages"
		}
		if c.command == "/thinking" {
			hint = "No matching effort"
		} else if c.command == "/login" {
			hint = "Choose custom to add a provider"
		}
		return append(rows, muted.Render(ansi.Truncate(hint, width, "…")))
	}
	n := min(limit, 6, len(hits))
	index := min(c.index, len(hits)-1)
	offset := min(max(0, index-n/2), len(hits)-n)
	for i, item := range hits[offset : offset+n] {
		prefix, style := "  ", muted
		if offset+i == index {
			prefix, style = "› ", accent
		}
		if item == c.current {
			item += "  · current"
		}
		rows = append(rows, style.Render(ansi.Truncate(prefix+item, width, "…")))
	}
	return rows
}

func (m *model) choose(chord string) (bool, tea.Cmd) {
	c := m.choices
	value := m.input.Value()
	hits := c.matches(value)
	switch chord {
	case "esc", "ctrl+g", "ctrl+c":
		m.closeChoices()
		m.input.Reset()
		return true, nil
	case "ctrl+n", "ctrl+p", "shift+tab":
		if n := len(hits); n > 0 {
			step := 1
			if chord != "ctrl+n" {
				step = -1
			}
			c.index = (c.index + n + step) % n
		}
		return true, nil
	case "tab", "ctrl+i", "enter", "ctrl+m":
		if c.points != nil {
			if len(hits) > 0 {
				m.moveTo(c.points[hits[min(c.index, len(hits)-1)]], c.command == "/fork")
			}
			return true, nil
		}
		if len(hits) > 0 {
			value = c.command + " " + hits[min(c.index, len(hits)-1)]
		} else if strings.TrimSpace(value) == c.command {
			return true, nil
		}
		m.closeChoices()
		m.input.SetValue(value)
		if chord == "tab" || chord == "ctrl+i" {
			return true, nil
		}
		return true, m.submit()
	}
	return false, nil
}

// Keep model tags such as :8b and :free intact when changing the effort.
func (m *model) switchModel(command, arg string) error {
	current, err := provider.ParseModel(m.cfg.Model)
	var next provider.ModelSpec
	if command == "/thinking" {
		if err != nil {
			return fmt.Errorf("choose a model first with /model")
		}
		if arg == "default" {
			arg = ""
		} else if !slices.Contains(provider.Efforts(), arg) {
			return fmt.Errorf("unknown thinking level, choose default or %s", strings.Join(provider.Efforts(), ", "))
		}
		next = current
		next.Effort = arg
	} else {
		if !strings.Contains(arg, "/") && current.Provider != "" {
			arg = current.Provider + "/" + arg
		}
		next, err = provider.ParseModel(arg)
		if err != nil {
			return err
		}
		if next.Effort == "" && next.Provider == current.Provider {
			next.Effort = current.Effort
		}
	}
	name := next.String()
	if m.cfg.ChangeModel != nil {
		if err := m.cfg.ChangeModel(name); err != nil {
			return err
		}
	}
	if m.cfg.Model != name {
		m.cfg.Usage.OutputRate = 0
	}
	m.cfg.Model, m.cfg.Hint = name, ""
	m.note("Model", modelLabel(name))
	return nil
}

// Suggest only a unique spelling from the same connection. A similar name
// on another provider could send the conversation to a different endpoint.
func (m *model) suggestedModel() string {
	current, err := provider.ParseModel(m.cfg.Model)
	if err != nil {
		return ""
	}
	key := func(name string) string { return strings.ToLower(strings.ReplaceAll(name, "-", "")) }
	want := key(current.Model)
	var match string
	for _, models := range [][]string{m.catalog, m.cfg.Models} {
		for _, name := range models {
			spec, err := provider.ParseModel(name)
			if err != nil || spec.Provider != current.Provider || spec.Model == current.Model || key(spec.Model) != want {
				continue
			}
			if match != "" && match != spec.Model {
				return ""
			}
			match = spec.Model
		}
	}
	if match == "" {
		return ""
	}
	current.Model = match
	return current.String()
}
