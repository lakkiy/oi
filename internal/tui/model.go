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
	"github.com/lakkiy/oi/internal/config"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
	"github.com/lakkiy/oi/internal/skill"
	"github.com/lakkiy/oi/internal/worktree"
)

type Config struct {
	Title                             string
	Skills                            []skill.Skill
	Rename                            func(string) (string, error)
	Tree                              func(bool) ([]session.Point, error)
	Navigate                          func(session.Point, bool) (Destination, error)
	Settings                          *config.Config
	Initial                           string
	Models                            []string
	Goal                              session.Goal
	SaveGoal                          func(session.Goal) (string, error)
	Compact                           func(context.Context, string, func(agent.Event)) error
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
	choices             *choices
	login               *loginForm
	catalog             []string
	catalogGeneration   int
	catalogHint         string
	compacting          bool
	expandTools         bool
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
	for _, sk := range cfg.Skills {
		m.editor.extra = append(m.editor.extra, slashCommand{sk.Command(), inline(sk.Description)})
	}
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

func (m *model) Init() tea.Cmd {
	focus := m.input.Focus()
	catalog := m.refreshCatalog()
	var initial tea.Cmd
	if m.cfg.Initial != "" {
		m.input.SetValue(m.cfg.Initial)
		initial = m.submit()
	}
	return tea.Batch(focus, m.loadBranch(), catalog, initial)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case catalogMsg:
		if msg.generation != m.catalogGeneration {
			return m, nil
		}
		m.catalog = msg.items
		m.catalogHint = ""
		if msg.err != nil {
			m.catalogHint = "Some catalogs unavailable · type provider/model to select manually"
		}
		if m.choices != nil && m.choices.command == "/model" {
			m.choices.add(msg.items)
			m.choices.hint = m.catalogHint
		}
	case tea.MouseWheelMsg:
		if m.choices != nil && m.choices.tree != nil {
			switch msg.Button {
			case tea.MouseWheelUp:
				m.choosePoint("ctrl+p")
			case tea.MouseWheelDown:
				m.choosePoint("ctrl+n")
			}
			return m, nil
		}
		switch msg.Button {
		case tea.MouseWheelUp:
			m.log.ScrollUp(3)
		case tea.MouseWheelDown:
			m.log.ScrollDown(3)
		}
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
		if m.login != nil {
			cmd = m.loginUpdate(msg)
		} else {
			cmd = m.edit(msg)
		}
	case tea.PasteMsg:
		if m.login != nil {
			return m, m.loginUpdate(msg)
		}
		m.editor = editor{killed: m.editor.killed, extra: m.editor.extra}
		if m.choices != nil {
			m.choices.index = 0
		}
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
			m.result(ev.Text, ev.ToolDuration)
			m.activity = "Thinking"
		case "usage":
			m.cfg.Usage.Input += ev.Usage.Input
			m.cfg.Usage.Cached += ev.Usage.Cached
			m.cfg.Usage.Output += ev.Usage.Output
			if !m.compacting {
				m.cfg.Usage.OutputRate = ev.Usage.OutputRate
			}
			m.cfg.ContextInput = ev.Usage.Input
		case "compacted":
			m.note("Compact", ev.Text)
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
	if m.compacting {
		m.compacting = false
		if errors.Is(msg.err, context.Canceled) {
			m.note("Stopped", "Compaction cancelled.")
		} else if msg.err != nil {
			m.note("Error", msg.err.Error())
		}
		m.refresh(follow)
		return nil
	}
	if errors.Is(msg.err, context.Canceled) {
		m.note("Stopped", "Request cancelled.")
		m.retryable = false
	} else if msg.err != nil {
		body := msg.err.Error()
		if errors.Is(msg.err, provider.ErrUnknownModel) {
			body += " " + m.cfg.Model
			if name := m.suggestedModel(); name != "" {
				body += "\nSuggested command: /model " + name
			} else {
				body += "\nChoose a model with /model"
			}
		}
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
			"C-k/u/w cut · C-y yank · M-v/C-v scroll · M-</> top/end · C-o toggle tool output\n"+
			"/login /model /thinking /goal /compact /tree /fork\n/name /usage /diff /retry /new /clear /quit")
	case "/usage":
		m.note("Session "+m.cfg.SessionID, m.totals()+" · "+m.contextLabel())
	case "/tree", "/fork":
		m.branchMenu(name)
	case "/name":
		if arg == "" {
			m.input.SetValue("/name " + m.cfg.Title)
			return nil
		}
		title := strings.TrimSpace(inline(arg))
		if m.cfg.Rename != nil {
			id, err := m.cfg.Rename(title)
			if err != nil {
				m.note("Error", err.Error())
				return nil
			}
			m.cfg.SessionID, m.cfg.Title = id, title
			m.note("Session", title)
		}
	case "/login":
		return m.beginLogin(arg)
	case "/model", "/thinking":
		if arg == "" {
			return m.openChoices(name)
		}
		if err := m.switchModel(name, arg); err != nil {
			m.note("Error", err.Error())
		}
	case "/goal":
		return m.goal(arg)
	case "/compact":
		if m.cfg.Compact == nil || m.cfg.SessionID == "" {
			m.note("Compact", "Nothing to compact.")
			return nil
		}
		m.compacting = true
		return m.work("Compacting", func(ctx context.Context, emit func(agent.Event)) error { return m.cfg.Compact(ctx, arg, emit) })
	case "/clear":
		m.entries = nil
		m.diffGeneration++
	case "/new":
		if m.cfg.New != nil {
			m.cfg.New()
		}
		m.entries = nil
		m.diffGeneration++
		m.cfg.Goal = session.Goal{}
		m.cfg.Title = ""
		m.cfg.Usage = provider.Usage{}
		m.cfg.SessionID, m.cfg.ContextInput = "", 0
		m.retryable, m.lastPrompt = false, ""
		m.note("New session", modelLabel(m.cfg.Model))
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
		known := false
		for _, cmd := range m.editor.extra {
			if cmd.name == name {
				known = true
				break
			}
		}
		if !known && strings.HasPrefix(name, "/") && !strings.Contains(name[1:], "/") {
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
	text := fmt.Sprintf("%d in · %d cached · %d out", u.Input, u.Cached, u.Output)
	if u.OutputRate > 0 {
		text += " · " + speedLabel(u.OutputRate)
	}
	return text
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
	m.retryable, m.lastPrompt = false, text
	send, resume := m.cfg.Send, m.cfg.Continue
	return m.work("Thinking", func(ctx context.Context, emit func(agent.Event)) error {
		if checkpoint >= 0 {
			return resume(ctx, checkpoint, emit)
		}
		return send(ctx, text, emit)
	})
}

func (m *model) work(activity string, task func(context.Context, func(agent.Event)) error) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	m.started, m.activity, m.usedTool = time.Now(), activity, false
	done := m.ctx.Done()
	q := make(chan update, 64)
	m.workers.Go(func() {
		defer close(q)
		emit := func(e agent.Event) {
			select {
			case q <- update{event: e}:
			case <-ctx.Done():
			}
		}
		err := task(ctx, emit)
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
