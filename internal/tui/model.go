// Package tui runs a Bubble Tea conversation in the same process as the agent.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/lakkiy/oi/internal/agent"
	"github.com/lakkiy/oi/internal/provider"
)

type Config struct {
	Workspace, Model, SessionID, Hint string
	History                           []provider.Message
	Usage                             provider.Usage
	Send                              func(context.Context, string, func(agent.Event)) error
}

func Run(ctx context.Context, cfg Config) error {
	ctx, cancel := context.WithCancel(ctx)
	m := newModel(ctx, cfg)
	_, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	// The caller may close the session store as soon as Run returns.
	cancel()
	m.workers.Wait()
	return err
}

type model struct {
	cfg           Config
	ctx           context.Context
	workers       sync.WaitGroup
	cancel        context.CancelFunc
	width, height int
	input         textarea.Model
	log           viewport.Model
	entries       []string
	reply         strings.Builder
}

func newModel(ctx context.Context, cfg Config) *model {
	m := &model{ctx: ctx, cfg: cfg, input: textarea.New(), log: viewport.New()}
	m.input.ShowLineNumbers = false
	m.input.CharLimit = 0
	m.input.MaxWidth, m.input.MaxHeight = 0, 0
	m.input.Prompt = "› "
	m.input.Placeholder = "Ask anything, or type /help"
	styles := m.input.Styles()
	styles.Focused.Prompt = accent
	styles.Focused.CursorLine = styles.Focused.Base
	styles.Focused.Placeholder = muted
	m.input.SetStyles(styles)
	m.log.SoftWrap = true
	m.restore(cfg.History)
	m.cfg.History = nil
	if cfg.Hint != "" {
		m.note("Setup", cfg.Hint)
	}
	m.resize(80, 24)
	return m
}

func (m *model) Init() tea.Cmd { return m.input.Focus() }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case batch:
		for _, ev := range msg.events {
			switch ev.Kind {
			case "session":
				m.cfg.SessionID = ev.Text
			case "delta":
				m.reply.WriteString(ev.Text)
			case "warning":
				m.finishReply()
				m.note("Warning", ev.Text)
			case "tool":
				m.finishReply()
				m.command(ev.Text)
			case "result":
				m.result(ev.Text)
			case "usage":
				m.cfg.Usage.Input += ev.Usage.Input
				m.cfg.Usage.Cached += ev.Usage.Cached
				m.cfg.Usage.Output += ev.Usage.Output
			}
		}
		if msg.next == nil {
			m.finishReply()
			m.cancel()
			m.cancel = nil
			if errors.Is(msg.err, context.Canceled) {
				m.note("Stopped", "Request cancelled.")
			} else if msg.err != nil {
				m.note("Error", msg.err.Error())
			}
		}
		m.refresh(m.log.AtBottom())
		if msg.next != nil {
			return m, readBatch(msg.next)
		}
		return m, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "ctrl+d":
			if m.cancel != nil {
				m.cancel()
				return m, nil
			}
			return m, tea.Quit
		case "pgup":
			m.log.PageUp()
			return m, nil
		case "pgdown":
			m.log.PageDown()
			return m, nil
		case "ctrl+end":
			m.log.GotoBottom()
			return m, nil
		case "ctrl+j", "shift+enter", "alt+enter":
			m.input.InsertRune('\n')
			return m, nil
		case "enter", "ctrl+m":
			return m, m.submit()
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *model) submit() tea.Cmd {
	text := strings.TrimSpace(m.input.Value())
	if text == "" || m.cancel != nil {
		return nil
	}
	m.input.Reset()
	defer m.refresh(true)
	switch text {
	case "/quit", "/exit":
		return tea.Quit
	case "/help":
		m.note("Help", "Enter to send · Ctrl+J for a new line · PgUp/PgDn to scroll\n"+
			"Ctrl+C to stop or quit · /usage for session totals · /quit to leave")
	case "/usage":
		m.note("Session "+m.cfg.SessionID, m.totals())
	default:
		if m.cfg.Hint != "" || m.cfg.Send == nil {
			m.note("Setup", m.cfg.Hint)
			m.input.SetValue(text)
			return nil
		}
		m.note("You", text)
		return m.start(text)
	}
	return nil
}

func (m *model) totals() string {
	u := m.cfg.Usage
	return fmt.Sprintf("%d in · %d cached · %d out", u.Input, u.Cached, u.Output)
}

// Send runs off the UI thread. A bounded queue gives fast streams backpressure
// and keeps tool events, usage and final errors ordered with the text.
type update struct {
	event agent.Event
	err   error
}

type batch struct {
	events []agent.Event
	next   <-chan update
	err    error
}

func (m *model) start(text string) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	send, done := m.cfg.Send, m.ctx.Done()
	q := make(chan update, 64)
	m.workers.Go(func() {
		defer close(q)
		err := send(ctx, text, func(e agent.Event) {
			select {
			case q <- update{event: e}:
			case <-ctx.Done():
			}
		})
		if err != nil {
			select {
			case q <- update{err: err}:
			case <-done:
			}
		}
	})
	return readBatch(q)
}

func readBatch(q <-chan update) tea.Cmd {
	return func() tea.Msg {
		var b batch
		first, ok := <-q
		if !ok || first.err != nil {
			return batch{err: first.err}
		}
		b.events = append(b.events, first.event)
		// Paint at most once per frame rather than repainting every token.
		tick := time.NewTimer(time.Second / 30)
		defer tick.Stop()
		for len(b.events) < 128 {
			select {
			case u, ok := <-q:
				if !ok || u.err != nil {
					b.err = u.err
					return b
				}
				b.events = append(b.events, u.event)
			case <-tick.C:
				b.next = q
				return b
			}
		}
		b.next = q
		return b
	}
}
