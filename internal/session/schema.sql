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

CREATE TABLE IF NOT EXISTS branches (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    root TEXT NOT NULL REFERENCES sessions(id),
    parent TEXT NOT NULL REFERENCES sessions(id),
    split INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS branch_root ON branches(root);
