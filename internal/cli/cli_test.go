package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type request struct {
	ID        string `json:"prompt_cache_key"`
	Input     []struct{ Role, Content string }
	Tools     []struct{ Name string }
	Model     string
	Reasoning struct{ Effort string }
}

// Inspect the full request across independent CLI invocations, including
// binding changes. No CLI or agent state is reused between calls.
func setup(t *testing.T) func(*os.File, ...string) request {
	t.Helper()
	home, work := t.TempDir(), t.TempDir()
	t.Setenv("OI_HOME", home)
	t.Setenv("OI_SHELL_ID", "tab-A")
	t.Setenv("OI_MODEL", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Chdir(work)
	if err := os.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}

	calls := make(chan request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "malformed request", http.StatusBadRequest)
			return
		}
		select {
		case calls <- req:
		default:
			http.Error(w, "unexpected extra model call", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],
          "usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":40},"output_tokens":10}}`)
	}))
	t.Cleanup(server.Close)
	cfg := fmt.Sprintf(`{"model":"fake/default","providers":{"fake":{"type":"openai-responses","base_url":"%s/v1"}},
        "prices":{"fake/team/model":{"input":2,"cached":0.5,"output":4}}}`, server.URL)
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}

	return func(in *os.File, args ...string) request {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := Run(t.Context(), args, in, &out, &stderr); code != 0 || out.String() != "ok\n" {
			t.Fatalf("oi %q: exit %d, stdout %q, stderr %q", args, code, out.String(), stderr.String())
		}
		if slices.Contains(args, "--usage") {
			if !strings.Contains(stderr.String(), "in 100 · cached 40 · out 10 · $0.000180") {
				t.Errorf("unexpected usage %q", stderr.String())
			}
		} else if stderr.Len() != 0 {
			t.Errorf("unexpected stderr %q", stderr.String())
		}
		select {
		case req := <-calls:
			if req.ID == "" || len(req.Input) == 0 {
				t.Fatal("missing session ID or prompt")
			}
			return req
		default:
			t.Fatal("model was not called")
			return request{}
		}
	}
}

func TestTabAndWorkspaceMemory(t *testing.T) {
	run := setup(t)
	a := run(nil, "帮我看看", "这个项目")
	if a.Input[0].Content != "帮我看看 这个项目" || a.Input[0].Role != "user" {
		t.Fatal(a)
	}
	if err := os.Mkdir("src", 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir("src")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := io.WriteString(w, "diff --git a/file\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	next := run(r, "-p", "review")
	if next.ID != a.ID || len(next.Input) != 3 || next.Input[0] != a.Input[0] || next.Input[1].Role != "assistant" ||
		next.Input[1].Content != "ok" || next.Input[2].Content != "review\n\ndiff --git a/file\n" {
		t.Fatalf("lost history or pipe content: %+v", next)
	}

	t.Setenv("OI_SHELL_ID", "tab-B")
	b := run(nil, "other")
	if b.ID == a.ID || len(b.Input) != 1 {
		t.Fatal("second tab shared history")
	}
	t.Setenv("OI_SHELL_ID", "tab-A")
	if req := run(nil, "--here", "continue"); req.ID != a.ID || len(req.Input) != 5 {
		t.Fatal(req)
	}
	t.Chdir(t.TempDir())
	if req := run(nil, "separate"); req.ID == a.ID || len(req.Input) != 1 {
		t.Fatal("different workspace shared history")
	}
}

func TestExplicitBindingAndOnce(t *testing.T) {
	run := setup(t)
	a := run(nil, "a")
	b := run(nil, "-n", "-p", "b")
	if a.ID == b.ID || len(b.Input) != 1 {
		t.Fatal("new did not create a fresh session")
	}
	once := run(nil, "--once", "temp")
	if once.ID == b.ID || len(once.Input) != 1 {
		t.Fatal("temporary turn reused a session")
	}
	var out bytes.Buffer
	if code := Run(t.Context(), []string{"sessions"}, nil, &out, io.Discard); code != 0 ||
		!strings.Contains(out.String(), a.ID) || !strings.Contains(out.String(), b.ID) || strings.Contains(out.String(), once.ID) {
		t.Fatalf("unexpected conversation list %q", out.String())
	}
	if got := run(nil, "next"); got.ID != b.ID || len(got.Input) != 3 {
		t.Fatal("once changed the binding")
	}
	if got := run(nil, "-r", a.ID, "-p", "resume"); got.ID != a.ID || len(got.Input) != 3 {
		t.Fatal(got)
	}
	if got := run(nil, "next"); got.ID != a.ID {
		t.Fatal("resume did not rebind")
	}
	t.Setenv("OI_SHELL_ID", "tab-B")
	if got := run(nil, "-c", "continue"); got.ID != a.ID {
		t.Fatal("continue did not use latest session")
	}
	if got := run(nil, "--here", "next"); got.ID != a.ID {
		t.Fatal("continue did not rebind")
	}
}

func TestDefaultEffort(t *testing.T) {
	run := setup(t)
	if req := run(nil, "configured"); req.Reasoning.Effort != "high" {
		t.Fatal(req)
	}
	if req := run(nil, "-m", "fake/a:low", "override"); req.Reasoning.Effort != "low" {
		t.Fatal(req)
	}
	if req := run(nil, "-m", "fake/b:free", "switch"); req.Model != "b:free" || req.Reasoning.Effort != "high" {
		t.Fatal(req)
	}
	if req := run(nil, "-m", "fake/b:default", "defer"); req.Model != "b" || req.Reasoning.Effort != "" {
		t.Fatal(req)
	}
	if req := run(nil, "resume"); req.Model != "b" || req.Reasoning.Effort != "" {
		t.Fatal(req)
	}
}

func TestModelEffortAndUsage(t *testing.T) {
	run := setup(t)
	a := run(nil, "-m", "fake/team/model:high", "--usage", "--no-bash", "question")
	if a.Model != "team/model" || a.Reasoning.Effort != "high" || len(a.Tools) != 0 {
		t.Fatal(a)
	}
	b := run(nil, "follow-up")
	if b.Model != a.Model || b.Reasoning != a.Reasoning || len(b.Tools) != 1 || b.Tools[0].Name != "bash" {
		t.Fatal(b)
	}
}

func TestLargeInputRejected(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "input")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate((4 << 20) + 1); err != nil {
		t.Fatal(err)
	}
	if _, err := prompt(options{prompt: "test"}, f); err == nil {
		t.Fatal("accepted oversized input")
	}
}

func TestNoninteractiveCallsNeedExplicitBinding(t *testing.T) {
	run := setup(t)
	t.Setenv("OI_SHELL_ID", "")
	t.Setenv("CI", "true")
	first := run(nil, "a")
	second := run(nil, "-p", "b")
	if first.ID == second.ID || len(second.Input) != 1 {
		t.Fatal("CI calls reused history")
	}
	var stderr bytes.Buffer
	if code := Run(t.Context(), []string{"--here", "c"}, nil, io.Discard, &stderr); code != 1 || !strings.Contains(stderr.String(), "no terminal identity") {
		t.Fatalf("missing binding should be explicit, got %d %q", code, stderr.String())
	}
}

func TestTerminalText(t *testing.T) {
	if s := terminalText("界\x1b]52;c;data\a\n\tok"); s != "界\n\tok" {
		t.Fatalf("got %q", s)
	}
}
