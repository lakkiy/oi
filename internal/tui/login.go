package tui

import (
	"fmt"
	"maps"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/config"
)

type loginForm struct {
	name, step, problem string
	conn                config.Connection
	field               textinput.Model
}

func (f *loginForm) ask(step string) {
	f.step, f.problem = step, ""
	f.field = textinput.New()
	f.field.Prompt = "› "
	f.field.SetVirtualCursor(false)
	f.field.CharLimit = 4096
	if step == "key" {
		f.field.EchoMode = textinput.EchoPassword
	}
	f.field.Focus()
}

func (m *model) loginPrompt() string {
	f := m.login
	label := "Custom provider name"
	switch f.step {
	case "url":
		label = f.name + " · Base URL including /v1 if needed"
	case "type":
		label = "API · 1 Chat Completions (default)   2 Responses"
	case "key":
		label = fmt.Sprintf("%s · API key for %s · C-g cancel", f.name, f.conn.BaseURL)
		if strings.HasPrefix(f.conn.BaseURL, "http://") {
			label = "Plain HTTP · " + label
		}
	}
	if f.problem != "" {
		return failure.Render(ansi.Truncate(f.problem, m.width, "…"))
	}
	return amber.Render(ansi.Truncate(inline(label), m.width, "…"))
}

func (m *model) beginLogin(arg string) tea.Cmd {
	if m.cfg.Settings == nil {
		return nil
	}
	if arg == "" {
		return m.openChoices("/login")
	}
	f := &loginForm{name: arg}
	if arg == "custom" {
		f.ask("name")
	} else {
		f.conn = m.cfg.Settings.ConnectionFor(arg)
		if !config.ValidName(arg) || f.conn.BaseURL == "" {
			m.note("Login", "Choose a connection or use /login custom.")
			return nil
		}
		f.ask("key")
	}
	m.login = f
	return nil
}

func (m *model) loginUpdate(msg tea.Msg) tea.Cmd {
	f := m.login
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "ctrl+c", "ctrl+g", "esc":
			m.login = nil
			return nil
		case "enter", "ctrl+m":
			v := strings.TrimSpace(f.field.Value())
			switch f.step {
			case "name":
				if !config.ValidName(v) || m.cfg.Settings.ConnectionFor(v).BaseURL != "" {
					f.problem = "Enter a new name using letters, numbers, dots, dashes or underscores."
					return nil
				}
				f.name = v
				f.ask("url")
			case "url":
				if err := config.ValidateURL(v); err != nil {
					f.problem = err.Error()
					return nil
				}
				f.conn.BaseURL = v
				f.ask("type")
			case "type":
				switch v {
				case "", "1", "openai-chat":
					f.conn.Type = "openai-chat"
				case "2", "openai-responses":
					f.conn.Type = "openai-responses"
				default:
					f.problem = "Enter 1 or 2."
					return nil
				}
				f.ask("key")
			case "key":
				if err := m.cfg.Settings.Login(f.name, f.conn, v); err != nil {
					f.field.Reset()
					f.problem = "Could not save login. Check the key and oi home permissions."
					return nil
				}
				m.login = nil
				m.cfg.Models = m.cfg.Settings.KnownModels()
				if _, _, err := m.cfg.Settings.Resolve(m.cfg.Model); err == nil {
					m.cfg.Hint = ""
				}
				m.note("Login", "Saved "+f.name+". Select a model with /model.")
				m.refresh(true)
				refresh := m.refreshCatalog()
				m.openChoices("/model")
				m.input.SetValue("/model " + f.name + "/")
				return refresh
			}
			return nil
		}
	}
	f.problem = ""
	var cmd tea.Cmd
	f.field, cmd = f.field.Update(msg)
	return cmd
}

type catalogMsg struct {
	generation int
	items      []string
	err        error
}

func (m *model) refreshCatalog() tea.Cmd {
	if m.cfg.Settings == nil {
		return nil
	}
	m.catalogGeneration++
	gen, ctx := m.catalogGeneration, m.ctx
	// A login may replace a connection while the previous refresh is in flight.
	cfg := *m.cfg.Settings
	cfg.Providers = maps.Clone(cfg.Providers)
	m.catalogHint = "Loading models…"
	return func() tea.Msg {
		items, err := cfg.DiscoverAll(ctx)
		return catalogMsg{gen, items, err}
	}
}
