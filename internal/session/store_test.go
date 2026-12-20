package session

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/lakkiy/oi/internal/provider"
)

func testStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestBindings(t *testing.T) {
	db := testStore(t, ":memory:")
	if _, err := db.Latest("here"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	first, err := db.GetOrCreateBound("here", "one", "test/model", "title")
	if err != nil {
		t.Fatal(err)
	}
	again, err := db.GetOrCreateBound("here", "one", "different", "other")
	if err != nil || again.ID != first.ID || again.Model != "test/model" {
		t.Fatal(again, err)
	}
	second, err := db.GetOrCreateBound("here", "two", "test/model", "two")
	if err != nil || second.ID == first.ID {
		t.Fatal(second, err)
	}
	other, err := db.GetOrCreateBound("there", "one", "test/model", "other")
	if err != nil || other.ID == first.ID {
		t.Fatal(other, err)
	}
	if err := db.Bind("there", "one", first.ID); err == nil {
		t.Fatal("binding crossed workspaces")
	}
	if err := db.Bind("here", "one", second.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := db.Bound("here", "one"); err != nil || got.ID != second.ID {
		t.Fatal(got, err)
	}
	if got, err := db.List("here", 1); err != nil || len(got) != 1 || got[0].ID != second.ID {
		t.Fatal(got, err)
	}
	if _, err := db.Get("here", other.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if got, err := db.Get("there", other.ID[:7]); err != nil || got.ID != other.ID {
		t.Fatal(got, err)
	}
	if _, err := db.GetOrCreateBound("here", "", "test/model", "once"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Bound("here", ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestPersistHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dir #1", "oi.db")
	db := testStore(t, path)
	s, err := db.Create("here", "test/original", "testing")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		t.Fatal("unexpected DB path or permissions", info, err)
	}
	msgs := []provider.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Calls: []provider.Call{{ID: "c", Name: "bash", Arguments: "{}"}}},
		{Role: "tool", CallID: "c", Content: "okay"},
	}
	for _, batch := range [][]provider.Message{msgs[:1], msgs[1:]} {
		if err := db.Append(s.ID, "test/other", batch, provider.Usage{Input: 3, Cached: 2, Output: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = testStore(t, path)
	if got, err := db.History(s.ID); err != nil || !reflect.DeepEqual(got, msgs) {
		t.Fatal(got, err)
	}
	got, err := db.Latest("here")
	if err != nil || got.ID != s.ID || got.Model != "test/other" || got.Input != 6 || got.Cached != 4 || got.Output != 2 {
		t.Fatal(got, err)
	}
}

func TestSingleBindingAndRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oi.db")
	a, b := testStore(t, path), testStore(t, path)
	results := make(chan Session, 2)
	for _, db := range []*Store{a, b} {
		go func() {
			v, err := db.GetOrCreateBound("here", "test", "test/model", "testing")
			if err != nil {
				t.Error(err)
			}
			results <- v
		}()
	}
	one, two := <-results, <-results
	if one.ID == "" || one.ID != two.ID {
		t.Fatalf("created distinct sessions %q and %q", one.ID, two.ID)
	}
	unlock, err := a.Lock(one.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err = b.Lock(one.ID); !errors.Is(err, ErrBusy) {
		t.Fatal("lost exclusive lock", err)
	}
	if _, err = b.Create("other", "test/model", "independent"); err != nil {
		t.Fatal(err)
	}
	unlock()
	release, err := b.Lock(one.ID)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestRollbackOnAppendError(t *testing.T) {
	db := testStore(t, ":memory:")
	s, err := db.Create("here", "test/model", "title")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.db.Exec(`CREATE TRIGGER fail_second BEFORE INSERT ON messages
		WHEN (SELECT count(*) FROM messages)=1 BEGIN SELECT RAISE(ABORT,'test'); END`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Append(s.ID, "test/other", make([]provider.Message, 2), provider.Usage{Input: 10}); err == nil {
		t.Fatal("expected failure")
	}
	if msgs, err := db.History(s.ID); err != nil || len(msgs) != 0 {
		t.Fatal(msgs, err)
	}
	if got, err := db.Latest("here"); err != nil || got.Input != 0 || got.ContextInput != 0 || got.Model != s.Model {
		t.Fatal(got, err)
	}
}

func TestChannelClaims(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oi.db")
	db := testStore(t, path)
	if ok, err := db.ClaimUpdate("a", 23); !ok || err != nil {
		t.Fatal(ok, err)
	}
	other := testStore(t, path)
	if ok, err := other.ClaimUpdate("a", 23); ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := other.ClaimUpdate("b", 23); !ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestHistoryOffsetsAndTitle(t *testing.T) {
	db := testStore(t, ":memory:")
	s, err := db.Create("here", "test/model", "")
	if err != nil {
		t.Fatal(err)
	}
	title := strings.Repeat("猫", 80)
	msgs := []provider.Message{
		{Role: "user", Content: title + "111\nwhere"},
		{Role: "assistant", Content: "here"},
		{Role: "user", Content: "what"},
	}
	for _, msg := range msgs {
		if err := db.Append(s.ID, s.Model, []provider.Message{msg}, provider.Usage{}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := db.Count(s.ID); err != nil || got != 3 {
		t.Fatal(got, err)
	}
	if got, err := db.Latest("here"); err != nil || got.Title != title {
		t.Fatal(got, err)
	}
	for _, offset := range []int{1, -2} {
		if got, err := db.HistoryFrom(s.ID, offset); err != nil || !reflect.DeepEqual(got, msgs[1:]) {
			t.Fatal(got, err)
		}
	}
}

func TestLastContextSurvivesUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oi.db")
	db := testStore(t, path)
	s, err := db.GetOrCreateBound("here", "tab", "test/model", "original")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Append(s.ID, s.Model, []provider.Message{{Role: "user", Content: "hi"}}, provider.Usage{Input: 30}); err != nil {
		t.Fatal(err)
	}
	// Simulate a database from before the new table existed.
	if _, err := db.db.Exec("DROP TABLE session_context"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = testStore(t, path)
	if got, err := db.Bound("here", "tab"); err != nil || got.ContextInput != 0 || got.Input != 30 || got.Title != "original" {
		t.Fatal(got, err)
	}
	if n, err := db.Count(s.ID); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	for _, input := range []int{50, 20} {
		if err := db.Append(s.ID, s.Model, nil, provider.Usage{Input: input, Cached: 10}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = testStore(t, path)
	if got, err := db.Get("here", s.ID); err != nil || got.Input != 100 || got.Cached != 20 || got.ContextInput != 20 {
		t.Fatal(got, err)
	}
	if err := db.Append(s.ID, s.Model, nil, provider.Usage{}); err != nil {
		t.Fatal(err)
	}
	if got, err := db.Latest("here"); err != nil || got.Input != 100 || got.ContextInput != 0 {
		t.Fatal(got, err)
	}
}
