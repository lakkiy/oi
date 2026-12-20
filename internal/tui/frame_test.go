package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/lakkiy/oi/internal/agent"
	"github.com/lakkiy/oi/internal/provider"
)

// The provider cannot complete until the UI has actually drawn a partial reply.
func TestPaintBeforeCompletion(t *testing.T) {
	finish := make(chan struct{})
	m := newModel(t.Context(), Config{
		Model: "test/proxy:high", Workspace: "/dev/repo",
		Usage: provider.Usage{Input: 8}, Window: func(string) int { return 8192 },
		Send: func(ctx context.Context, _ string, emit func(agent.Event)) error {
			emit(agent.Event{Kind: "summary", Text: "Checking files"})
			emit(agent.Event{Kind: "delta", Text: "first part"})
			select {
			case <-finish:
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
				return errors.New("no frame before completion")
			}
			emit(agent.Event{Kind: "delta", Text: ", second part"})
			emit(agent.Event{Kind: "usage", Usage: provider.Usage{Input: 35, Output: 10, Cached: 30}})
			return nil
		},
	})
	m.Init()
	m.Update(branchMsg("topic"))
	m.input.SetValue("question")
	cmd := m.submit()
	if !strings.Contains(m.View().Content, "Thinking") {
		t.Fatal("missing progress")
	}
	for m.reply.Len() == 0 && cmd != nil {
		_, cmd = m.Update(cmd())
	}
	v := ansi.Strip(m.View().Content)
	if cmd == nil || !strings.Contains(v, "Checking files") || strings.Contains(v, "//") || !strings.Contains(v, "first part") ||
		!strings.Contains(v, "Writing") || strings.Contains(v, "second part") {
		t.Fatal(v)
	}
	close(finish)
	for cmd != nil {
		_, cmd = m.Update(cmd())
	}
	v = ansi.Strip(m.View().Content)
	if !strings.HasPrefix(strings.TrimSpace(v), "question") || strings.Contains(v, "You") || strings.Contains(v, "Thinking") || strings.Count(v, "first part, second part") != 1 {
		t.Fatal(v)
	}
	footer := v[strings.LastIndexByte(v, '\n')+1:]
	if !strings.HasPrefix(footer, "↑43 ↓10 CH70% 0.4%/8.2k   repo (topic)") || !strings.HasSuffix(footer, "proxy • high") {
		t.Fatal(v)
	}
}

func TestToolAndDiffColors(t *testing.T) {
	m := newModel(t.Context(), Config{})
	const diff = "diff --git a/a b/a\n@@ -1 +1 @@\n-old\n+new"
	m.userMessage("hello")
	m.note("oi", "world")
	m.command("git diff")
	m.result(diff+"\n[exit 0]", 87*time.Millisecond)
	m.command("false")
	m.result("problem\x1b]52;c;inject\a\n[exit 1]", 2300*time.Millisecond)
	m.Update(diffMsg{patch: diff})
	m.note("oi", "```diff\n"+diff+"\n```")
	m.refresh(true)
	v := m.log.GetContent()
	for _, item := range []string{band.Render(" hello" + strings.Repeat(" ", m.width-6)), "world", " git diff", "✓ [exit 0] · 87ms", "✗ [exit 1] · 2.3s", "problem"} {
		if !strings.Contains(v, item) {
			t.Fatalf("missing %q in %q", item, v)
		}
	}
	if strings.Count(v, "48;2;21;44;35") != 10 || strings.Count(v, "48;2;57;30;35") != 7 || strings.Contains(v, "inject") {
		t.Fatalf("unexpected tool backgrounds or unsafe output: %q", v)
	}
	for text, color := range map[string]string{"+new": "38;5;77", "-old": "38;5;203", "@@ -1 +1 @@": "38;5;38"} {
		count := 0
		for line := range strings.SplitSeq(v, "\n") {
			if strings.Contains(line, text) && strings.Contains(line, color) {
				count++
			}
		}
		if count != 3 {
			t.Fatalf("missing diff highlighting for %s: %q", text, v)
		}
	}
}

func TestRetryAndReset(t *testing.T) {
	var calls, continues int
	var reset bool
	m := newModel(t.Context(), Config{
		Model: "p/m",
		ChangeModel: func(s string) error {
			if s == "p/new:high" {
				return nil
			}
			return errors.New("unknown provider")
		},
		New: func() { reset = true },
		Send: func(_ context.Context, text string, emit func(agent.Event)) error {
			calls++
			if text != "question" {
				return errors.New("wrong input")
			}
			emit(agent.Event{Kind: "session", Text: "123"})
			emit(agent.Event{Kind: "retry", Text: "HTTP 502 · retry 1/2"})
			checkpoint := -1
			if calls == 2 {
				checkpoint = 3
			}
			emit(agent.Event{Kind: "interrupted", Checkpoint: checkpoint})
			return errors.New("HTTP 502")
		},
		Continue: func(_ context.Context, count int, emit func(agent.Event)) error {
			if count != 3 {
				return errors.New("lost checkpoint")
			}
			continues++
			emit(agent.Event{Kind: "delta", Text: "recovered"})
			return nil
		},
	})
	send := func(s string) {
		m.input.SetValue(s)
		cmd := m.submit()
		for cmd != nil {
			_, cmd = m.Update(cmd())
		}
	}
	send("question")
	if !strings.Contains(m.log.GetContent(), "/retry") || !strings.Contains(m.log.GetContent(), "retry 1/2") {
		t.Fatal(m.entries)
	}
	send("/retry")
	send("/model bad")
	if m.cfg.Model != "p/m" {
		t.Fatal(m.cfg.Model)
	}
	send("/model p/new:high")
	send("/retry")
	send("/retry")
	if calls != 2 || continues != 1 || !strings.Contains(m.log.GetContent(), "recovered") ||
		strings.Count(m.log.GetContent(), "question") != 1 || m.cfg.Model != "p/new:high" {
		t.Fatal(m.entries)
	}
	send("/clear")
	if len(m.entries) > 0 || reset || m.cfg.SessionID != "123" {
		t.Fatal("clear changed the session")
	}
	send("/new")
	if !reset || m.cfg.SessionID != "" || m.retryable {
		t.Fatal("failed to start a new session")
	}
}

func TestComposerAndMenuFit(t *testing.T) {
	m := newModel(t.Context(), Config{Workspace: "/demo/project", Model: "mycodex/gpt-6.3-astra:high"})
	m.Init()
	m.Update(branchMsg("a-very-long-topic-name"))
	for _, width := range []int{10, 12, 27, 60, 80, 120} {
		for _, height := range []int{5, 7, 8, 12, 24} {
			for _, draft := range []string{"/", "", strings.Repeat("中文123\n", 10)} {
				m.Update(tea.WindowSizeMsg{Width: width, Height: height})
				m.input.SetValue(draft)
				m.layout(true)
				rows := strings.Split(m.View().Content, "\n")
				if len(rows) != height {
					t.Fatalf("%dx%d rows=%d draft=%q\n%s", width, height, len(rows), draft, ansi.Strip(m.View().Content))
				}
				for _, row := range rows {
					if ansi.StringWidth(row) > width {
						t.Fatalf("row too wide for %d: %q", width, row)
					}
				}
				if draft == "/" && height >= 12 && !strings.Contains(ansi.Strip(m.View().Content), "/help") {
					t.Fatal(rows)
				}
			}
		}
	}
}

func TestWideGraphemeAndScroll(t *testing.T) {
	m := newModel(t.Context(), Config{})
	body := "x" + strings.Repeat("中文🙂", 600)
	m.note("oi", body)
	for _, w := range []int{20, 41, 60, 119} {
		m.resize(w, 15)
		text := ansi.Strip(m.log.GetContent())
		if strings.ReplaceAll(strings.TrimPrefix(text, " "), "\n ", "") != body+"\n" {
			t.Fatal("lost a character when wrapping")
		}
		for _, row := range strings.Split(text, "\n") {
			if ansi.StringWidth(row) > w {
				t.Fatalf("overflow at width %d", w)
			}
		}
	}
	m.Update(alt('v'))
	top := m.log.YOffset()
	m.reply.WriteString("partial")
	m.refresh(m.log.AtBottom())
	if m.log.YOffset() != top || m.log.AtBottom() {
		t.Fatal("lost scroll position")
	}
	m.Update(alt('>'))
	if !m.log.AtBottom() {
		t.Fatal("failed to resume following")
	}
}

func TestDismissPendingDiff(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.input.SetValue("/diff")
	if cmd := m.submit(); cmd == nil {
		t.Fatal("no diff command")
	}
	generation := m.diffGeneration
	m.input.SetValue("/new")
	m.submit()
	m.Update(diffMsg{generation: generation, patch: "old diff"})
	if strings.Contains(m.View().Content, "old diff") {
		t.Fatal("stale diff shown in new session")
	}
}

func TestRealCursorAndSeparator(t *testing.T) {
	m := newModel(t.Context(), Config{Workspace: "/work/oi", Model: "demo/test"})
	m.Init()
	m.resize(42, 12)
	check := func(x, y int) {
		t.Helper()
		v := m.View()
		rows := strings.Split(ansi.Strip(v.Content), "\n")
		if v.Cursor == nil || v.Cursor.X != x || v.Cursor.Y != y {
			t.Fatalf("cursor %v want (%d,%d)\n%s", v.Cursor, x, y, strings.Join(rows, "\n"))
		}
		if rows[m.height-m.input.Height()-3] != strings.Repeat("─", m.width) ||
			strings.TrimSpace(rows[m.height-2]) != "" || strings.Count(v.Content, "─") != m.width || strings.ContainsAny(v.Content, "╭╮╰╯") {
			t.Fatal("expected one full width rule", rows)
		}
	}
	check(2, 9)
	if got := strings.TrimSpace(ansi.Strip(m.input.View())); got != "›" {
		t.Fatalf("empty input %q", got)
	}
	m.Update(tea.PasteMsg{Content: "你好a"})
	check(7, 9)
	m.Update(ctrl('b'))
	check(6, 9)
	m.Update(ctrl('j'))
	check(2, 9)
	m.Update(ctrl('p'))
	check(2, 8)
	m.input.Reset()
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	check(3, 9)
	m.Update(ctrl('n'))
	check(3, 9)
	m.Update(ctrl('g'))
	check(3, 9)
	m.input.Reset()
	m.Update(tea.PasteMsg{Content: strings.Repeat("行\n", 8) + "尾"})
	check(4, 9)
	m.Update(ctrl('p'))
	check(4, 8)
}

func TestCursorAtWideCharacterWrap(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.Init()
	for w := 10; w <= 25; w++ {
		m.resize(w, 12)
		for _, draft := range []string{"", "x"} {
			m.input.SetValue(draft)
			for range 20 {
				m.Update(tea.KeyPressMsg{Code: '中', Text: "中"})
				v := m.View()
				lines := strings.Split(ansi.Strip(v.Content), "\n")
				line := strings.TrimRight(lines[m.height-3], " ")
				want := max(2, ansi.StringWidth(line))
				if v.Cursor == nil || v.Cursor.Y != m.height-3 || v.Cursor.X != want || v.Cursor.X >= w {
					t.Fatalf("width=%d cursor=%v want x=%d\n%s", w, v.Cursor, want, ansi.Strip(v.Content))
				}
			}
		}
	}
}

func TestCompactStatus(t *testing.T) {
	m := newModel(t.Context(), Config{
		Usage: provider.Usage{Input: 29000, Output: 13000, Cached: 28710}, ContextInput: 40000,
		Workspace: "/test/oi", Model: "demo/example:high", Window: func(string) int { return 1000000 },
	})
	m.Update(branchMsg("master"))
	for _, w := range []int{120, 48, 32, 15} {
		m.resize(w, 18)
		bar := ansi.Strip(m.footer())
		if ansi.StringWidth(bar) > w || strings.ContainsAny(bar, "\n\ufe0f") || !strings.HasPrefix(bar, "↑29k ↓13k") {
			t.Fatal(bar)
		}
		if w >= 48 && !strings.HasPrefix(bar, "↑29k ↓13k CH99% 4.0%/1M   oi (master)") {
			t.Fatal(bar)
		}
		if w == 120 && !strings.HasSuffix(bar, "example • high") {
			t.Fatal(bar)
		}
	}
	m.resize(80, 18)
	m.cfg.Window = nil
	m.cfg.Usage = provider.Usage{}
	if bar := ansi.Strip(m.footer()); !strings.HasPrefix(bar, "↑0 ↓0 CH0% 40k/?") {
		t.Fatal(bar)
	}
}

func TestHistoryBandsAndComments(t *testing.T) {
	m := newModel(t.Context(), Config{History: []provider.Message{{Role: "user", Content: "你好\n第二行\x1b[31m"}}})
	m.summary.WriteString("Checking the tree.\nReading files.")
	for _, w := range []int{16, 60, 10} {
		m.resize(w, 24)
		raw := m.log.GetContent()
		userRows, notes, ok := strings.Cut(raw, "\n\n")
		if !ok || strings.Contains(raw, "You") || strings.Contains(raw, "Thinking") || strings.Contains(raw, "\x1b[31m") {
			t.Fatal(raw)
		}
		for _, row := range strings.Split(userRows, "\n") {
			if ansi.StringWidth(row) != w || !strings.Contains(row, "48;5;236") {
				t.Fatalf("missing full-width band %q", row)
			}
		}
		for _, row := range strings.Split(notes, "\n") {
			text := strings.TrimPrefix(ansi.Strip(row), " ")
			if ansi.StringWidth(row) > w || strings.HasPrefix(text, "// ") || row != " "+comment.Render(text) {
				t.Fatal(row)
			}
		}
	}
	live := m.log.GetContent()
	m.finishSummary()
	m.refresh(true)
	if m.log.GetContent() != live {
		t.Fatal("finished summary lost formatting")
	}
}

func TestFooterModelAndWindow(t *testing.T) {
	m := newModel(t.Context(), Config{
		Model: "mygrok/grok-4.7-build-fast:high", Window: func(string) int { return 500000 },
	})
	got := ansi.Strip(m.footer())
	if !strings.HasPrefix(got, "↑0 ↓0 CH0% 0.0%/500k") || !strings.HasSuffix(got, "(mygrok) grok-4.7-build-fast • high") ||
		strings.Contains(got, "mygrok/") || strings.Contains(got, "ctx") {
		t.Fatal(got)
	}
	for name, want := range map[string]string{
		"demo/team/model:free": "(demo) team/model:free • high",
		"demo/qwen:8b:high":    "(demo) qwen:8b • high",
		"demo/model":           "(demo) model • high",
		"demo/model:default":   "(demo) model",
	} {
		if got := modelLabel(name); got != want {
			t.Errorf("modelLabel(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestErrorBand(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.note("Error", "provider: HTTP 400 Bad Request\n/retry to try this step again\x1b[32m")
	for _, width := range []int{80, 16, 43} {
		m.resize(width, 24)
		rows := strings.Split(m.log.GetContent(), "\n")
		for _, row := range rows {
			if ansi.StringWidth(row) != width || !strings.Contains(row, "48;5;52") || strings.Contains(row, "\x1b[32m") {
				t.Fatalf("unshaded or unsafe error row %q", row)
			}
		}
		if !strings.Contains(ansi.Strip(rows[1]), "Error") || strings.TrimSpace(ansi.Strip(rows[0]+rows[len(rows)-1])) != "" {
			t.Fatal(rows)
		}
	}
}

func TestActivityInSeparator(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.cancel = func() {}
	m.started = time.Now()
	m.activity = "Thinking"
	m.cfg.Goal.Text = strings.Repeat("中文", 30)
	m.input.SetValue("draft")
	for _, w := range []int{10, 36, 88} {
		m.resize(w, 12)
		rows := strings.Split(ansi.Strip(m.View().Content), "\n")
		line := rows[8]
		if len(rows) != 12 || ansi.StringWidth(line) != w || !strings.HasPrefix(line, "── ") || !strings.HasSuffix(line, "──") ||
			w >= 36 && !strings.Contains(line, "Thinking") || !strings.Contains(rows[9], "draft") || strings.TrimSpace(rows[10]) != "" {
			t.Fatalf("%d: %q", w, rows)
		}
	}
}

func TestUnlabelledReply(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.summary.WriteString("Reading")
	m.reply.WriteString("Answer")
	m.refresh(true)
	live := m.log.GetContent()
	if live != " "+comment.Render("Reading")+"\n\n Answer\n" {
		t.Fatalf("unexpected live content %q", live)
	}
	m.finishReply()
	m.refresh(true)
	if m.log.GetContent() != live {
		t.Fatal("changed formatting after stream")
	}
}

func TestTokenSpeed(t *testing.T) {
	if speedLabel(0.4) != "<1tok/s" || speedLabel(157) != "157tok/s" {
		t.Fatal("expected compact speed labels")
	}
	m := newModel(t.Context(), Config{Workspace: "/test/oi", Model: "mygrok/grok-4.7-build-fast:high",
		Window: func(string) int { return 500000 }})
	m.Update(branchMsg("master"))
	m.cancel = func() {}
	m.receive(batch{events: []agent.Event{{Kind: "usage", Usage: provider.Usage{Input: 22000, Output: 9700, OutputRate: 199.8}}}})
	for _, width := range []int{100, 80, 60, 32} {
		m.resize(width, 18)
		bar := ansi.Strip(m.footer())
		if ansi.StringWidth(bar) > width || strings.Contains(bar, "↓9.7k 200tok/s CH") != (width >= 80) ||
			width >= 80 && !strings.HasSuffix(bar, "(mygrok) grok-4.7-build-fast • high") ||
			!strings.Contains(m.totals(), "200tok/s") {
			t.Fatal(width, bar)
		}
	}
	if err := m.switchModel("/thinking", "low"); err != nil || strings.Contains(m.totals(), "tok/s") {
		t.Fatal(err, m.totals())
	}
}

func TestReplyBlockSpacing(t *testing.T) {
	const body = "项目\n## 用法\n\n\n正文\n~~~sh\nls\n\npwd\n~~~\n| 名字 | 说明 |\n|---|---|\n| 示例 | Hello |\n结束"
	m := newModel(t.Context(), Config{})
	m.reply.WriteString(body)
	for _, width := range []int{24, 64} {
		m.resize(width, 30)
		live := ansi.Strip(m.log.GetContent())
		if !strings.HasPrefix(live, " 项目\n\n 用法\n\n 正文\n\n sh\n ls\n\n pwd\n\n ┌") ||
			!strings.HasSuffix(live, "┘\n\n 结束\n") {
			t.Fatal(live)
		}
		var tableWidth int
		for line := range strings.SplitSeq(live, "\n") {
			if line != "" && (!strings.HasPrefix(line, " ") || ansi.StringWidth(line) > width-1) {
				t.Fatal(line)
			}
			if strings.HasPrefix(line, " ┌") {
				tableWidth = ansi.StringWidth(line)
			}
			if tableWidth > 0 && ansi.StringWidth(line) != tableWidth {
				t.Fatal("misaligned table", line)
			}
			if strings.HasPrefix(line, " └") {
				tableWidth = 0
			}
		}
	}
	live := m.log.GetContent()
	m.finishReply()
	m.refresh(true)
	if live != m.log.GetContent() {
		t.Fatal("spacing changed after streaming")
	}
	m.userMessage("next")
	m.refresh(true)
	if !strings.Contains(ansi.Strip(m.log.GetContent()), " 结束\n\n ") {
		t.Fatal("wrong gap after reply")
	}
}
