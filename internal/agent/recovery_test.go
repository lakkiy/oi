package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRetryAfterTool(t *testing.T) {
	t.Setenv("BASH_ENV", "")
	if err := exec.CommandContext(t.Context(), "bash", "-c", "true").Run(); err != nil {
		t.Skip("bash unavailable")
	}

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire struct {
			Input []struct {
				Role, Content, Type, Output string
				ID                          string `json:"call_id"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
			return
		}
		n := calls.Add(1)
		if len(wire.Input) == 0 || wire.Input[0].Content != "do this once" {
			t.Error("missing original request")
			return
		}
		if n < 3 {
			if len(wire.Input) != 1 {
				t.Error("retried an uncommitted message twice")
			}
			if n == 1 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			args, _ := json.Marshal(map[string]string{"command": "printf x >> count; printf ready"})
			fmt.Fprintf(w, `{"status":"completed","output":[{"type":"function_call","name":"bash","arguments":%q,"call_id":"one"}],"usage":{"input_tokens":9,"output_tokens":3}}`, args)
			return
		}
		if len(wire.Input) != 3 || wire.Input[1].Type != "function_call" || wire.Input[1].ID != "one" ||
			wire.Input[2].Type != "function_call_output" || wire.Input[2].ID != "one" || !strings.Contains(wire.Input[2].Output, "ready") {
			t.Error("resume did not use exactly the original question, call and result")
		}
		switch n {
		case 3, 4, 5:
			w.WriteHeader(http.StatusBadGateway)
		case 6:
			// Another failed continuation must preserve the same checkpoint.
			io.WriteString(w, `data: {"type":"response.failed"}`)
		case 7:
			io.WriteString(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"done"}]}],"usage":{"input_tokens":12,"output_tokens":1}}`)
		default:
			t.Error("unexpected request after resolution")
		}
	}))
	defer srv.Close()
	a := exampleAgent(t, srv.URL)
	var checkpoints []int
	var retries, tools int
	emit := func(e Event) {
		switch e.Kind {
		case "interrupted":
			checkpoints = append(checkpoints, e.Checkpoint)
		case "retry":
			retries++
		case "tool":
			tools++
		}
	}
	if _, err := a.Run(t.Context(), "do this once", emit); err == nil || !slices.Equal(checkpoints, []int{-1}) {
		t.Fatal("expected failure before the first tool", err, checkpoints)
	}
	if n, err := a.Store.Count(a.ID); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := a.Run(t.Context(), "do this once", emit); err == nil || !slices.Equal(checkpoints, []int{-1, 3}) || retries != 2 {
		t.Fatal("expected failure after tool", err, checkpoints, retries)
	}
	if _, err := a.ContinueAfterTools(t.Context(), 2, emit); err == nil || calls.Load() != 5 {
		t.Fatal("stale checkpoint should fail locally")
	}
	if _, err := a.ContinueAfterTools(t.Context(), 3, emit); err == nil || !slices.Equal(checkpoints, []int{-1, 3, 3}) {
		t.Fatal("lost checkpoint", err, checkpoints)
	}
	got, err := a.ContinueAfterTools(t.Context(), 3, emit)
	if err != nil || got != "done" {
		t.Fatal(got, err)
	}
	if _, err := a.ContinueAfterTools(t.Context(), 4, emit); err == nil || calls.Load() != 7 {
		t.Fatal("must end at a saved tool result")
	}
	history, err := a.Store.History(a.ID)
	if err != nil || len(history) != 4 || history[0].Role != "user" || history[2].Role != "tool" || history[3].Content != "done" {
		t.Fatal("incorrect durable history", err)
	}
	s, err := a.Store.Get(a.Workspace, a.ID)
	if err != nil || s.Input != 21 || s.Output != 4 {
		t.Fatal("usage counted twice", err)
	}
	count, err := os.ReadFile(filepath.Join(a.Dir, "count"))
	if err != nil || string(count) != "x" || tools != 1 {
		t.Fatal("side effect ran more than once", err, tools)
	}
}

func TestInteractiveSummary(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		name, model string
		interactive bool
		override    *bool
		want        bool
	}{
		{"automatic", "test/local:high", true, nil, true},
		{"implicit high", "test/local", true, nil, true},
		{"provider default", "test/local:default", true, nil, false},
		{"none", "test/local:none", true, nil, false},
		{"opt in", "test/local:default", true, &on, true},
		{"opt out", "test/local:high", true, &off, false},
		{"print", "test/local:high", false, &on, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Reasoning struct{ Summary string } }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || (body.Reasoning.Summary == "auto") != tc.want {
					t.Error("wrong summary setting", err)
				}
				io.WriteString(w, `data: {"type":"response.reasoning_summary_text.delta","delta":"Checking"}

data: {"type":"response.output_text.delta","delta":"Done"}

data: {"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":17,"output_tokens":4}}}

`)
			}))
			defer srv.Close()
			a := exampleAgent(t, srv.URL)
			a.Model = tc.model
			a.Interactive = tc.interactive
			cfg := a.Config.Providers["test"]
			cfg.ReasoningSummary = tc.override
			a.Config.Providers["test"] = cfg
			var events []string
			out, err := a.Run(t.Context(), "hello", func(e Event) {
				events = append(events, e.Kind)
				if e.Kind == "summary" && e.Text != "Checking" {
					t.Error("missing summary")
				}
			})
			want := []string{"thinking", "delta", "usage"}
			if tc.want {
				want = []string{"thinking", "summary", "delta", "usage"}
			}
			if err != nil || out != "Done" || !slices.Equal(events, want) {
				t.Fatal(events, out, err)
			}
			rows, err := a.Store.History(a.ID)
			if err != nil || len(rows) != 2 || rows[1].Content != "Done" {
				t.Fatal("summary should not be persisted in the answer", err)
			}
		})
	}
}
