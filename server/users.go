package main

import (
	"database/sql"
	"errors"
	"time"
)

// There is exactly one account (the users table cannot hold a second row) and
// any number of sessions.

var errUserExists = errors.New("an account already exists")

type User struct {
	Username     string
	PasswordHash string
}

// GetUser returns the account, and whether there is one.
func (d *DB) GetUser() (User, bool, error) {
	var u User
	err := d.sqlDB.QueryRow(`SELECT username, password_hash FROM users WHERE id = 1`).Scan(&u.Username, &u.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	return u, true, nil
}

// CreateUser creates the account if there is none. The check and the insert are
// one statement, so two simultaneous signups produce one account and one
// errUserExists.
func (d *DB) CreateUser(username, passwordHash string, now time.Time) error {
	res, err := d.sqlDB.Exec(
		`INSERT INTO users (id, username, password_hash, created_at, updated_at)
		 SELECT 1, ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)`,
		username, passwordHash, now.Unix(), now.Unix())
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errUserExists
	}
	return nil
}

func (d *DB) UpdateUsername(username string, now time.Time) error {
	_, err := d.sqlDB.Exec(`UPDATE users SET username = ?, updated_at = ? WHERE id = 1`, username, now.Unix())
	return err
}

func (d *DB) UpdatePasswordHash(passwordHash string, now time.Time) error {
	_, err := d.sqlDB.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = 1`, passwordHash, now.Unix())
	return err
}

// DeleteUser removes the account and every session. The next visitor is asked to
// create an account again.
func (d *DB) DeleteUser() error {
	tx, err := d.sqlDB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM sessions`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM users`); err != nil {
		return err
	}
	return tx.Commit()
}

// sessionRow is a stored session, with the username it belongs to.
type sessionRow struct {
	Username string
	LastSeen int64
	Expires  int64
}

func (d *DB) CreateSession(tokenHash string, now, expires time.Time, ip, userAgent string) error {
	_, err := d.sqlDB.Exec(
		`INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at, ip, user_agent)
		 VALUES (?, 1, ?, ?, ?, ?, ?)`,
		tokenHash, now.Unix(), now.Unix(), expires.Unix(), ip, userAgent)
	return err
}

func (d *DB) GetSession(tokenHash string) (sessionRow, bool, error) {
	var s sessionRow
	err := d.sqlDB.QueryRow(
		`SELECT u.username, s.last_seen_at, s.expires_at
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ?`, tokenHash).Scan(&s.Username, &s.LastSeen, &s.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return sessionRow{}, false, nil
	}
	if err != nil {
		return sessionRow{}, false, err
	}
	return s, true, nil
}

func (d *DB) TouchSession(tokenHash string, now time.Time) error {
	_, err := d.sqlDB.Exec(`UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, now.Unix(), tokenHash)
	return err
}

func (d *DB) DeleteSession(tokenHash string) error {
	_, err := d.sqlDB.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// DeleteOtherSessions signs out everywhere except the given session.
func (d *DB) DeleteOtherSessions(keepTokenHash string) error {
	_, err := d.sqlDB.Exec(`DELETE FROM sessions WHERE token_hash <> ?`, keepTokenHash)
	return err
}

// PurgeSessions deletes sessions that have expired or been idle too long.
func (d *DB) PurgeSessions(now time.Time, idle time.Duration) error {
	_, err := d.sqlDB.Exec(`DELETE FROM sessions WHERE expires_at <= ? OR last_seen_at <= ?`,
		now.Unix(), now.Add(-idle).Unix())
	return err
}

// CountSessions is used by tests and by the reset command's report.
func (d *DB) CountSessions() (int, error) {
	var n int
	err := d.sqlDB.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&n)
	return n, err
}
