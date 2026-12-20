// Package cli selects the local entry point. No background service is needed.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"slices"

	"github.com/lakkiy/oi/internal/agent"
	"github.com/lakkiy/oi/internal/config"
	"github.com/lakkiy/oi/internal/gateway"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
	"github.com/lakkiy/oi/internal/skill"
	"github.com/lakkiy/oi/internal/terminal"
	"github.com/lakkiy/oi/internal/tui"
	"golang.org/x/term"
)

var version = "dev"

func Run(ctx context.Context, args []string, in *os.File, out, stderr io.Writer) int {
	o, err := parse(args)
	if err != nil {
		fmt.Fprintln(stderr, "oi:", err)
		return 2
	}
	switch o.action {
	case "version":
		fmt.Fprintf(out, "oi %s (%s %s/%s)\n", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return 0
	case "help":
		fmt.Fprint(out, help)
		return 0
	}
	if err := execute(ctx, o, in, out, stderr); err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return 130
		}
		fmt.Fprintln(stderr, "oi:", err)
		return 1
	}
	return 0
}

func prompt(o options, in *os.File) (string, error) {
	text := o.prompt
	if in == nil {
		return text, nil
	}
	fi, err := in.Stat()
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeCharDevice != 0 {
		return text, nil
	}
	const limit = 4 << 20
	content, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil {
		return "", err
	}
	if len(content) > limit {
		return "", errors.New("piped input exceeds 4 MiB")
	}
	if len(content) != 0 {
		text += "\n\n" + string(content)
	}
	return text, nil
}

func execute(ctx context.Context, o options, in *os.File, out, stderr io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if o.action == "models" {
		names, err := cfg.DiscoverAll(ctx)
		names = append(names, cfg.KnownModels()...)
		slices.Sort(names)
		for _, name := range slices.Compact(names) {
			fmt.Fprintln(out, name)
		}
		if err != nil {
			return errors.New("some model catalogs unavailable")
		}
		return nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	ws := terminal.Workspace(cwd)
	key := terminal.Identity()
	if o.mode == "once" {
		h, err := os.MkdirTemp("", "oi-once-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(h)
		cfg.Home = h
		key = ""
	}
	if o.noBash {
		cfg.Bash = false
		cfg.Telegram.Bash = false
	}
	if o.model != "" {
		cfg.Model = o.model
	}
	store, err := session.Open(filepath.Join(cfg.Home, "oi.db"))
	if err != nil {
		return err
	}
	defer store.Close()

	switch o.action {
	case "telegram":
		return gateway.Telegram(ctx, store, cfg, cwd, ws, stderr)
	case "sessions":
		items, err := store.List(ws, 100)
		if err != nil {
			return err
		}
		for _, s := range items {
			fmt.Fprintf(out, "%s  %s  %s  %s\n", s.ID, s.Updated.Local().Format("2006-01-02 15:04"), strings.Map(printable, s.Model), strings.Map(printable, s.Title))
		}
		return nil
	}
	interactive := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	if !interactive && (!o.print || o.mode == "resume" && o.resume == "") {
		return errors.New("an interactive terminal is required, use -p and an explicit ID with -r")
	}
	var text string
	if o.print {
		text, err = prompt(o, in)
		if err != nil {
			return err
		}
	}
	var s session.Session
	switch o.mode {
	case "continue":
		s, err = store.Latest(ws)
	case "resume":
		if o.resume == "" {
			items, e := store.List(ws, 100)
			if e != nil {
				return e
			}
			if len(items) == 0 {
				return session.ErrNotFound
			}
			o.resume, e = tui.Pick(ctx, items)
			if e != nil || o.resume == "" {
				return e
			}
		}
		s, err = store.Get(ws, o.resume)
	case "here":
		if key == "" {
			return errors.New("no terminal identity, use -r ID or set OI_SHELL_ID")
		}
		s, err = store.Bound(ws, key)
	default:
		if o.print && key != "" && o.mode == "" {
			s, err = store.Bound(ws, key)
			if errors.Is(err, session.ErrNotFound) {
				err = nil
			}
		}
	}
	if err != nil {
		return err
	}
	if o.model == "" && s.Model != "" {
		cfg.Model = s.Model
	}
	var hint string
	if _, _, e := cfg.Resolve(cfg.Model); e != nil {
		if o.print {
			return e
		}
		hint = e.Error()
	}
	if s.ID == "" && o.print {
		if key != "" && o.mode == "" {
			s, err = store.GetOrCreateBound(ws, key, cfg.Model, "")
			if o.model == "" && s.Model != "" {
				cfg.Model = s.Model
			}
		} else {
			s, err = store.Create(ws, cfg.Model, "")
		}
		if err != nil {
			return err
		}
	}
	if key != "" && s.ID != "" && !(o.print && o.mode == "") {
		if err := store.Bind(ws, key, s.ID); err != nil {
			return err
		}
	}
	a := agent.Agent{Config: cfg, Store: store, ID: s.ID, Model: cfg.Model, Dir: cwd, Workspace: ws}
	if o.print {
		var u provider.Usage
		tty, ok := out.(*os.File)
		stream := ok && term.IsTerminal(int(tty.Fd()))
		var lineOpen bool
		var writeErr error
		finishLine := func() {
			if lineOpen && writeErr == nil {
				_, writeErr = fmt.Fprintln(out)
			}
			lineOpen = false
		}
		result, err := a.Run(ctx, text, func(e agent.Event) {
			switch e.Kind {
			case "delta":
				if stream && writeErr == nil {
					part := terminalText(e.Text)
					if part != "" {
						_, writeErr = io.WriteString(out, part)
						lineOpen = !strings.HasSuffix(part, "\n")
					}
				}
			case "tool":
				finishLine()
				fmt.Fprintf(stderr, "$ %s\n", strings.Map(printable, e.Text))
			case "warning", "retry":
				finishLine()
				fmt.Fprintln(stderr, "oi:", e.Text)
			case "usage":
				u.Input += e.Usage.Input
				u.Cached += e.Usage.Cached
				u.Output += e.Usage.Output
			}
		})
		finishLine()
		if o.usage {
			fmt.Fprintf(stderr, "in %d · cached %d · out %d", u.Input, u.Cached, u.Output)
			if cost, ok := cfg.Cost(cfg.Model, u); ok {
				fmt.Fprintf(stderr, " · $%.6f", cost)
			}
			fmt.Fprintln(stderr)
		}
		if err != nil {
			return err
		}
		if stream {
			return writeErr
		}
		_, err = fmt.Fprintln(out, result)
		return err
	}
	var history []provider.Message
	if s.ID != "" {
		history, err = store.HistoryFrom(s.ID, -100)
		if err != nil {
			return err
		}
	}
	a.Interactive = true
	a.Skills = skill.Discover(cfg.Home, ws)
	ensure := func() (string, error) {
		if a.ID != "" {
			return a.ID, nil
		}
		current, err := store.Create(ws, a.Model, "")
		if err != nil {
			return "", err
		}
		if err = store.Bind(ws, key, current.ID); err != nil {
			return "", err
		}
		a.ID = current.ID
		return a.ID, nil
	}
	goal, err := store.Goal(s.ID)
	if err != nil {
		return err
	}
	initial := ""
	if o.action == "login" {
		initial = "/login " + o.prompt
	}
	return tui.Run(ctx, tui.Config{Workspace: ws, SessionID: s.ID, Title: s.Title, Model: cfg.Model, History: history, Hint: hint,
		Initial: initial, Skills: a.Skills, Settings: &a.Config, Models: cfg.KnownModels(),
		Goal: goal, Compact: a.Compact, ContextInput: s.ContextInput, Window: func(name string) int { return a.Config.Window(name) },
		Tree: func(fork bool) ([]session.Point, error) { return store.Tree(ws, a.ID, fork) },
		Navigate: func(p session.Point, fork bool) (tui.Destination, error) {
			var d tui.Destination
			ss, draft, err := store.Navigate(ws, key, a.Model, p, fork)
			if err != nil {
				return d, err
			}
			d.Session, d.Draft = ss, draft
			d.History, err = store.HistoryFrom(ss.ID, -100)
			if err != nil {
				return d, err
			}
			d.Goal, err = store.Goal(ss.ID)
			if err != nil {
				return d, err
			}
			a.ID, a.Model = ss.ID, ss.Model
			return d, nil
		},
		SaveGoal: func(g session.Goal) (string, error) {
			id, err := ensure()
			if err != nil {
				return "", err
			}
			return id, store.SetGoal(id, g)
		},
		Rename: func(title string) (string, error) {
			id, err := ensure()
			if err != nil {
				return "", err
			}
			return id, store.Rename(id, title)
		},
		ChangeModel: func(name string) error {
			if _, _, err := a.Config.Resolve(name); err != nil {
				return err
			}
			if a.ID != "" {
				if err := store.SetModel(a.ID, name); err != nil {
					return err
				}
			}
			a.Model = name
			return nil
		},
		New: func() { a.ID = "" },
		Continue: func(ctx context.Context, count int, emit func(agent.Event)) error {
			_, err := a.ContinueAfterTools(ctx, count, emit)
			return err
		},
		Usage: provider.Usage{Input: s.Input, Cached: s.Cached, Output: s.Output},
		Send: func(ctx context.Context, text string, emit func(agent.Event)) error {
			// Opening and closing the TUI without sending must leave the tab binding alone.
			if a.ID == "" {
				if _, err := ensure(); err != nil {
					return err
				}
				emit(agent.Event{Kind: "session", Text: a.ID})
			}
			_, err := a.Run(ctx, text, emit)
			return err
		}})
}

func printable(r rune) rune {
	if unicode.IsControl(r) {
		return ' '
	}
	return r
}

// Preserve raw text for pipelines while keeping terminal control sequences inert.
func terminalText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		return printable(r)
	}, ansi.Strip(s))
}
