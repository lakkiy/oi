package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/provider"
)

func TestToggleToolOutput(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.input.SetValue("unsent draft")
	m.command("list")
	m.result("first\nsecond\nthird\nhidden\n隐藏\nend1\nend2\nend3\n[exit 0]", 43*time.Millisecond)
	m.refresh(true)
	collapsed := ansi.Strip(m.log.GetContent())
	for _, want := range []string{"first", "third", "… 2 more lines", "end1", "end3", "✓ [exit 0] · 43ms · C-o expand"} {
		if !strings.Contains(collapsed, want) {
			t.Fatal(collapsed)
		}
	}
	if strings.Contains(collapsed, "hidden") {
		t.Fatal(collapsed)
	}
	m.Update(ctrl('o'))
	expanded := ansi.Strip(m.log.GetContent())
	if !strings.Contains(expanded, "hidden") || !strings.Contains(expanded, "隐藏") || !strings.Contains(expanded, "C-o collapse") {
		t.Fatal(expanded)
	}
	m.Update(ctrl('o'))
	if ansi.Strip(m.log.GetContent()) != collapsed || m.input.Value() != "unsent draft" {
		t.Fatal("lost draft or original preview")
	}
}

func TestToolReflow(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.command("echo example")
	m.result(strings.Repeat("中文🙂", 20)+"\n[exit 1]", time.Microsecond)
	m.resize(16, 15)
	if !strings.Contains(m.log.GetContent(), "…") {
		t.Fatal("missing fold after wrapping")
	}
	m.Update(ctrl('o'))
	for _, width := range []int{16, 10, 70} {
		m.resize(width, 15)
		var text strings.Builder
		for line := range strings.SplitSeq(m.log.GetContent(), "\n") {
			if ansi.StringWidth(line) != width {
				t.Fatalf("bad band %d %q", width, line)
			}
			text.WriteString(strings.TrimSpace(ansi.Strip(line)))
		}
		if strings.Count(text.String(), "中文🙂") != 20 || !strings.Contains(text.String(), "<1ms") {
			t.Fatal(text.String())
		}
	}
	m.Update(ctrl('o'))
	if strings.Contains(m.log.GetContent(), "C-o") {
		t.Fatal("short result should fit")
	}
}

func TestRestoreToolPairs(t *testing.T) {
	m := newModel(t.Context(), Config{History: []provider.Message{
		{Role: "assistant", Calls: []provider.Call{
			{ID: "a", Name: "bash", Arguments: `{"command":"first"}`},
			{ID: "b", Name: "bash", Arguments: `{"command":"second"}`},
		}},
		{Role: "tool", CallID: "a", Content: "first result\n[exit 0]", ToolDuration: 1500 * time.Millisecond},
		{Role: "tool", CallID: "b", Content: "last error\n[timeout after 5s]"},
	}})
	blocks := strings.Split(ansi.Strip(m.log.GetContent()), "\n\n")
	if len(blocks) != 2 || !strings.Contains(blocks[0], " first") || !strings.Contains(blocks[0], "first result") ||
		!strings.Contains(blocks[0], "✓ [exit 0] · 1.5s") || !strings.Contains(blocks[1], " second") ||
		!strings.Contains(blocks[1], "last error") || !strings.Contains(blocks[1], "✗ [timeout after 5s]") ||
		strings.Contains(blocks[1], " · ") {
		t.Fatal(blocks)
	}
}

func TestToolScrollAnchor(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.resize(60, 12)
	m.command("list")
	m.result(strings.Repeat("ok\n", 40)+"[exit 0]", time.Second)
	m.note("oi", "Anchor\n"+strings.Repeat("more\n", 20))
	m.refresh(true)
	m.log.SetYOffset(len(m.entries[0].lines) + 1)
	for range 2 {
		m.Update(ctrl('o'))
		if !strings.HasPrefix(ansi.Strip(m.log.View()), " Anchor") {
			t.Fatal("lost scroll position", m.log.YOffset())
		}
	}
}

func TestToolSpacing(t *testing.T) {
	tool := toolView{command: "echo $HOME"}
	for _, tc := range []struct{ output, status, want string }{
		{"", "", "\n echo $HOME\n"},
		{"", "[exit 0]", "\n echo $HOME\n\n ✓ [exit 0]\n"},
		{"home", "[exit 0]", "\n echo $HOME\n\n home\n\n ✓ [exit 0]\n"},
		{"problem", "[exit 1]", "\n echo $HOME\n\n problem\n\n ✗ [exit 1]\n"},
	} {
		tool.output, tool.status = tc.output, tc.status
		for _, expanded := range []bool{false, true} {
			rows := tool.render(40, expanded)
			for i, row := range rows {
				if ansi.StringWidth(row) != 40 || !strings.Contains(row, "48;2;") {
					t.Fatalf("missing full-width background %q", row)
				}
				rows[i] = strings.TrimRight(ansi.Strip(row), " ")
			}
			if got := strings.Join(rows, "\n"); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		}
	}
}
