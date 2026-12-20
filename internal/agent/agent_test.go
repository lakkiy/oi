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
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lakkiy/oi/internal/config"
	"github.com/lakkiy/oi/internal/provider"
	"github.com/lakkiy/oi/internal/session"
)

func exampleAgent(t *testing.T, server string) *Agent {
	t.Helper()
	dir := t.TempDir()
	st, err := session.Open(filepath.Join(dir, "oi.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s, err := st.Create(dir, "test/local", "")
	if err != nil {
		t.Fatal(err)
	}
	return &Agent{Config: config.Config{Home: dir, MaxSteps: 3, Bash: true, Providers: map[string]config.Connection{
		"test": {Type: "openai-responses", BaseURL: server},
	}}, Workspace: dir, Dir: dir, ID: s.ID, Store: st, Model: s.Model}
}

func TestToolLoopAndContext(t *testing.T) {
	t.Setenv("BASH_ENV", "")
	if err := exec.Command("bash", "-c", "true").Run(); err != nil {
		t.Skip("bash unavailable")
	}
	var steps atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body := string(data)
		if !strings.Contains(body, "use project A") || strings.Contains(body, "project B") {
			t.Error("instruction precedence")
		}
		switch steps.Add(1) {
		case 1:
			args, _ := json.Marshal(map[string]string{"command": `printf 'shell response'; printf '%s' '{"history_count":0,"messages":[{"role":"user","content":"shortened"}]}' > "$OI_TRANSCRIPT"`})
			fmt.Fprintf(w, `{"status":"completed","output":[{"type":"function_call","name":"bash","arguments":%q,"call_id":"one"}]}`, args)
			return
		case 2:
			for _, v := range []string{"shell response", "function_call_output", "[exit 0]", "shortened"} {
				if !strings.Contains(body, v) {
					t.Errorf("missing %q", v)
				}
			}
			if strings.Contains(body, "tool_duration_ns") {
				t.Error("sent local timing metadata to provider")
			}
			if strings.Contains(body, "original task") {
				t.Error("did not apply transcript edit")
			}
		case 3:
			if !strings.Contains(body, "original task") {
				t.Error("could not recover history")
			}
		}
		io.WriteString(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"done"}]}]}`)
	}))
	defer server.Close()
	a := exampleAgent(t, server.URL)
	for name, content := range map[string]string{"oi.md": "use project A", "AGENTS.md": "use project B"} {
		if err := os.WriteFile(filepath.Join(a.Dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var result Event
	out, err := a.Run(t.Context(), "original task", func(e Event) {
		if e.Kind == "result" {
			result = e
		}
	})
	if err != nil || out != "done" {
		t.Fatal(out, err)
	}
	msgs, err := a.Store.History(a.ID)
	if err != nil || len(msgs) != 4 || msgs[0].Content != "original task" || msgs[2].CallID != "one" {
		t.Fatal(msgs, err)
	}
	if result.ToolDuration <= 0 || result.ToolDuration != msgs[2].ToolDuration || result.Text != msgs[2].Content {
		t.Fatal("missing or inconsistent tool result timing")
	}
	path := filepath.Join(a.Dir, "sessions", a.ID, "transcript.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	var warned bool
	_, err = a.Run(t.Context(), "more", func(e Event) {
		if e.Kind == "warning" {
			warned = true
		}
	})
	if err != nil || !warned || steps.Load() != 3 {
		t.Fatal(err, warned, steps.Load())
	}
}

func TestInvalidEdits(t *testing.T) {
	call := provider.Call{ID: "one", Name: "bash"}
	for _, msgs := range [][]provider.Message{
		{{Role: "assistant", Calls: []provider.Call{call}}},
		{{Role: "tool", CallID: "one"}},
		{{Role: "system", Content: "change project settings"}},
	} {
		if valid(msgs) {
			t.Fatalf("accepted invalid edit %v", msgs)
		}
	}
}

func TestDisabledToolAndLimit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"status":"completed","output":[{"type":"function_call","name":"bash","arguments":"{\"command\":\"echo 1\"}","call_id":"one"}]}`)
	}))
	defer srv.Close()
	a := exampleAgent(t, srv.URL)
	a.Config.Bash = false
	a.Config.MaxSteps = 1
	_, err := a.Run(t.Context(), "hello", func(e Event) {
		if e.Kind == "tool" {
			t.Error("ran tool")
		}
	})
	if err == nil || !strings.Contains(err.Error(), "max_steps") || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
}

func BenchmarkTranscript(b *testing.B) {
	msgs := make([]provider.Message, 1000)
	for i := range msgs {
		msgs[i] = provider.Message{Role: "user", Content: "example message"}
	}
	for b.Loop() {
		if !valid(msgs) {
			b.Fatal("invalid")
		}
	}
}

func TestNavigationReplacesWorkingContext(t *testing.T) {
	var turns atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Input []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var input []string
		for _, msg := range req.Input {
			input = append(input, msg.Content)
		}
		n := turns.Add(1)
		want := []string{"original", "revised", "original|answer1|continue", "revised|answer2|again"}[n-1]
		if strings.Join(input, "|") != want {
			t.Errorf("turn %d: %q want %q", n, input, want)
		}
		fmt.Fprintf(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"answer%d"}]}]}`, n)
	}))
	defer server.Close()
	a := exampleAgent(t, server.URL)
	run := func(text string) {
		t.Helper()
		if _, err := a.Run(t.Context(), text, nil); err != nil {
			t.Fatal(err)
		}
	}
	move := func(i int) {
		t.Helper()
		nodes, err := a.Store.Tree(a.Workspace, a.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = a.Store.Navigate(a.Workspace, "", a.Model, nodes[i], false); err != nil {
			t.Fatal(err)
		}
	}
	run("original")
	move(0)
	run("revised")
	move(1)
	run("continue")
	move(3)
	run("again")
}
