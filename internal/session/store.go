// Package session persists conversation history and terminal bindings in SQLite.
package session

import (
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lakkiy/oi/internal/provider"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

var (
	ErrNotFound = errors.New("no matching session in this workspace")
	ErrBusy     = errors.New("session already in use")
)

type Session struct {
	ID, Workspace, Title, Model string
	Updated                     time.Time
	Input, Cached, Output       int
	ContextInput                int // Last request, including cached tokens. Zero when unknown.
}

type Store struct {
	db          *sql.DB
	lockDir     string
	memoryLocks sync.Map
}

func Open(path string) (*Store, error) {
	var lockDir string
	if path != ":memory:" {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if err = os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
			return nil, err
		}
		// SQLite inherits the main database's mode for its WAL and journal.
		f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		if err = f.Close(); err != nil {
			return nil, err
		}
		lockDir = abs + ".locks"
		p := filepath.ToSlash(abs)
		if p[0] != '/' {
			p = "/" + p
		}
		path = (&url.URL{Scheme: "file", Path: p}).String()
	}
	// BEGIN IMMEDIATE serializes concurrent first bindings before either
	// transaction has selected a conversation. Never span network I/O here.
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA journal_mode=WAL; BEGIN IMMEDIATE;\n" + schema + "COMMIT;"); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, lockDir: lockDir}, nil
}

func (s *Store) Close() error { return s.db.Close() }

const columns = `id, workspace, title, model, updated, input, cached, output,
    coalesce((SELECT last_input FROM session_context WHERE session_id=sessions.id), 0)`

type scanner interface{ Scan(...any) error }

func read(row scanner) (Session, error) {
	var v Session
	var nanos int64
	err := row.Scan(&v.ID, &v.Workspace, &v.Title, &v.Model, &nanos, &v.Input, &v.Cached, &v.Output, &v.ContextInput)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	v.Updated = time.Unix(0, nanos)
	return v, err
}

const recent = "SELECT " + columns + " FROM sessions WHERE workspace=? ORDER BY updated DESC,rowid DESC LIMIT ?"

func (s *Store) List(workspace string, limit int) ([]Session, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(recent, workspace, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []Session
	for rows.Next() {
		v, err := read(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, v)
	}
	return sessions, rows.Err()
}

func (s *Store) Latest(workspace string) (Session, error) {
	return read(s.db.QueryRow(recent, workspace, 1))
}

func (s *Store) Get(workspace, id string) (Session, error) {
	if id == "" {
		return Session{}, ErrNotFound
	}
	rows, err := s.db.Query("SELECT "+columns+" FROM sessions WHERE workspace=? AND instr(id,?)=1 LIMIT 2", workspace, id)
	if err != nil {
		return Session{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Session{}, err
		}
		return Session{}, ErrNotFound
	}
	v, err := read(rows)
	if err != nil {
		return Session{}, err
	}
	if rows.Next() {
		return Session{}, errors.New("ambiguous session ID, use a longer prefix")
	}
	return v, rows.Err()
}

type conn interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}

func bound(db conn, workspace, key string) (Session, error) {
	const query = "SELECT " + columns + " FROM sessions WHERE id=" +
		"(SELECT session_id FROM bindings WHERE workspace=? AND terminal_id=?)"
	return read(db.QueryRow(query, workspace, key))
}

func (s *Store) Bound(workspace, terminalID string) (Session, error) {
	return bound(s.db, workspace, terminalID)
}

func bind(db conn, workspace, key, id string) error {
	if key == "" {
		return nil
	}
	_, err := db.Exec(`INSERT INTO bindings (workspace,terminal_id,session_id) VALUES (?,?,?)
		ON CONFLICT(workspace,terminal_id) DO UPDATE SET session_id=excluded.session_id`, workspace, key, id)
	return err
}

func (s *Store) Bind(workspace, terminalID, id string) error {
	return bind(s.db, workspace, terminalID, id)
}

func create(db conn, workspace, model, title string) (Session, error) {
	var b [16]byte
	rand.Read(b[:])
	v := Session{ID: hex.EncodeToString(b[:]), Workspace: workspace, Title: title, Model: model, Updated: time.Now()}
	_, err := db.Exec("INSERT INTO sessions (id,workspace,model,title,updated) VALUES (?,?,?,?,?)",
		v.ID, v.Workspace, v.Model, v.Title, v.Updated.UnixNano())
	return v, err
}

func (s *Store) Create(workspace, model, title string) (Session, error) {
	return create(s.db, workspace, model, title)
}

func (s *Store) GetOrCreateBound(workspace, terminalID, model, title string) (Session, error) {
	if terminalID == "" {
		return s.Create(workspace, model, title)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	v, err := bound(tx, workspace, terminalID)
	if !errors.Is(err, ErrNotFound) {
		return v, err
	}
	v, err = create(tx, workspace, model, title)
	if err != nil {
		return Session{}, err
	}
	if err = bind(tx, workspace, terminalID, v.ID); err != nil {
		return Session{}, err
	}
	return v, tx.Commit()
}

// Position distinguishes two paths with the same number of messages.
// Revision changes on navigation, not on ordinary appends.
func (s *Store) Position(id string) (depth, revision int, err error) {
	err = s.db.QueryRow(`SELECT coalesce(l.depth,0),h.revision FROM session_heads h
	 LEFT JOIN message_links l ON l.seq=h.leaf WHERE h.session_id=?`, id).Scan(&depth, &revision)
	return
}

func (s *Store) Count(id string) (int, error) {
	count, _, err := s.Position(id)
	return count, err
}

func (s *Store) History(id string) ([]provider.Message, error) {
	return s.HistoryFrom(id, 0)
}

// HistoryFrom reads messages from a zero-based offset. A negative offset
// selects the last -offset messages for the interactive history view.
func (s *Store) HistoryFrom(id string, offset int) ([]provider.Message, error) {
	// Walk backwards only as far as needed. Sort ids before reading data
	// so a short tail does not materialize old tool output.
	rows, err := s.db.Query(`WITH RECURSIVE path(seq,remaining) AS (
	 SELECT h.leaf,CASE WHEN ?1<0 THEN -?1 ELSE l.depth-?1 END
	 FROM session_heads h JOIN message_links l ON l.seq=h.leaf WHERE h.session_id=?2
	 UNION ALL
	 SELECT l.parent,p.remaining-1 FROM path p JOIN message_links l ON l.seq=p.seq
	 WHERE p.remaining>1 AND l.parent>0
	)
	SELECT data FROM messages WHERE seq IN (SELECT seq FROM path WHERE remaining>0)
	AND session_id=?2 ORDER BY seq`, offset, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var history []provider.Message
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var msg provider.Message
		if err := json.Unmarshal(data, &msg); err != nil {
			return nil, err
		}
		history = append(history, msg)
	}
	return history, rows.Err()
}

// Append keeps a tool call and its replies in the same commit as usage counters.
func (s *Store) Append(id, model string, messages []provider.Message, usage provider.Usage) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var title string
	for _, msg := range messages {
		if msg.Role == "user" {
			first, _, _ := strings.Cut(strings.TrimSpace(msg.Content), "\n")
			runes := []rune(strings.TrimSpace(first[:min(len(first), 80*4)]))
			title = string(runes[:min(80, len(runes))])
			break
		}
	}
	res, err := tx.Exec(`UPDATE sessions SET model=?,updated=?,input=input+?,cached=cached+?,output=output+?,
		title=CASE WHEN title='' THEN ? ELSE title END WHERE id=?`,
		model, time.Now().UnixNano(), usage.Input, usage.Cached, usage.Output, title, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	_, err = tx.Exec(`INSERT INTO session_context (session_id, last_input) VALUES (?,?)
        ON CONFLICT(session_id) DO UPDATE SET last_input=excluded.last_input`, id, usage.Input)
	if err != nil {
		return err
	}
	for _, msg := range messages {
		data, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO messages(session_id,data) VALUES(?,?)", id, string(data)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Lock covers a complete run without keeping a SQLite write transaction open.
// Keep lock files in place to avoid inode races. The OS releases the lock on exit.
func (s *Store) Lock(id string) (func(), error) {
	if len(id) != 32 {
		return nil, ErrNotFound
	}
	if _, err := hex.DecodeString(id); err != nil {
		return nil, ErrNotFound
	}
	if s.lockDir == "" {
		if _, busy := s.memoryLocks.LoadOrStore(id, true); busy {
			return nil, ErrBusy
		}
		return sync.OnceFunc(func() { s.memoryLocks.Delete(id) }), nil
	}
	if err := os.MkdirAll(s.lockDir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.lockDir, id), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return sync.OnceFunc(func() { f.Close() }), nil
}

// ClaimUpdate reserves a channel delivery before any side effects. Retries
// after a crash will not execute the same tool command twice.
func (s *Store) ClaimUpdate(source string, id int64) (bool, error) {
	const query = "INSERT INTO processed_updates(source,update_id) VALUES (?,?) ON CONFLICT DO NOTHING"
	result, err := s.db.Exec(query, source, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
