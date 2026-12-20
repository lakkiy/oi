package session

import (
	"errors"
	"testing"

	"github.com/lakkiy/oi/internal/provider"
)

func TestTreeForkAndSettings(t *testing.T) {
	s := testStore(t, ":memory:")
	root, err := s.Create("ws", "p/old", "")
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
		{Role: "assistant", Calls: []provider.Call{{ID: "call", Name: "bash"}}},
		{Role: "tool", CallID: "call", Content: "result"},
		{Role: "assistant", Content: "answer"},
		{Role: "user", Content: "second"},
		{Role: "assistant", Content: "done"},
	}
	if err = s.Append(root.ID, "p/new:high", h, provider.Usage{Input: 100}); err != nil {
		t.Fatal(err)
	}
	points, err := s.Tree("ws", root.ID, false)
	if err != nil || len(points) != 5 || points[1].Offset != 4 || points[2].Offset != 4 || points[4].Text != "中文" {
		t.Fatal(points, err)
	}
	bad := Point{ID: root.ID, Offset: 2, Role: "oi"}
	if _, _, err = s.Split("ws", "tab", "p/m", bad, false); err == nil {
		t.Fatal("cut through tool group")
	}
	branch, draft, err := s.Split("ws", "tab", "p/m", points[2], false)
	if err != nil || draft != "second" || branch.Input != 0 {
		t.Fatal(err, branch, draft)
	}
	if count, _ := s.Count(branch.ID); count != 4 {
		t.Fatal(count)
	}
	if g, _ := s.Goal(branch.ID); g.Text != "" {
		t.Fatal("inherited a future goal")
	}
	if err = s.Append(branch.ID, "p/m", []provider.Message{{Role: "user", Content: "revised"}}, provider.Usage{}); err != nil {
		t.Fatal(err)
	}
	tree, err := s.Tree("ws", branch.ID, false)
	if err != nil || len(tree) != 7 || tree[2].Depth != 1 || tree[2].Text != "revised" {
		t.Fatal(tree, err)
	}
	forkPoints, err := s.Tree("ws", branch.ID, true)
	if err != nil || len(forkPoints) != 2 {
		t.Fatal(err, forkPoints)
	}
	fork, draft, err := s.Split("ws", "tab", "p/m", forkPoints[0], true)
	if err != nil || draft != "first" {
		t.Fatal(err, draft)
	}
	separate, err := s.Tree("ws", fork.ID, false)
	if err != nil || len(separate) != 1 {
		t.Fatal(err, separate)
	}
	old, _, err := s.Split("ws", "tab", "p/m", points[4], false)
	if err != nil || old.ID != root.ID || old.Model != "p/new:high" {
		t.Fatal(old, err)
	}
	if g, _ := s.Goal(old.ID); g != goal {
		t.Fatal(g)
	}
	if bound, _ := s.Bound("ws", "tab"); bound.ID != root.ID {
		t.Fatal(bound)
	}
	if _, _, err = s.Split("other", "tab", "p/m", points[0], false); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	unlock, _ := s.Lock(root.ID)
	defer unlock()
	if !errors.Is(s.Rename(root.ID, "bad"), ErrBusy) {
		t.Fatal("renamed locked session")
	}
}
