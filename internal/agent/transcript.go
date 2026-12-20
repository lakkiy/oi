package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/lakkiy/oi/internal/provider"
)

// Count is a cursor into the active path, not the length of Messages.
// A database commit can survive an interrupted snapshot replacement.
type snapshot struct {
	Revision int                `json:"tree_revision,omitempty"`
	Count    int                `json:"history_count"`
	Messages []provider.Message `json:"messages"`
}

func (s snapshot) save(path string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".transcript-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	err = enc.Encode(s)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func readSnapshot(path string) (snapshot, error) {
	var s snapshot
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if json.Unmarshal(b, &s) != nil || s.Count < 0 || s.Messages == nil || !valid(s.Messages) {
		return snapshot{}, errors.New("invalid transcript or incomplete tool calls")
	}
	return s, nil
}

func valid(messages []provider.Message) bool {
	pending := map[string]bool{}
	for _, m := range messages {
		if m.Role == "tool" {
			if !pending[m.CallID] || len(m.Calls) > 0 {
				return false
			}
			delete(pending, m.CallID)
			continue
		}
		if len(pending) > 0 || (m.Role != "user" && m.Role != "assistant") {
			return false
		}
		for _, call := range m.Calls {
			if m.Role != "assistant" || call.ID == "" || pending[call.ID] || call.Name == "" {
				return false
			}
			pending[call.ID] = true
		}
	}
	return len(pending) == 0
}

func (a *Agent) load(path string, emit func(Event)) (snapshot, error) {
	count, revision, err := a.Store.Position(a.ID)
	if err != nil {
		return snapshot{}, err
	}
	s, err := readSnapshot(path)
	if s.Revision != revision {
		s = snapshot{Revision: revision}
	} else if s.Count > count {
		err = errors.New("stale transcript")
	}
	if err != nil && !os.IsNotExist(err) {
		emit(Event{Kind: "warning", Text: "Transcript could not be loaded. Restored the session history."})
		s = snapshot{Revision: revision}
	}
	tail, err := a.Store.HistoryFrom(a.ID, s.Count)
	if err != nil {
		return s, fmt.Errorf("load history: %w", err)
	}
	s.Messages = append(s.Messages, tail...)
	s.Count = count
	return s, nil
}
