package session

import (
	"database/sql"
	"errors"
	"time"
)

type Goal struct {
	Text, Status string
}

func (s *Store) Goal(id string) (Goal, error) {
	var g Goal
	err := s.db.QueryRow("SELECT objective,status FROM goals WHERE session_id=?", id).Scan(&g.Text, &g.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return Goal{}, nil
	}
	return g, err
}

// Settings are changed between turns, under the same lock as model requests.
func (s *Store) SetGoal(id string, g Goal) error {
	unlock, err := s.Lock(id)
	if err != nil {
		return err
	}
	defer unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if g.Text == "" {
		_, err = tx.Exec("DELETE FROM goals WHERE session_id=?", id)
	} else {
		_, err = tx.Exec(`INSERT INTO goals(session_id,objective,status) VALUES(?,?,?)
   ON CONFLICT(session_id) DO UPDATE SET objective=excluded.objective,status=excluded.status`, id, g.Text, g.Status)
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE sessions SET updated=? WHERE id=?", time.Now().UnixNano(), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetModel(id, name string) error {
	unlock, err := s.Lock(id)
	if err != nil {
		return err
	}
	defer unlock()
	result, err := s.db.Exec("UPDATE sessions SET model=?,updated=? WHERE id=?", name, time.Now().UnixNano(), id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) Rename(id, title string) error {
	unlock, err := s.Lock(id)
	if err != nil {
		return err
	}
	defer unlock()
	_, err = s.db.Exec("UPDATE sessions SET title=?, updated=? WHERE id=?", title, time.Now().UnixNano(), id)
	return err
}
