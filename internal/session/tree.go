package session

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lakkiy/oi/internal/provider"
)

type Point struct {
	ID, Role, Text  string
	Seq, Parent     int64
	Active, Current bool
}

// Tree reads short previews only. A group of tool calls is selectable
// just after its final result, never halfway through the group.
func (s *Store) Tree(workspace, id string, fork bool) ([]Point, error) {
	ss, err := s.Get(workspace, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT m.seq,l.parent,h.leaf,
	 m.data->>'$.role',substr(m.data->>'$.content',1,180),
	 coalesce(json_array_length(m.data,'$.calls'),0),
	 substr(m.data->>'$.calls[0].arguments',1,2048)
	 FROM messages m JOIN message_links l ON m.seq=l.seq
	 JOIN session_heads h ON h.session_id=m.session_id
	 WHERE m.session_id=? ORDER BY m.seq`, ss.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var points []Point
	var leaf int64
	var group Point
	pending := 0
	for rows.Next() {
		p := Point{ID: ss.ID}
		var calls int
		var args sql.NullString
		if err = rows.Scan(&p.Seq, &p.Parent, &leaf, &p.Role, &p.Text, &calls, &args); err != nil {
			return nil, err
		}
		switch {
		case calls > 0:
			group = p
			group.Role = "tool"
			var cmd struct{ Command string }
			if json.Unmarshal([]byte(args.String), &cmd) == nil && cmd.Command != "" {
				group.Text = cmd.Command
			}
			pending = calls
			continue
		case p.Role == "tool":
			if pending > 0 {
				pending--
				if pending > 0 {
					continue
				}
				group.Seq = p.Seq
				p = group
			}
		}
		points = append(points, p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	active := leaf
	for i := len(points) - 1; i >= 0; i-- {
		p := &points[i]
		p.Current = p.Seq == leaf
		if p.Seq == active {
			p.Active = true
			active = p.Parent
		}
	}
	if fork {
		users := points[:0]
		for _, p := range points {
			if p.Role == "user" {
				users = append(users, p)
			}
		}
		return users, nil
	}
	return points, nil
}

// Navigate moves the cursor without copying a message or changing the
// terminal binding. Only an explicit fork owns another session.
func (s *Store) Navigate(workspace, key, model string, p Point, fork bool) (Session, string, error) {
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
	var data string
	var parent, leaf int64
	err = tx.QueryRow(`SELECT m.data,l.parent,h.leaf FROM messages m
	JOIN message_links l ON l.seq=m.seq JOIN session_heads h ON h.session_id=m.session_id
	WHERE m.session_id=? AND m.seq=?`, p.ID, p.Seq).Scan(&data, &parent, &leaf)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, "", ErrNotFound
	}
	if err != nil {
		return Session{}, "", err
	}
	var msg provider.Message
	if err = json.Unmarshal([]byte(data), &msg); err != nil {
		return Session{}, "", err
	}
	target, draft := p.Seq, ""
	if msg.Role != p.Role || len(msg.Calls) > 0 || fork && msg.Role != "user" {
		return Session{}, "", errors.New("invalid tree selection")
	}
	switch msg.Role {
	case "user":
		target, draft = parent, msg.Content
	case "assistant":
	case "tool":
		var more bool
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM messages m JOIN message_links l ON l.seq=m.seq
		WHERE m.session_id=? AND l.parent=? AND m.data->>'$.role'='tool')`, p.ID, p.Seq).Scan(&more)
		if err != nil {
			return Session{}, "", err
		}
		if more {
			return Session{}, "", errors.New("incomplete tool group")
		}
	default:
		return Session{}, "", ErrNotFound
	}
	if fork {
		dst, err := create(tx, workspace, model, strings.TrimSpace("Fork · "+src.Title))
		if err != nil {
			return Session{}, "", err
		}
		_, err = tx.Exec(`WITH RECURSIVE path(seq) AS (
		 SELECT ? UNION ALL SELECT parent FROM message_links JOIN path USING(seq) WHERE parent>0
		)
		INSERT INTO messages(session_id,data) SELECT ?,data FROM messages
		WHERE session_id=? AND seq IN path ORDER BY seq`, target, dst.ID, p.ID)
		if err != nil {
			return Session{}, "", err
		}
		if err = bind(tx, workspace, key, dst.ID); err != nil {
			return Session{}, "", err
		}
		return dst, draft, tx.Commit()
	}
	if target != leaf {
		if _, err = tx.Exec("UPDATE session_heads SET leaf=?,revision=revision+1 WHERE session_id=?", target, p.ID); err != nil {
			return Session{}, "", err
		}
		if _, err = tx.Exec(`INSERT INTO session_context(session_id,last_input)
		 VALUES(?,coalesce((SELECT last_input FROM message_links WHERE seq=?),0))
		 ON CONFLICT(session_id) DO UPDATE SET last_input=excluded.last_input`, p.ID, target); err != nil {
			return Session{}, "", err
		}
		if _, err = tx.Exec("UPDATE sessions SET updated=? WHERE id=?", time.Now().UnixNano(), p.ID); err != nil {
			return Session{}, "", err
		}
		src, err = read(tx.QueryRow("SELECT "+columns+" FROM sessions WHERE id=?", p.ID))
		if err != nil {
			return Session{}, "", err
		}
	}
	return src, draft, tx.Commit()
}
