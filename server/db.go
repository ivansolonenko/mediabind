package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pure Go SQLite driver; registers "sqlite"
)

// MediaBind keeps its state that is not configuration in one SQLite database,
// mediabind.db, on a volume of its own, away from the media directory, which
// can be a network mount:
//
//   - the ledger of symlinks it created (ledger.go)
//   - the account and its sessions (users.go)
//
// The file holds a password hash, so it is created readable by its owner only.
const (
	defaultDBDir = "/var/lib/mediabind"
	dbFile       = "mediabind.db"
	// schemaVersion is stored in PRAGMA user_version. There are no migrations:
	// the tables are created if they are missing, and a database with a higher
	// version is refused.
	schemaVersion = 1
)

const createLinks = `
CREATE TABLE IF NOT EXISTS links (
	dest       TEXT PRIMARY KEY,
	src        TEXT NOT NULL,
	state      TEXT NOT NULL CHECK (state IN ('pending', 'present', 'removing')),
	owner_kind TEXT NOT NULL,
	owner_id   TEXT NOT NULL,
	season     INTEGER
)`

const createLinksOwnerIndex = `CREATE INDEX IF NOT EXISTS links_owner ON links (owner_kind, owner_id)`

// users holds the one account; the CHECK makes a second one impossible.
const createUsers = `
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY CHECK (id = 1),
	username      TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	created_at    INTEGER NOT NULL,
	updated_at    INTEGER NOT NULL
)`

// sessions holds the SHA-256 of each session cookie, never the cookie itself.
const createSessions = `
CREATE TABLE IF NOT EXISTS sessions (
	token_hash   TEXT PRIMARY KEY,
	user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	created_at   INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL,
	expires_at   INTEGER NOT NULL,
	ip           TEXT,
	user_agent   TEXT
)`

const createSessionsExpiry = `CREATE INDEX IF NOT EXISTS sessions_expires ON sessions (expires_at)`

var schema = []string{createLinks, createLinksOwnerIndex, createUsers, createSessions, createSessionsExpiry}

type DB struct {
	sqlDB *sql.DB
	path  string
}

// OpenDB opens, and when it is new creates, the database in dir. It fails with
// a message that says what is wrong when the folder is not there or not
// writable, so a missing volume is never papered over.
func OpenDB(dir string) (*DB, error) {
	if dir == "" {
		return nil, errors.New("the database folder (DB_DIR) is empty")
	}
	st, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("database folder %s is not available: %w (is the database volume mounted?)", dir, err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("database folder %s is not a directory", dir)
	}
	path := filepath.Join(dir, dbFile)

	// Create the file ourselves, readable by its owner only. SQLite gives its
	// -wal and -shm files the mode of the main file, so none of them is ever
	// readable by others. An older file that is more open is tightened.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("database folder %s is not writable: %w (check the volume's ownership)", dir, err)
	}
	f.Close()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info, err := os.Stat(path + suffix); err == nil && info.Mode().Perm()&0o077 != 0 {
			os.Chmod(path+suffix, 0o600)
		}
	}

	q := url.Values{}
	for _, p := range []string{
		"busy_timeout(5000)",
		"journal_mode(WAL)",
		"synchronous(NORMAL)", // WAL: a power loss can lose the last commits but never corrupts
		"foreign_keys(1)",
		"temp_store(MEMORY)", // the root filesystem is read-only
	} {
		q.Add("_pragma", p)
	}
	sqlDB, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// One connection: there is a single writer, and the settings above apply to it.
	// Nothing may hold a transaction or an open result while it waits for another query.
	sqlDB.SetMaxOpenConns(1)

	d := &DB{sqlDB: sqlDB, path: path}
	if err := d.init(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return d, nil
}

// init creates the tables that are missing and records the schema version. A
// database from an earlier build of this version simply gains the new tables.
func (d *DB) init() error {
	ctx := context.Background()
	var version int
	if err := d.sqlDB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("cannot read %s: %w", d.path, err)
	}
	if version > schemaVersion {
		return fmt.Errorf("%s has schema version %d but this version of MediaBind expects %d; "+
			"delete the file to start over (the account and the record of the links are then lost)",
			d.path, version, schemaVersion)
	}
	for _, stmt := range schema {
		if _, err := d.sqlDB.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("creating the schema in %s: %w", d.path, err)
		}
	}
	if version != schemaVersion {
		if _, err := d.sqlDB.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			return fmt.Errorf("creating the schema in %s: %w", d.path, err)
		}
	}
	return nil
}

// Close checkpoints the write-ahead log, so the database is one self-contained
// file afterwards, which makes a backup of a stopped service safe.
func (d *DB) Close() error {
	d.sqlDB.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	return d.sqlDB.Close()
}

// Ping checks that the database answers.
func (d *DB) Ping() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return d.sqlDB.PingContext(ctx)
}
