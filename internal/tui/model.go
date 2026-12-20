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
	"github.com/lakkiy/oi/internal/worktree"
)

type Config struct {
	Workspace, Model, SessionID, Hint string
	History                           []provider.Message
	Usage                             provider.Usage
	ContextInput                      int
	Window                            func(string) int
	ChangeModel                       func(string) error
	New                               func()
	Send                              func(context.Context, string, func(agent.Event)) error
	Continue                          func(context.Context, int, func(agent.Event)) error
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
	cfg                 Config
	ctx                 context.Context
	workers             sync.WaitGroup
	cancel              context.CancelFunc
	width, height       int
	input               textarea.Model
	editor              editor
	log                 viewport.Model
	entries             []entry
	diffGeneration      int
	reply, summary      strings.Builder
	branch, activity    string
	started             time.Time
	retryable, usedTool bool
	lastPrompt          string
	checkpoint          int
}

func newModel(ctx context.Context, cfg Config) *model {
	m := &model{ctx: ctx, cfg: cfg, input: textarea.New(), log: viewport.New()}
	configureEditor(&m.input)
	m.input.ShowLineNumbers = false
	m.input.CharLimit = 0
	m.input.MaxWidth = 0
	m.input.DynamicHeight = true
	m.input.MaxContentHeight = 65536
	// IME candidate windows follow the terminal cursor, not a painted cell.
	m.input.SetVirtualCursor(false)
	m.input.SetPromptFunc(2, func(info textarea.PromptInfo) string {
		if info.LineNumber == 0 {
			return "› "
		}
		return "  "
	})
	styles := m.input.Styles()
	styles.Focused.Prompt = user.Bold(true)
	styles.Focused.CursorLine = styles.Focused.Base
	styles.Cursor.Color = nil
	m.input.SetStyles(styles)
	m.restore(cfg.History)
	m.cfg.History = nil
	if cfg.Hint != "" {
		m.note("Setup", cfg.Hint)
	}
	m.resize(80, 24)
	return m
}

type branchMsg string
type diffMsg struct {
	generation int
	patch      string
	err        error
}

func (m *model) loadBranch() tea.Cmd {
	ctx, dir := m.ctx, m.cfg.Workspace
	if dir == "" {
		return nil
	}
	return func() tea.Msg { return branchMsg(worktree.Branch(ctx, dir)) }
}

func (m *model) Init() tea.Cmd { return tea.Batch(m.input.Focus(), m.loadBranch()) }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case branchMsg:
		m.branch = inline(string(msg))
	case diffMsg:
		if msg.generation != m.diffGeneration {
			return m, nil
		}
		switch {
		case msg.err != nil:
			m.note("Error", msg.err.Error())
		case msg.patch == "":
			m.note("Diff", "No tracked changes.")
		default:
			m.note("Diff", msg.patch)
		}
		m.refresh(true)
	case batch:
		return m, m.receive(msg)
	case tea.KeyPressMsg:
		cmd = m.edit(msg)
	case tea.PasteMsg:
		m.editor = editor{killed: m.editor.killed}
		m.input, cmd = m.input.Update(tea.PasteMsg{Content: plain(msg.Content)})
	default:
		m.input, cmd = m.input.Update(msg)
	}
	m.layout(m.log.AtBottom())
	return m, cmd
}

func (m *model) receive(msg batch) tea.Cmd {
	follow := m.log.AtBottom()
	for _, ev := range msg.events {
		switch ev.Kind {
		case "session":
			m.cfg.SessionID = ev.Text
		case "thinking":
			m.activity = "Thinking"
		case "summary":
			m.summary.WriteString(ev.Text)
			m.activity = "Thinking"
		case "retry":
			m.activity = "Reconnecting"
			m.note("Retry", ev.Text)
		case "delta":
			m.finishSummary()
			m.reply.WriteString(ev.Text)
			m.activity = "Writing"
		case "warning":
			m.finishReply()
			m.note("Warning", ev.Text)
		case "tool":
			m.finishReply()
			m.command(ev.Text)
			m.activity, m.usedTool = "Running bash", true
		case "result":
			m.result(ev.Text)
			m.activity = "Thinking"
		case "usage":
			m.cfg.Usage.Input += ev.Usage.Input
			m.cfg.Usage.Cached += ev.Usage.Cached
			m.cfg.Usage.Output += ev.Usage.Output
			m.cfg.ContextInput = ev.Usage.Input
		case "interrupted":
			m.retryable, m.checkpoint = true, ev.Checkpoint
		}
	}
	if msg.next != nil {
		if len(msg.events) > 0 {
			m.refresh(follow)
		}
		return readBatch(msg.next)
	}
	m.finishReply()
	m.cancel()
	m.cancel = nil
	if errors.Is(msg.err, context.Canceled) {
		m.note("Stopped", "Request cancelled.")
		m.retryable = false
	} else if msg.err != nil {
		body := msg.err.Error()
		if m.retryable {
			body += "\n/retry to try this step again"
		}
		m.note("Error", body)
	} else {
		m.retryable = false
	}
	if !m.retryable {
		m.lastPrompt = ""
	}
	m.refresh(follow)
	if m.usedTool {
		return m.loadBranch()
	}
	return nil
}

func (m *model) submit() tea.Cmd {
	text := strings.TrimSpace(m.input.Value())
	if text == "" || m.cancel != nil {
		return nil
	}
	m.input.Reset()
	defer m.refresh(true)
	name, arg, _ := strings.Cut(text, " ")
	arg = strings.TrimSpace(arg)
	switch name {
	case "/quit", "/exit":
		return tea.Quit
	case "/help":
		m.note("Help", "Enter send · Ctrl+J newline · C-g cancel · C-c stop or quit\n"+
			"C-a/e line ends · C-b/f character · M-b/f word · C-p/n line or suggestion\n"+
			"C-k/u/w cut · C-y yank · M-v/C-v scroll · M-</> top/end\n"+
			"Type / and press Tab to complete · /usage /model /diff /retry /new /clear /quit")
	case "/usage":
		m.note("Session "+m.cfg.SessionID, m.totals()+" · "+m.contextLabel())
	case "/model":
		if arg != "" && m.cfg.ChangeModel != nil {
			if err := m.cfg.ChangeModel(arg); err != nil {
				m.note("Error", err.Error())
				return nil
			}
			m.cfg.Model, m.cfg.Hint = arg, ""
		}
		m.note("Model", m.cfg.Model+"\n/model provider/model[:effort]")
	case "/clear":
		m.entries = nil
		m.diffGeneration++
	case "/new":
		if m.cfg.New != nil {
			m.cfg.New()
		}
		m.entries = nil
		m.diffGeneration++
		m.cfg.Usage = provider.Usage{}
		m.cfg.SessionID, m.cfg.ContextInput = "", 0
		m.retryable, m.lastPrompt = false, ""
		m.note("New session", m.cfg.Model)
	case "/diff":
		m.diffGeneration++
		gen, ctx, dir := m.diffGeneration, m.ctx, m.cfg.Workspace
		return func() tea.Msg {
			patch, err := worktree.Diff(ctx, dir)
			return diffMsg{gen, patch, err}
		}
	case "/retry":
		if !m.retryable || (m.checkpoint >= 0 && m.cfg.Continue == nil) {
			m.note("Retry", "No failed model step to retry.")
			return nil
		}
		return m.start(m.lastPrompt, m.checkpoint)
	default:
		if strings.HasPrefix(name, "/") && !strings.Contains(name[1:], "/") {
			m.note("Warning", "Unknown command. Type / for a list.")
			m.input.SetValue(text)
			return nil
		}
		if m.cfg.Hint != "" || m.cfg.Send == nil {
			m.note("Setup", m.cfg.Hint)
			m.input.SetValue(text)
			return nil
		}
		m.userMessage(text)
		return m.start(text, -1)
	}
	return nil
}

func (m *model) totals() string {
	u := m.cfg.Usage
	return fmt.Sprintf("%d in · %d cached · %d out", u.Input, u.Cached, u.Output)
}

// A bounded queue keeps tool events, usage and errors ordered with the text.
type update struct {
	event agent.Event
	err   error
}

type batch struct {
	events []agent.Event
	next   <-chan update
	err    error
}

func (m *model) start(text string, checkpoint int) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	m.started, m.activity = time.Now(), "Thinking"
	m.usedTool, m.retryable, m.lastPrompt = false, false, text
	send, resume, done := m.cfg.Send, m.cfg.Continue, m.ctx.Done()
	q := make(chan update, 64)
	m.workers.Go(func() {
		defer close(q)
		emit := func(e agent.Event) {
			select {
			case q <- update{event: e}:
			case <-ctx.Done():
			}
		}
		var err error
		if checkpoint >= 0 {
			err = resume(ctx, checkpoint, emit)
		} else {
			err = send(ctx, text, emit)
		}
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
		// Animate only while working. Once data arrives, limit repaints to
		// one per frame even when a provider sends a separate event per token.
		tick := time.NewTimer(150 * time.Millisecond)
		defer tick.Stop()
		for len(b.events) < 128 {
			select {
			case u, ok := <-q:
				if !ok || u.err != nil {
					b.err = u.err
					return b
				}
				if len(b.events) == 0 {
					tick.Reset(time.Second / 30)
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
