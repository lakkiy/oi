package tool

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func testShell(t *testing.T) Bash {
	t.Helper()
	t.Setenv("BASH_ENV", "")
	t.Setenv("HOME", t.TempDir())
	if err := exec.CommandContext(t.Context(), "bash", "-c", "true").Run(); err != nil {
		t.Skip("requires a working bash")
	}
	return Bash{Dir: t.TempDir(), SessionDir: t.TempDir()}
}

func TestBashRun(t *testing.T) {
	b := testShell(t)
	t.Setenv("OI_TRANSCRIPT", "stale")
	cmd := `printf stdout; printf stderr >&2; printf '%s' "$OI_TRANSCRIPT" > marker; exit 7`
	out, err := b.Run(t.Context(), cmd, 10)
	if err != nil || out != "stdoutstderr\n[exit 7]" {
		t.Fatalf("unexpected result %q, %v", out, err)
	}
	data, err := os.ReadFile(filepath.Join(b.Dir, "marker"))
	if err != nil || string(data) != filepath.Join(b.SessionDir, "transcript.json") {
		t.Fatalf("wrong transcript path %q, %v", data, err)
	}
}

func TestBashEnvironment(t *testing.T) {
	b := Bash{SessionDir: t.TempDir(), Secrets: []string{"provider_variable"}}
	got := b.env([]string{
		"BASH_ENV=", "OI_TRANSCRIPT=stale", "PROVIDER_VARIABLE=", "TestToken=",
		"User_Secret=", "CUSTOM_API_KEY=", "LANG=C", "PATH=/bin",
	})
	want := []string{"LANG=C", "PATH=/bin", "OI_TRANSCRIPT=" + filepath.Join(b.SessionDir, "transcript.json")}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("unexpected child environment")
	}
}

func TestBashRejectsInvalidCommands(t *testing.T) {
	b := Bash{Dir: t.TempDir(), SessionDir: t.TempDir()}
	for _, tc := range []struct {
		command string
		seconds int
	}{{"  ", 10}, {"true", 0}, {"true", 86401}} {
		if _, err := b.Run(t.Context(), tc.command, tc.seconds); err == nil {
			t.Fatal("accepted invalid command")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.Run(ctx, "true", 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled run returned %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.SessionDir, "outputs")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("no command should have started")
	}
}

func TestBashLargeOutput(t *testing.T) {
	b := testShell(t)
	out, err := b.Run(t.Context(), `printf 'first\377%50000sfinal' ''`, 10)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := os.ReadDir(filepath.Join(b.SessionDir, "outputs"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected one output file, got %v, %v", logs, err)
	}
	path := filepath.Join(b.SessionDir, "outputs", logs[0].Name())
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) != 50011 || raw[5] != 255 {
		t.Fatalf("raw log size %d, %v", len(raw), err)
	}
	if !utf8.ValidString(out) || len(out) > 40064+len(path) || !strings.Contains(out, path) ||
		!strings.HasPrefix(out, "first�") || !strings.HasSuffix(out, "final\n[exit 0]") {
		t.Errorf("unexpected preview, length %d", len(out))
	}
}

func TestBashTimeout(t *testing.T) {
	b := testShell(t)
	// A builtin loop would spin a full CPU, and a child would require Unix groups.
	out, err := b.Run(t.Context(), "printf start; exec sleep 5", 1)
	if err != nil || out != "start\n[timeout after 1s]" {
		t.Fatalf("timeout returned %q, %v", out, err)
	}
}

func TestDrainAfterLogLimit(t *testing.T) {
	var buf bytes.Buffer
	w := limitedWriter{f: &buf, left: 5}
	for _, s := range []string{"abc", "def", "ghi"} {
		if n, err := io.WriteString(&w, s); err != nil || n != len(s) {
			t.Fatalf("short drain %d, %v", n, err)
		}
	}
	if !w.truncated || buf.String() != "abcde" {
		t.Fatalf("log=%q, truncated=%v", buf.String(), w.truncated)
	}
}
