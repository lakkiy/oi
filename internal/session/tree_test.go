package session

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/lakkiy/oi/internal/provider"
)

func TestTreeForkAndSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tree.db")
	s := testStore(t, path)
	root, err := s.GetOrCreateBound("ws", "tab", "p/old", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Rename(root.ID, "中文"); err != nil {
		t.Fatal(err)
	}
	if err = s.SetModel(root.ID, "p/new:high"); err != nil {
		t.Fatal(err)
	}
	goal := Goal{"finish", "active"}
	if err = s.SetGoal(root.ID, goal); err != nil {
		t.Fatal(err)
	}
	h := []provider.Message{
		{Role: "user", Content: "first"},
		{Role: "assistant", Calls: []provider.Call{{ID: "a", Name: "bash", Arguments: `{"command":"pwd"}`}, {ID: "b", Name: "bash"}}},
		{Role: "tool", CallID: "a", Content: "one"},
		{Role: "tool", CallID: "b", Content: "two"},
		{Role: "assistant", Content: "answer"},
		{Role: "user", Content: "second"},
		{Role: "assistant", Content: "done"},
	}
	add := func(msgs []provider.Message) {
		t.Helper()
		if err := s.Append(root.ID, "p/new:high", msgs, provider.Usage{Input: 100}); err != nil {
			t.Fatal(err)
		}
	}
	add(h)
	points, err := s.Tree("ws", root.ID, false)
	if err != nil || len(points) != 5 || points[1].Text != "pwd" || !points[4].Current {
		t.Fatal(points, err)
	}
	bad := points[1]
	bad.Seq--
	if _, _, err = s.Navigate("ws", "tab", "p/m", bad, false); err == nil {
		t.Fatal("cut through tool group")
	}
	move := func(p Point, fork bool) (Session, string) {
		t.Helper()
		dst, draft, err := s.Navigate("ws", "tab", "p/m", p, fork)
		if err != nil {
			t.Fatal(err)
		}
		if !fork && (dst.ID != root.ID || dst.Title != "中文" || dst.Model != "p/new:high") {
			t.Fatal(dst)
		}
		return dst, draft
	}
	check := func(want int, last string) {
		t.Helper()
		history, err := s.History(root.ID)
		if err != nil || len(history) != want || want > 0 && history[want-1].Content != last {
			t.Fatal(history, err)
		}
		if count, err := s.Count(root.ID); err != nil || count != want {
			t.Fatal(count, err)
		}
	}
	move(points[1], false)
	check(4, "two")
	dst, draft := move(points[3], false)
	if draft != "second" || dst.Input != 100 {
		t.Fatal(dst, draft)
	}
	check(5, "answer")
	if tree, err := s.Tree("ws", root.ID, false); err != nil || len(tree) != 5 || !tree[2].Current {
		t.Fatal(tree, err)
	}
	if g, _ := s.Goal(root.ID); g != goal {
		t.Fatal(g)
	}
	add([]provider.Message{{Role: "user", Content: "revised"}, {Role: "assistant", Content: "new answer"}})
	tree, err := s.Tree("ws", root.ID, false)
	if err != nil || len(tree) != 7 || tree[5].Parent != points[3].Parent || !tree[5].Active || tree[4].Active {
		t.Fatal(tree, err)
	}
	if list, _ := s.List("ws", 0); len(list) != 1 || list[0].Input != 200 {
		t.Fatal(list)
	}
	if bound, _ := s.Bound("ws", "tab"); bound.ID != root.ID {
		t.Fatal(bound)
	}
	move(points[4], false)
	check(7, "done")
	s.Close()
	s = testStore(t, path)
	check(7, "done")
	move(tree[6], false)
	check(7, "new answer")
	if tail, _ := s.HistoryFrom(root.ID, -2); len(tail) != 2 || tail[0].Content != "revised" {
		t.Fatal(tail)
	}
	add([]provider.Message{{Role: "user", Content: "third"}, {Role: "assistant", Content: "last"}})
	prompts, err := s.Tree("ws", root.ID, true)
	if err != nil || len(prompts) != 4 {
		t.Fatal(prompts, err)
	}
	fork, draft := move(prompts[3], true)
	if fork.ID == root.ID || draft != "third" || fork.Input != 0 {
		t.Fatal(fork, draft)
	}
	if h, err := s.History(fork.ID); err != nil || len(h) != 7 || h[5].Content != "revised" {
		t.Fatal(h, err)
	}
	if bound, _ := s.Bound("ws", "tab"); bound.ID != fork.ID {
		t.Fatal(bound)
	}
	move(points[0], false)
	check(0, "")
	add([]provider.Message{{Role: "user", Content: "fresh"}, {Role: "assistant", Content: "ok"}})
	check(2, "ok")
	if _, _, err = s.Navigate("other", "tab", "p/m", points[0], false); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	unlock, _ := s.Lock(root.ID)
	defer unlock()
	if !errors.Is(s.Rename(root.ID, "bad"), ErrBusy) {
		t.Fatal("renamed locked session")
	}
	if _, _, err = s.Navigate("ws", "tab", "p/m", points[0], false); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}

func TestUpgradeLinearHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s := testStore(t, path)
	root, err := s.Create("here", "p/m", "old")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Append(root.ID, "p/m", []provider.Message{{Role: "user", Content: "old"}, {Role: "assistant", Content: "answer"}}, provider.Usage{}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("DROP TRIGGER advance_head; DROP TRIGGER init_head; DROP TABLE message_links; DROP TABLE session_heads"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = testStore(t, path)
	nodes, err := s.Tree("here", root.ID, false)
	if err != nil || len(nodes) != 2 || !nodes[1].Current || nodes[1].Parent != nodes[0].Seq {
		t.Fatal(nodes, err)
	}
	if _, _, err = s.Navigate("here", "", "p/m", nodes[0], false); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = testStore(t, path)
	if n, err := s.Count(root.ID); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
