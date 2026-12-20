CREATE TABLE IF NOT EXISTS sessions (
    id        TEXT PRIMARY KEY,
    workspace TEXT NOT NULL,
    title     TEXT NOT NULL,
    model     TEXT NOT NULL,
    updated   INTEGER NOT NULL,
    input     INTEGER NOT NULL DEFAULT 0,
    cached    INTEGER NOT NULL DEFAULT 0,
    output    INTEGER NOT NULL DEFAULT 0,
    UNIQUE (workspace, id)
);

CREATE INDEX IF NOT EXISTS recent ON sessions (workspace, updated DESC);

CREATE TABLE IF NOT EXISTS session_context (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    last_input INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS messages (
    seq        INTEGER PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    data       TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS history ON messages (session_id, seq);

CREATE TABLE IF NOT EXISTS bindings (
    workspace   TEXT NOT NULL,
    terminal_id TEXT NOT NULL,
    session_id  TEXT NOT NULL,
    PRIMARY KEY (workspace, terminal_id),
    FOREIGN KEY (workspace, session_id) REFERENCES sessions(workspace, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS processed_updates (
    source TEXT NOT NULL,
    update_id INTEGER NOT NULL,
    PRIMARY KEY (source, update_id)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS goals (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    objective TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active','paused','done'))
) WITHOUT ROWID;

-- Message ids are immutable. Zero is the position before the first prompt.
CREATE TABLE IF NOT EXISTS message_links (
    seq INTEGER PRIMARY KEY REFERENCES messages(seq) ON DELETE CASCADE,
    parent INTEGER NOT NULL CHECK (parent >= 0 AND parent < seq),
    depth INTEGER NOT NULL,
    last_input INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS session_heads (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    leaf INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;

-- Backfill each pre-tree session once, keeping its id and message data.
INSERT INTO message_links(seq,parent,depth)
SELECT seq,lag(seq,1,0) OVER path,row_number() OVER path
FROM messages WHERE session_id IN (
    SELECT id FROM sessions EXCEPT SELECT session_id FROM session_heads
)
WINDOW path AS (PARTITION BY session_id ORDER BY seq);

INSERT INTO session_heads(session_id,leaf)
SELECT id,coalesce((SELECT max(seq) FROM messages WHERE session_id=id),0)
FROM sessions WHERE id NOT IN (SELECT session_id FROM session_heads);

CREATE TRIGGER IF NOT EXISTS init_head AFTER INSERT ON sessions
BEGIN
    INSERT INTO session_heads(session_id) VALUES(NEW.id);
END;

-- Both a normal turn and a fork insert messages in conversation order.
CREATE TRIGGER IF NOT EXISTS advance_head AFTER INSERT ON messages
BEGIN
    INSERT INTO message_links(seq,parent,depth,last_input)
    SELECT NEW.seq,h.leaf,coalesce(l.depth,0)+1,coalesce(c.last_input,0)
    FROM session_heads h LEFT JOIN message_links l ON l.seq=h.leaf
    LEFT JOIN session_context c ON c.session_id=h.session_id
    WHERE h.session_id=NEW.session_id;
    UPDATE session_heads SET leaf=NEW.seq WHERE session_id=NEW.session_id;
END;
