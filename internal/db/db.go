// Package db opens the portal's SQLite database.
package db

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // registers the driver
)

// Times are Unix seconds.
const schema = `
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY,
	name          TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	role          TEXT NOT NULL CHECK (role IN ('viewer', 'operator', 'admin')),
	boxes         TEXT,                        -- JSON list; NULL: every Box
	disabled      INTEGER NOT NULL DEFAULT 0,
	must_change   INTEGER NOT NULL DEFAULT 0,  -- the password, at the next sign-in
	created_at    INTEGER NOT NULL,
	CHECK (role <> 'admin' OR boxes IS NULL)
) STRICT;

CREATE TABLE IF NOT EXISTS sessions (
	id            TEXT PRIMARY KEY,
	user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	refresh_hash  TEXT NOT NULL,
	previous_hash TEXT NOT NULL DEFAULT '',
	rotated_at    INTEGER NOT NULL,
	expires_at    INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS sessions_user ON sessions (user_id);

CREATE TABLE IF NOT EXISTS activity (
	id     INTEGER PRIMARY KEY,
	at     INTEGER NOT NULL,
	user   TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT NOT NULL,
	result TEXT NOT NULL,
	source TEXT NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS activity_at ON activity (at);

-- Changes of the cluster that a user made, by the operation that rolls each out.
CREATE TABLE IF NOT EXISTS operations (
	id       TEXT PRIMARY KEY,
	at       INTEGER NOT NULL,
	user     TEXT NOT NULL,
	action   TEXT NOT NULL,
	target   TEXT NOT NULL,
	change   TEXT NOT NULL,
	source   TEXT NOT NULL,
	finished INTEGER NOT NULL DEFAULT 0  -- its result is in activity
) STRICT;
CREATE INDEX IF NOT EXISTS operations_at ON operations (at);

CREATE TABLE IF NOT EXISTS settings (
	name  TEXT PRIMARY KEY,
	value TEXT NOT NULL  -- JSON
) STRICT;

-- Problems that go on now.
CREATE TABLE IF NOT EXISTS alerts (
	id         TEXT PRIMARY KEY,
	kind       TEXT NOT NULL,
	target     TEXT NOT NULL,
	detail     TEXT NOT NULL,
	started_at INTEGER NOT NULL,
	UNIQUE (kind, target)
) STRICT;

-- Messages about alerts that were not delivered yet, oldest first.
CREATE TABLE IF NOT EXISTS messages (
	id      INTEGER PRIMARY KEY,
	at      INTEGER NOT NULL,
	channel TEXT NOT NULL,
	message TEXT NOT NULL  -- JSON
) STRICT;
`

// Open opens the database in dir, creating both when they are missing.
func Open(dir string) (*sql.DB, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(dir) // the database's URI needs an absolute path
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "portal.db")
	// Created here so that only its owner can read it.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)"}}.Encode()}
	d, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(1) // SQLite has one writer; queue here instead of failing
	if _, err := d.Exec(schema); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}
