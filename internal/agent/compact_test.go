package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
)

func TestCompactAndPinnedGoal(t *testing.T) {
	var request atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire struct {
			Instructions string
			Input        []map[string]string
			Tools        []any
		}
		if json.NewDecoder(r.Body).Decode(&wire) != nil {
			t.Error("bad request")
			return
		}
		input := fmt.Sprint(wire.Input)
		switch request.Add(1) {
		case 1:
			if len(wire.Tools) != 0 || !strings.Contains(input, "preserve tests") || strings.Contains(input, "recent") || !strings.Contains(input, "call_id:call") {
				t.Error("bad summary request")
			}
		case 2:
			if !strings.Contains(input, "pinned objective") || !strings.Contains(input, "Conversation summary") || !strings.Contains(input, "recent") || strings.Contains(input, "old log") {
				t.Error("lost compacted context or goal")
			}
		case 3:
			if strings.Contains(input, "pinned objective") {
				t.Error("paused goal injected")
			}
		default:
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"handoff"}]}],"usage":{"input_tokens":42,"output_tokens":3}}`)
	}))
	defer srv.Close()
	a := exampleAgent(t, srv.URL)
	if err := a.Store.SetGoal(a.ID, session.Goal{Text: "pinned objective", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	hist := []provider.Message{{Role: "user", Content: "old"}, {Role: "assistant", Calls: []provider.Call{{ID: "call", Name: "bash", Arguments: "{}"}}}, {Role: "tool", CallID: "call", Content: strings.Repeat("old log", 100)}, {Role: "assistant", Content: "ok"}, {Role: "user", Content: "recent"}, {Role: "assistant", Content: "answer"}}
	if err := a.Store.Append(a.ID, a.Model, hist, provider.Usage{}); err != nil {
		t.Fatal(err)
	}
	if err := a.Compact(t.Context(), "preserve tests", nil); err != nil {
		t.Fatal(err)
	}
	if n, _ := a.Store.Count(a.ID); n != 6 {
		t.Fatal(n)
	}
	saved, _ := a.Store.Get(a.Workspace, a.ID)
	if saved.Input != 42 || saved.Output != 3 {
		t.Fatal(saved)
	}
	if _, err := a.Run(t.Context(), "continue", nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.SetGoal(a.ID, session.Goal{Text: "pinned objective", Status: "paused"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(t.Context(), "next", nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.Config.Home, "sessions", a.ID, "transcript.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Compact(t.Context(), "", nil); err == nil {
		t.Fatal("accepted provider error")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err = a.Compact(ctx, "", nil); err == nil {
		t.Fatal("ignored cancellation")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("lost working context")
	}
}
