// Package gateway connects messaging channels to local sessions.
package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/lakkiy/oi/internal/agent"
	"github.com/lakkiy/oi/internal/channel"
	"github.com/lakkiy/oi/internal/channel/telegram"
	"github.com/lakkiy/oi/internal/config"
	"github.com/lakkiy/oi/internal/session"
)

type router struct {
	store          *session.Store
	cfg            config.Config
	dir, workspace string
	log            *log.Logger
	mu             sync.Mutex
	active         map[string]context.CancelFunc
	workers        sync.WaitGroup
}

func Telegram(ctx context.Context, store *session.Store, cfg config.Config, dir, workspace string, stderr io.Writer) error {
	cfg.Bash = cfg.Bash && cfg.Telegram.Bash
	token := os.Getenv(cfg.Telegram.TokenEnv)
	if len(cfg.Telegram.Allowed) == 0 || token == "" {
		return fmt.Errorf("configure telegram.allowed_users and set %s", cfg.Telegram.TokenEnv)
	}
	if _, _, err := cfg.Resolve(cfg.Model); err != nil {
		return err
	}
	r := &router{store: store, cfg: cfg, dir: dir, workspace: workspace, log: log.New(stderr, "oi: ", 0), active: make(map[string]context.CancelFunc)}
	ctx, cancel := context.WithCancel(ctx)
	err := telegram.Run(ctx, token, cfg.Telegram.Allowed, r.handle, func() { r.log.Print("telegram polling failed") })
	cancel()
	r.workers.Wait()
	return err
}

func (r *router) handle(ctx context.Context, m channel.Incoming, reply channel.Reply) {
	say := func(text string) {
		if err := reply(ctx, text); err != nil {
			r.log.Print("telegram delivery failed")
		}
	}
	first, err := r.store.ClaimUpdate(m.Source, m.ID)
	if err != nil {
		say("Cannot record update.")
		return
	}
	if !first {
		return
	}
	key := m.Source + ":" + m.Chat
	text := strings.TrimSpace(m.Text)
	if text == "" {
		return
	}
	r.mu.Lock()
	stop := r.active[key]
	busy := len(r.active) >= 4
	r.mu.Unlock()
	switch text {
	case "/help", "/start":
		say("Send a question or use /new, /sessions, /resume ID, /status, /usage or /stop.")
		return
	case "/stop":
		if stop == nil {
			say("Idle.")
		} else {
			stop()
			say("Stopping.")
		}
		return
	case "/sessions":
		items, err := r.store.List(r.workspace, 10)
		if err != nil {
			say("Cannot list sessions.")
			return
		}
		var lines []string
		for _, s := range items {
			lines = append(lines, s.ID[:12]+"  "+s.Title)
		}
		if len(lines) == 0 {
			say("No sessions yet.")
		} else {
			say(strings.Join(lines, "\n"))
		}
		return
	case "/status", "/usage":
		state := "Idle"
		if stop != nil {
			state = "Running"
		}
		s, err := r.store.Bound(r.workspace, key)
		if err != nil {
			say(state + ". No session yet.")
			return
		}
		say(fmt.Sprintf("%s · %s · %s\n%d in · %d cached · %d out", state, s.ID[:12], s.Model, s.Input, s.Cached, s.Output))
		return
	}
	if stop != nil {
		say("Already running. Use /stop to cancel.")
		return
	}
	if text == "/new" || strings.HasPrefix(text, "/resume ") {
		var s session.Session
		if text == "/new" {
			s, err = r.store.Create(r.workspace, r.cfg.Model, "")
		} else {
			s, err = r.store.Get(r.workspace, strings.TrimSpace(strings.TrimPrefix(text, "/resume ")))
		}
		if err != nil || r.store.Bind(r.workspace, key, s.ID) != nil {
			say("Cannot select session.")
			return
		}
		say("Selected " + s.ID[:12])
		return
	}
	if strings.HasPrefix(text, "/") {
		say("Unknown command. Try /help.")
		return
	}
	if busy {
		say("All workers are busy. Try again shortly.")
		return
	}
	s, err := r.store.GetOrCreateBound(r.workspace, key, r.cfg.Model, "")
	if err != nil {
		say("Could not load session.")
		return
	}
	// Incoming updates are dispatched serially. Only active model tasks need
	// goroutines, so /stop remains available during a request.
	run, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	r.active[key] = cancel
	r.mu.Unlock()
	r.workers.Go(func() {
		defer func() {
			cancel()
			r.mu.Lock()
			delete(r.active, key)
			r.mu.Unlock()
		}()
		a := agent.Agent{Store: r.store, Config: r.cfg, Dir: r.dir, Workspace: r.workspace, Model: s.Model, ID: s.ID}
		result, err := a.Run(run, text, nil)
		switch {
		case errors.Is(err, context.Canceled):
			return
		case errors.Is(err, session.ErrBusy):
			say("This session is busy.")
		case err != nil:
			say("Task failed. Check the local configuration or /status.")
		default:
			say(result)
		}
	})
}
