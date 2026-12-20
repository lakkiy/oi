package session

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/lakkiy/oi/internal/provider"
)

type Point struct {
	ID, Role, Text string
	Offset, Depth  int
}

// Tree lists only user prompts, completed replies and branch tips. A turn's
// tool calls and results always belong to the same side of a split.
func (s *Store) Tree(workspace, id string, fork bool) ([]Point, error) {
	current, err := s.Get(workspace, id)
	if err != nil {
		return nil, err
	}
	root := current.ID
	type edge struct {
		id string
		at int
	}
	children := map[string][]edge{}
	if !fork {
		if err := s.db.QueryRow("SELECT root FROM branches WHERE session_id=?", current.ID).Scan(&root); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		rows, err := s.db.Query(`SELECT b.parent,b.session_id,b.split FROM branches b JOIN sessions s ON b.session_id=s.id
   WHERE b.root=? AND s.workspace=? ORDER BY b.split,s.updated`, root, workspace)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var parent string
			var e edge
			if err := rows.Scan(&parent, &e.id, &e.at); err != nil {
				return nil, err
			}
			children[parent] = append(children[parent], e)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		rows.Close()
	}
	var points []Point
	var visit func(string, int, int) error
	visit = func(sid string, start, depth int) error {
		ss, err := s.Get(workspace, sid)
		if err != nil {
			return err
		}
		history, err := s.previews(sid, start)
		if err != nil {
			return err
		}
		kids := children[sid]
		for i := 0; i <= len(history); i++ {
			offset := start + i
			for len(kids) > 0 && kids[0].at == offset {
				if err := visit(kids[0].id, offset, depth+1); err != nil {
					return err
				}
				kids = kids[1:]
			}
			if i == len(history) {
				break
			}
			msg := history[i]
			switch {
			case msg.Role == "user":
				points = append(points, Point{sid, "user", msg.Content, offset, depth})
			case !fork && msg.Role == "assistant":
				points = append(points, Point{sid, "oi", msg.Content, offset + 1, depth})
			}
		}
		if !fork {
			points = append(points, Point{sid, "tip", ss.Title, start + len(history), depth})
		}
		return nil
	}
	err = visit(root, 0, 0)
	return points, err
}

// A preview keeps the original offsets without loading tool logs or
// entire model responses into the menu. Split reads the full draft later.
func (s *Store) previews(id string, start int) ([]provider.Message, error) {
	rows, err := s.db.Query(`SELECT
  CASE WHEN coalesce(json_array_length(data,'$.calls'),0)=0 THEN data->>'$.role' ELSE 'call' END,
  substr(data->>'$.content',1,180)
  FROM messages WHERE session_id=? ORDER BY seq LIMIT -1 OFFSET ?`, id, start)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []provider.Message
	for rows.Next() {
		var msg provider.Message
		if err := rows.Scan(&msg.Role, &msg.Content); err != nil {
			return nil, err
		}
		result = append(result, msg)
	}
	return result, rows.Err()
}

// Split copies an immutable prefix and binds the tab in one transaction.
// Independent forks are roots of their own trees.
func (s *Store) Split(workspace, key, model string, p Point, fork bool) (Session, string, error) {
	unlock, err := s.Lock(p.ID)
	if err != nil {
		return Session{}, "", err
	}
	defer unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Session{}, "", err
	}
	defer tx.Rollback()
	src, err := read(tx.QueryRow("SELECT "+columns+" FROM sessions WHERE workspace=? AND id=?", workspace, p.ID))
	if err != nil {
		return Session{}, "", err
	}
	dst, draft := src, ""
	if p.Role != "tip" {
		offset := p.Offset
		if p.Role == "oi" {
			offset--
		}
		if offset < 0 {
			return Session{}, "", ErrNotFound
		}
		var data string
		if err = tx.QueryRow("SELECT data FROM messages WHERE session_id=? ORDER BY seq LIMIT 1 OFFSET ?", p.ID, offset).Scan(&data); err != nil {
			return Session{}, "", err
		}
		var msg provider.Message
		if json.Unmarshal([]byte(data), &msg) != nil {
			return Session{}, "", ErrNotFound
		}
		if p.Role == "user" && msg.Role == "user" {
			draft = msg.Content
		} else if p.Role != "oi" || msg.Role != "assistant" || len(msg.Calls) != 0 || fork {
			return Session{}, "", errors.New("invalid branch point")
		}
		title := "Branch · " + src.Title
		if fork {
			title = "Fork · " + src.Title
		}
		dst, err = create(tx, workspace, model, strings.TrimSpace(title))
		if err != nil {
			return Session{}, "", err
		}
		if _, err = tx.Exec("INSERT INTO messages(session_id,data) SELECT ?,data FROM messages WHERE session_id=? ORDER BY seq LIMIT ?", dst.ID, p.ID, p.Offset); err != nil {
			return Session{}, "", err
		}
		if !fork {
			_, err = tx.Exec(`INSERT INTO branches(session_id,root,parent,split)
   VALUES(?,coalesce((SELECT root FROM branches WHERE session_id=?),?),?,?)`, dst.ID, p.ID, p.ID, p.ID, p.Offset)
			if err != nil {
				return Session{}, "", err
			}
		}
	}
	if err = bind(tx, workspace, key, dst.ID); err != nil {
		return Session{}, "", err
	}
	return dst, draft, tx.Commit()
}
