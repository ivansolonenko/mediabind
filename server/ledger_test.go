package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLedgerOpenErrors(t *testing.T) {
	if _, err := OpenDB(filepath.Join(t.TempDir(), "missing")); err == nil ||
		!strings.Contains(err.Error(), "not available") || !strings.Contains(err.Error(), "volume") {
		t.Errorf("missing folder: %v", err)
	}
	if _, err := OpenDB(""); err == nil {
		t.Error("an empty folder name must fail")
	}

	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, []byte("x"), 0o644)
	if _, err := OpenDB(file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("a file instead of a folder: %v", err)
	}

	if os.Geteuid() != 0 {
		dir := t.TempDir()
		os.Chmod(dir, 0o555)
		defer os.Chmod(dir, 0o755)
		if _, err := OpenDB(dir); err == nil || !strings.Contains(err.Error(), "not writable") {
			t.Errorf("read-only folder: %v", err)
		}
	}
}

// There are no migrations: a database with another schema version is refused.
func TestLedgerSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	var v int
	if err := l.sqlDB.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != schemaVersion {
		t.Fatalf("version %d, %v", v, err)
	}
	if _, err := l.sqlDB.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	l.Close()

	_, err = OpenDB(dir)
	if err == nil || !strings.Contains(err.Error(), "schema version 99") || !strings.Contains(err.Error(), "delete the file") {
		t.Errorf("expected a clear refusal, got %v", err)
	}
}

func TestLedgerPersists(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := l.Count(); err != nil || n != 0 {
		t.Fatalf("a new ledger is empty: %d %v", n, err)
	}
	if err := l.Ping(); err != nil {
		t.Fatal(err)
	}
	want := map[string]desiredLink{"tv/a.mkv": {src: "dl/a.mkv", dest: "tv/a.mkv", owner: owner{Kind: "movie", ID: "m1"}}}
	if _, err := l.Plan(want); err != nil {
		t.Fatal(err)
	}
	if err := l.markPresent([]string{"tv/a.mkv"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	l, err = OpenDB(dir) // the data survives a restart
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	rows, err := l.All()
	if err != nil || len(rows) != 1 || rows[0].Dest != "tv/a.mkv" || rows[0].Src != "dl/a.mkv" || rows[0].State != statePresent {
		t.Fatalf("after reopening: %+v %v", rows, err)
	}
}

func TestLedgerPlan(t *testing.T) {
	l, err := OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	link := func(dest, src string) desiredLink {
		return desiredLink{src: src, dest: dest, owner: owner{Kind: "movie", ID: "m"}}
	}
	state := func() map[string]string {
		rows, err := l.All()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range rows {
			out[r.Dest+" <- "+r.Src] = r.State
		}
		return out
	}

	// New links are recorded as pending, and are fresh.
	plan, err := l.Plan(map[string]desiredLink{"a": link("a", "s1"), "b": link("b", "s2")})
	if err != nil || len(plan.remove) != 0 || !plan.pending["a"] || !plan.pending["b"] || !plan.fresh["a"] || !plan.fresh["b"] {
		t.Fatalf("new links: %+v %v", plan, err)
	}
	l.markPresent([]string{"a", "b"})

	// An unchanged link needs nothing; a missing one is marked "removing"; a new one is pending.
	plan, err = l.Plan(map[string]desiredLink{"b": link("b", "s2"), "c": link("c", "s3")})
	if err != nil || len(plan.remove) != 1 || plan.remove[0].Dest != "a" || plan.pending["b"] || !plan.pending["c"] || !plan.fresh["c"] {
		t.Fatalf("second plan: %+v %v", plan, err)
	}
	if got := state(); got["a <- s1"] != stateRemoving || got["b <- s2"] != statePresent || got["c <- s3"] != statePending {
		t.Fatalf("states: %v", got)
	}

	// Wanted again: back to pending, and not fresh (it was tracked).
	plan, err = l.Plan(map[string]desiredLink{"a": link("a", "s1"), "b": link("b", "s2"), "c": link("c", "s3")})
	if err != nil || !plan.pending["a"] || plan.fresh["a"] || len(plan.remove) != 0 {
		t.Fatalf("wanted again: %+v %v", plan, err)
	}
	if got := state(); got["a <- s1"] != statePending {
		t.Fatalf("states: %v", got)
	}

	// A changed source is pending again, and the row follows it.
	l.markPresent([]string{"a", "b", "c"})
	plan, err = l.Plan(map[string]desiredLink{"a": link("a", "other"), "b": link("b", "s2"), "c": link("c", "s3")})
	if err != nil || !plan.pending["a"] || plan.fresh["a"] || plan.pending["b"] {
		t.Fatalf("changed source: %+v %v", plan, err)
	}
	if got := state(); got["a <- other"] != statePending || len(got) != 3 {
		t.Fatalf("states: %v", got)
	}

	if err := l.forget([]string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := l.Count(); n != 0 {
		t.Errorf("forgotten links must be gone: %d", n)
	}
}

// Large changes are committed in groups, and all of them arrive.
func TestLedgerBatches(t *testing.T) {
	l, err := OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	want := map[string]desiredLink{}
	var dests []string
	for i := 0; i < ledgerBatch*2+17; i++ {
		d := "movies/m" + string(rune('a'+i%26)) + "/" + strings.Repeat("x", i%7) + string(rune('0'+i%10)) + "_" + itoa(i)
		want[d] = desiredLink{src: "dl/" + itoa(i), dest: d, owner: owner{Kind: "movie", ID: "m"}}
		dests = append(dests, d)
	}
	if _, err := l.Plan(want); err != nil {
		t.Fatal(err)
	}
	if err := l.markPresent(dests); err != nil {
		t.Fatal(err)
	}
	rows, err := l.All()
	if err != nil || len(rows) != len(dests) {
		t.Fatalf("%d rows, want %d (%v)", len(rows), len(dests), err)
	}
	for _, r := range rows {
		if r.State != statePresent {
			t.Fatalf("not marked: %+v", r)
		}
	}
	if err := l.forget(dests); err != nil {
		t.Fatal(err)
	}
	if n, _ := l.Count(); n != 0 {
		t.Errorf("%d rows left", n)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

// A database from an earlier build of this schema version, which only had the
// links table, gains the account tables and keeps its links.
func TestDatabaseGainsTablesAndKeepsLinks(t *testing.T) {
	dir := t.TempDir()
	d, err := OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Plan(map[string]desiredLink{"tv/a.mkv": {src: "dl/a.mkv", dest: "tv/a.mkv", owner: owner{Kind: "movie", ID: "m"}}}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"DROP TABLE sessions", "DROP TABLE users"} { // what the earlier build lacked
		if _, err := d.sqlDB.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	d.Close()

	d, err = OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.CreateUser("alice", "hash", time.Now()); err != nil {
		t.Errorf("the account table must exist again: %v", err)
	}
	if err := d.CreateSession("s", time.Now(), time.Now().Add(time.Hour), "", ""); err != nil {
		t.Errorf("the sessions table must exist again: %v", err)
	}
	if rows, err := d.All(); err != nil || len(rows) != 1 || rows[0].Dest != "tv/a.mkv" {
		t.Errorf("the links must survive: %+v %v", rows, err)
	}
}

// The file holds a password hash, so only its owner may read it.
func TestDatabaseFileIsPrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dbFile)
	if err := os.WriteFile(path, nil, 0o644); err != nil { // an older, more open file is tightened
		t.Fatal(err)
	}
	d, err := OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.CreateUser("alice", "hash", time.Now()) // a write, so the -wal and -shm files exist too

	for _, suffix := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(path + suffix)
		if err != nil {
			if suffix == "" {
				t.Fatal(err)
			}
			continue
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is readable by others: %v", filepath.Base(path+suffix), info.Mode().Perm())
		}
	}
}
