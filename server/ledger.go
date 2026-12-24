package main

import (
	"database/sql"
)

// The ledger is the list of symlinks MediaBind created, so it knows exactly
// what it may remove later. It is kept in the database (see db.go).
//
// Apply writes its intent first: links to remove are marked "removing", links to
// create are inserted as "pending". Only then does it touch the disk, and it
// marks links "present" (or forgets them) afterwards. A crash at any point
// leaves rows that the next Apply finishes or undoes, because every step is
// safe to repeat.

// Link states.
const (
	statePending  = "pending"  // being created: the link may or may not exist yet
	statePresent  = "present"  // created by us
	stateRemoving = "removing" // no longer wanted: the link may still exist
)

// Updates are committed in groups of this size, not one by one.
const ledgerBatch = 200

// owner says which movie, or which season of which show, a link belongs to.
type owner struct {
	Kind   string // "movie" or "show"
	ID     string // the movie's or show's id
	Season *int   // shows only
}

// seasonArg is the SQL value of a season: NULL for movies.
func seasonArg(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func sameSeason(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// ledgerRow is one tracked link. Dest and Src are relative to the data root.
type ledgerRow struct {
	Dest, Src string
	State     string
	OwnerKind string
	OwnerID   string
	Season    *int
}

type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// readRows reads every row. It finishes before returning, so nothing is left
// holding the only connection.
func readRows(q querier) ([]ledgerRow, error) {
	rows, err := q.Query(`SELECT dest, src, state, owner_kind, owner_id, season FROM links ORDER BY dest`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ledgerRow
	for rows.Next() {
		var r ledgerRow
		if err := rows.Scan(&r.Dest, &r.Src, &r.State, &r.OwnerKind, &r.OwnerID, &r.Season); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// All returns every tracked link, ordered by destination.
func (d *DB) All() ([]ledgerRow, error) { return readRows(d.sqlDB) }

// Count returns how many links are tracked.
func (d *DB) Count() (int, error) {
	var n int
	err := d.sqlDB.QueryRow(`SELECT COUNT(*) FROM links`).Scan(&n)
	return n, err
}

// syncPlan is the outcome of the intent step.
type syncPlan struct {
	remove  []ledgerRow     // tracked links that are no longer wanted; now marked "removing"
	pending map[string]bool // wanted links that are not "present" yet
	fresh   map[string]bool // wanted links that were not tracked at all before
}

// Plan records the intent of an Apply in one transaction, before the disk is
// touched: tracked links that are no longer wanted are marked "removing", and
// wanted links that are new, changed, or unfinished from an earlier run are
// marked "pending". If this fails nothing has happened yet.
func (d *DB) Plan(want map[string]desiredLink) (syncPlan, error) {
	plan := syncPlan{pending: map[string]bool{}, fresh: map[string]bool{}}
	tx, err := d.sqlDB.Begin()
	if err != nil {
		return plan, err
	}
	defer tx.Rollback() // does nothing after a commit

	rows, err := readRows(tx)
	if err != nil {
		return plan, err
	}
	have := make(map[string]ledgerRow, len(rows))
	for _, r := range rows {
		have[r.Dest] = r
	}

	for _, r := range rows {
		if _, wanted := want[r.Dest]; wanted {
			continue
		}
		if r.State != stateRemoving {
			if _, err := tx.Exec(`UPDATE links SET state = ? WHERE dest = ?`, stateRemoving, r.Dest); err != nil {
				return plan, err
			}
		}
		plan.remove = append(plan.remove, r)
	}

	for dest, w := range want {
		r, tracked := have[dest]
		switch {
		case !tracked:
			if _, err := tx.Exec(
				`INSERT INTO links (dest, src, state, owner_kind, owner_id, season) VALUES (?, ?, ?, ?, ?, ?)`,
				dest, w.src, statePending, w.owner.Kind, w.owner.ID, seasonArg(w.owner.Season)); err != nil {
				return plan, err
			}
			plan.pending[dest] = true
			plan.fresh[dest] = true
		case r.Src != w.src || r.OwnerKind != w.owner.Kind || r.OwnerID != w.owner.ID || !sameSeason(r.Season, w.owner.Season):
			if _, err := tx.Exec(
				`UPDATE links SET src = ?, state = ?, owner_kind = ?, owner_id = ?, season = ? WHERE dest = ?`,
				w.src, statePending, w.owner.Kind, w.owner.ID, seasonArg(w.owner.Season), dest); err != nil {
				return plan, err
			}
			plan.pending[dest] = true
		case r.State != statePresent:
			// "pending": an earlier run did not finish. "removing": wanted again.
			if r.State == stateRemoving {
				if _, err := tx.Exec(`UPDATE links SET state = ? WHERE dest = ?`, statePending, dest); err != nil {
					return plan, err
				}
			}
			plan.pending[dest] = true
		}
	}
	return plan, tx.Commit()
}

// restore puts rows back as they were before Plan.
func (d *DB) restore(rows []ledgerRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := d.sqlDB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rows {
		if _, err := tx.Exec(
			`UPDATE links SET src = ?, state = ?, owner_kind = ?, owner_id = ?, season = ? WHERE dest = ?`,
			r.Src, r.State, r.OwnerKind, r.OwnerID, seasonArg(r.Season), r.Dest); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// markPresent records that the links exist.
func (d *DB) markPresent(dests []string) error {
	return d.batch(`UPDATE links SET state = 'present' WHERE dest = ?`, dests)
}

// forget drops links from the ledger.
func (d *DB) forget(dests []string) error {
	return d.batch(`DELETE FROM links WHERE dest = ?`, dests)
}

func (d *DB) batch(stmt string, dests []string) error {
	for len(dests) > 0 {
		n := min(ledgerBatch, len(dests))
		if err := d.exec(stmt, dests[:n]); err != nil {
			return err
		}
		dests = dests[n:]
	}
	return nil
}

func (d *DB) exec(stmt string, dests []string) error {
	tx, err := d.sqlDB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	prep, err := tx.Prepare(stmt)
	if err != nil {
		return err
	}
	defer prep.Close()
	for _, d := range dests {
		if _, err := prep.Exec(d); err != nil {
			return err
		}
	}
	return tx.Commit()
}
