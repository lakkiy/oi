package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/lakkiy/oi/internal/channel"
	"github.com/lakkiy/oi/internal/config"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
)

func testRouter(t *testing.T) *router {
	t.Helper()
	db, err := session.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	dir := t.TempDir()
	cfg := config.Config{
		Home: t.TempDir(), Model: "test/model", MaxSteps: 3,
		Providers: map[string]config.Connection{"test": {Type: "openai-responses", BaseURL: "https://model.invalid"}},
	}
	return &router{store: db, cfg: cfg, dir: dir, workspace: dir, log: log.New(io.Discard, "", 0),
		active: make(map[string]context.CancelFunc)}
}

func TestTelegramSessionCommands(t *testing.T) {
	r := testRouter(t)
	existing, err := r.store.Create(r.workspace, r.cfg.Model, "from terminal")
	if err != nil {
		t.Fatal(err)
	}
	if err = r.store.Append(existing.ID, r.cfg.Model, nil, provider.Usage{Input: 9, Cached: 4, Output: 3}); err != nil {
		t.Fatal(err)
	}
	id := existing.ID[:12]
	send := func(update int64, text string) string {
		var got string
		r.handle(t.Context(), channel.Incoming{Source: "tg", Chat: "42", ID: update, Text: text},
			func(ctx context.Context, s string) error { got = s; return nil })
		return got
	}
	if got := send(1, "/sessions"); !strings.Contains(got, id+"  from terminal") {
		t.Fatal(got)
	}
	if got := send(2, "/resume "+id); got != "Selected "+id {
		t.Fatal(got)
	}
	status := send(3, "/status")
	if !strings.Contains(status, "Idle · "+id) || !strings.Contains(status, "9 in · 4 cached · 3 out") {
		t.Fatal(status)
	}
	selected := send(4, "/new")
	if !strings.HasPrefix(selected, "Selected ") || selected == "Selected "+id {
		t.Fatal(selected)
	}
	if got := send(4, "/new"); got != "" {
		t.Fatal("duplicate update was processed", got)
	}
	if got := send(5, "/resume missing"); got != "Cannot select session." {
		t.Fatal(got)
	}
	if s, err := r.store.Bound(r.workspace, "tg:42"); err != nil || selected != "Selected "+s.ID[:12] {
		t.Fatal(s, err)
	}
	if all, err := r.store.List(r.workspace, 10); err != nil || len(all) != 2 {
		t.Fatal(all, err)
	}
}

type offlineAPI func(*http.Request) (*http.Response, error)

func (api offlineAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	return api(req)
}

func fakeAPI(t *testing.T, api offlineAPI) {
	t.Helper()
	// Telegram's SDK chooses the service URL. Intercept all transports before
	// starting it so no packet can leave this test.
	old := http.DefaultTransport
	http.DefaultTransport = api
	t.Cleanup(func() { http.DefaultTransport = old })
}

func jsonReply(body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestTelegramStop(t *testing.T) {
	r := testRouter(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	fakeAPI(t, func(req *http.Request) (*http.Response, error) {
		close(started)
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	send := func(update int64, text string) string {
		var got string
		r.handle(ctx, channel.Incoming{Source: "tg", Chat: "7", ID: update, Text: text},
			func(ctx context.Context, s string) error { got = s; return nil })
		return got
	}
	send(1, "hello")
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("worker did not start")
	}
	if got := send(2, "/status"); !strings.HasPrefix(got, "Running") {
		t.Error(got)
	}
	if got := send(3, "/new"); !strings.Contains(got, "Already running") {
		t.Error(got)
	}
	if got := send(4, "/stop"); got != "Stopping." {
		t.Error(got)
	}
	r.workers.Wait()
	if ctx.Err() != nil {
		t.Fatal("run did not stop before deadline")
	}
	if got := send(5, "/stop"); got != "Idle." {
		t.Fatal(got)
	}
}

func TestTelegramBashOptIn(t *testing.T) {
	r := testRouter(t)
	r.cfg.Bash = true
	r.cfg.Telegram = config.Telegram{Allowed: []int64{42}, TokenEnv: "OI_TEST_TELEGRAM"}
	t.Setenv(r.cfg.Telegram.TokenEnv, "offline")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	polled := false
	fakeAPI(t, func(req *http.Request) (*http.Response, error) {
		switch path.Base(req.URL.Path) {
		case "getMe":
			return jsonReply(`{"ok":true,"result":{"id":1,"is_bot":true,"username":"offline"}}`)
		case "getUpdates":
			if polled {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			polled = true
			return jsonReply(`{"ok":true,"result":[{"update_id":7,"message":{"from":{"id":42},
				"chat":{"id":42,"type":"private"},"text":"hello"}}]}`)
		case "responses":
			var payload struct{ Tools []json.RawMessage }
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || len(payload.Tools) != 0 {
				t.Error("Telegram exposed local tools", err)
			}
			return jsonReply(`{"status":"completed","output":[{"type":"message",
				"content":[{"type":"output_text","text":"hello back"}]}]}`)
		case "sendMessage":
			if req.FormValue("text") != "hello back" || req.FormValue("chat_id") != "42" {
				t.Error("unexpected Telegram reply")
			}
			cancel()
			return jsonReply(`{"ok":true,"result":{"message_id":9}}`)
		default:
			t.Error("unexpected request")
			cancel()
			return nil, context.Canceled
		}
	})
	err := Telegram(ctx, r.store, r.cfg, r.dir, r.workspace, io.Discard)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	all, err := r.store.List(r.workspace, 10)
	if err != nil || len(all) != 1 || all[0].Title != "hello" {
		t.Fatal(all, err)
	}
}
