package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func str(s string) *string { return &s }

func TestLinkPathFor(t *testing.T) {
	sh := validShow()
	sh.Title = "The Show"
	g := fileGroup{Link: "src.mkv", Episodes: []epRef{{Num: 1, Title: "Pilot"}}}
	got, _, err := linkPathFor(sh, Season{ID: 1}, g, defaultFormats(), 255)
	if err != nil {
		t.Fatal(err)
	}
	want := "tv/The Show (2010)/Season 01/The Show - S01E01 - Pilot.mkv"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSyncCreatesAndDropsLinks(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "downloads", "S1")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newApp(t, root, Limits{})

	sh := validShow(Season{
		ID: 1, LinkPaths: []string{"downloads/S1"},
		Episodes: []Episode{{Enabled: true, Title: str("Pilot"), Link: str("a.mkv")}},
	})
	doc := Doc{Shows: []Show{sh}, Formats: defaultFormats()}

	links, rep := syncDoc(t, a, doc)
	if rep.Created != 1 || len(rep.Errors) != 0 || len(links) != 1 {
		t.Fatalf("create: %+v links=%v", rep, links)
	}
	dest := filepath.Join(root, "tv", "Show (2010)", "Season 01", "Show - S01E01 - Pilot.mkv")
	target, err := os.Readlink(dest)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("..", "..", "..", "downloads", "S1", "a.mkv"); target != want {
		t.Errorf("symlink target = %q, want %q", target, want)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Errorf("symlink does not resolve: %v", err)
	}

	// Applying the same state again changes nothing.
	links, rep = syncDoc(t, a, doc)
	if rep.Created != 0 || rep.Kept != 1 || len(links) != 1 {
		t.Fatalf("idempotent: %+v", rep)
	}

	// Disabling the episode drops the link and the folders created for it.
	doc.Shows[0].Seasons[0].Episodes[0].Enabled = false
	links, rep = syncDoc(t, a, doc)
	if rep.Removed != 1 || len(links) != 0 {
		t.Fatalf("drop: %+v", rep)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Errorf("link still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "tv", "Show (2010)")); !os.IsNotExist(err) {
		t.Errorf("show folder was not pruned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "tv")); err != nil {
		t.Errorf("show path must be kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(src, "a.mkv")); err != nil {
		t.Errorf("source file must never be touched: %v", err)
	}
}

func TestSyncDoesNotTouchRealFiles(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "downloads"), 0o755)
	os.WriteFile(filepath.Join(root, "downloads", "a.mkv"), []byte("x"), 0o644)
	dir := filepath.Join(root, "tv", "Show (2010)", "Season 01")
	os.MkdirAll(dir, 0o755)
	real := filepath.Join(dir, "Show - S01E01 - Pilot.mkv")
	os.WriteFile(real, []byte("keep"), 0o644)

	a := newApp(t, root, Limits{})
	sh := validShow(Season{
		ID: 1, LinkPaths: []string{"downloads"},
		Episodes: []Episode{{Enabled: true, Title: str("Pilot"), Link: str("a.mkv")}},
	})
	_, rep := syncDoc(t, a, Doc{Shows: []Show{sh}, Formats: defaultFormats()})
	if rep.Created != 0 || len(rep.Errors) != 1 {
		t.Fatalf("expected one error and no links: %+v", rep)
	}
	if b, _ := os.ReadFile(real); string(b) != "keep" {
		t.Error("real file was modified")
	}
}

func TestSyncMultiEpisodeFile(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "downloads", "S1"), 0o755)
	os.WriteFile(filepath.Join(root, "downloads", "S1", "ab.mkv"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "downloads", "S1", "c.mkv"), []byte("x"), 0o644)
	a := newApp(t, root, Limits{})

	sh := validShow(Season{
		ID: 1, LinkPaths: []string{"downloads/S1"},
		Episodes: []Episode{
			{Enabled: true, Title: str("Pilot"), Link: str("ab.mkv")},
			{Enabled: true, Title: str("Second"), Link: str("ab.mkv")},
			{Enabled: true, Title: str("Third"), Link: str("c.mkv")},
		},
	})
	links, rep := syncDoc(t, a, Doc{Shows: []Show{sh}, Formats: defaultFormats()})
	if rep.Created != 2 || len(rep.Errors) != 0 || len(links) != 2 {
		t.Fatalf("expected two links: %+v", rep)
	}
	dir := filepath.Join(root, "tv", "Show (2010)", "Season 01")
	for _, name := range []string{
		"Show - S01E01-E02 - Pilot + Second.mkv",
		"Show - S01E03 - Third.mkv",
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %q: %v", name, err)
		}
	}
}

func TestMovieLinkPathFor(t *testing.T) {
	got, _, err := movieLinkPathFor(validMovie(), defaultFormats(), 255)
	if err != nil {
		t.Fatal(err)
	}
	want := "movies/Movie (2010)/Movie (2010) WEBDL-1080p.mkv"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	m := validMovie()
	m.MovieID = [2]string{"TmdbId", "42"}
	f := defaultFormats()
	f.Movie.Folder = "{Movie Title} ({Release Year}) [{externalid}]"
	got, _, err = movieLinkPathFor(m, f, 255)
	if err != nil || got != "movies/Movie (2010) [tmdbid-42]/Movie (2010) WEBDL-1080p.mkv" {
		t.Errorf("with an id: got %q, %v", got, err)
	}
}

func TestSyncMovie(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "downloads", "m"), 0o755)
	os.WriteFile(filepath.Join(root, "downloads", "m", "movie.mkv"), []byte("x"), 0o644)
	a := newApp(t, root, Limits{})

	doc := Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()}
	links, rep := syncDoc(t, a, doc)
	if rep.Created != 1 || len(rep.Errors) != 0 || len(links) != 1 {
		t.Fatalf("create: %+v", rep)
	}
	dest := filepath.Join(root, "movies", "Movie (2010)", "Movie (2010) WEBDL-1080p.mkv")
	target, err := os.Readlink(dest)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("..", "..", "downloads", "m", "movie.mkv"); target != want {
		t.Errorf("symlink target = %q, want %q", target, want)
	}

	// Disabling drops the link and the movie folder, but never the library path.
	doc.Movies[0].Enabled = false
	links, rep = syncDoc(t, a, doc)
	if rep.Removed != 1 || len(links) != 0 {
		t.Fatalf("drop: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(root, "movies", "Movie (2010)")); !os.IsNotExist(err) {
		t.Errorf("movie folder was not pruned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "movies")); err != nil {
		t.Errorf("movie path must be kept: %v", err)
	}
}

func TestSyncMovieNamesMustBeUnique(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "downloads", "m"), 0o755)
	os.WriteFile(filepath.Join(root, "downloads", "m", "movie.mkv"), []byte("x"), 0o644)
	a := newApp(t, root, Limits{})

	other := validMovie()
	other.ID = "m2"
	_, rep := syncDoc(t, a, Doc{Movies: []Movie{validMovie(), other}, Formats: defaultFormats()})
	if rep.Created != 1 || len(rep.Errors) != 1 {
		t.Fatalf("expected one link and one error: %+v", rep)
	}
}

func TestPruneDepth(t *testing.T) {
	shows := []Show{{Path: "tv"}, {Path: "media"}}
	cases := []struct {
		dest string
		want int
	}{
		{"tv/Show (2010)/Season 01/ep.mkv", 2}, // show link: season and show folders
		{"media/Show/Season 01/ep.mkv", 2},
		{"movies/Movie/movie.mkv", 1},     // movie link: movie folder only
		{"media/Movie/movie.mkv", 1},      // movie under a path that shows also use
		{"tv/Gone/Season 01/ep.mkv", 2},   // still recognised through another show's path
		{"old/Gone/Season 01/ep.mkv", 1},  // unknown path: only the immediate folder
	}
	for _, tc := range cases {
		if got := pruneDepth(tc.dest, shows); got != tc.want {
			t.Errorf("pruneDepth(%q) = %d, want %d", tc.dest, got, tc.want)
		}
	}
}

func TestSyncSeveralLinkPaths(t *testing.T) {
	root := t.TempDir()
	// The same file name exists in both folders, with different content.
	for _, d := range []string{"p1", "p2"} {
		os.MkdirAll(filepath.Join(root, "downloads", d), 0o755)
		os.WriteFile(filepath.Join(root, "downloads", d, "e.mkv"), []byte(d), 0o644)
	}
	a := newApp(t, root, Limits{})

	sh := validShow(Season{
		ID: 1, LinkPaths: []string{"downloads/p1", "downloads/p2"},
		Episodes: []Episode{
			{Enabled: true, Title: str("Pilot"), Link: str("e.mkv"), Source: 0},
			{Enabled: true, Title: str("Second"), Link: str("e.mkv"), Source: 1},
		},
	})
	_, rep := syncDoc(t, a, Doc{Shows: []Show{sh}, Formats: defaultFormats()})
	if rep.Created != 2 || len(rep.Errors) != 0 {
		t.Fatalf("expected two links: %+v", rep)
	}

	dir := filepath.Join(root, "tv", "Show (2010)", "Season 01")
	want := map[string]string{
		"Show - S01E01 - Pilot.mkv":  "p1",
		"Show - S01E02 - Second.mkv": "p2",
	}
	for name, folder := range want {
		link := filepath.Join(dir, name)
		target, err := os.Readlink(link)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if exp := filepath.Join("..", "..", "..", "downloads", folder, "e.mkv"); target != exp {
			t.Errorf("%s -> %q, want %q", name, target, exp)
		}
		if b, _ := os.ReadFile(link); string(b) != folder {
			t.Errorf("%s resolves to the wrong file: %q", name, b)
		}
	}
}

// ---------------------------------------------------------------- limits ---

func newTestApp(t *testing.T, root string) *App {
	t.Helper()
	return newApp(t, root, Limits{Name: 255, Path: 4095})
}

func movieSource(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, "downloads", "m")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// A title far beyond the 255 byte limit is fitted, and the link is created on a
// filesystem that enforces the limit for real.
func TestSyncFitsLongNames(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	a := newTestApp(t, root)

	m := validMovie()
	m.Title = strings.Repeat("T", 300)
	links, rep := syncDoc(t, a, Doc{Movies: []Movie{m}, Formats: defaultFormats()})
	if rep.Created != 1 || rep.Shortened != 1 || len(rep.Errors) != 0 || len(links) != 1 {
		t.Fatalf("expected one shortened link: %+v", rep)
	}

	folders := dirNames(t, filepath.Join(root, "movies"))
	if len(folders) != 1 || len(folders[0]) > 255 || !strings.HasSuffix(folders[0], " (2010)") {
		t.Fatalf("movie folder: %q", folders)
	}
	files := dirNames(t, filepath.Join(root, "movies", folders[0]))
	if len(files) != 1 || len(files[0]) > 255 || !strings.HasSuffix(files[0], ".mkv") {
		t.Fatalf("movie file: %q", files)
	}
	if b, err := os.ReadFile(filepath.Join(root, "movies", folders[0], files[0])); err != nil || string(b) != "x" {
		t.Errorf("the link does not resolve: %v", err)
	}
}

// Something that cannot be fitted is reported before anything is created.
func TestSyncRejectsLongLibraryPath(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	a := newTestApp(t, root)

	m := validMovie()
	m.Path = strings.Repeat("p", 300)
	links, rep := syncDoc(t, a, Doc{Movies: []Movie{m}, Formats: defaultFormats()})
	if rep.Created != 0 || len(links) != 0 || len(rep.Errors) != 1 {
		t.Fatalf("expected one error: %+v", rep)
	}
	if !strings.Contains(rep.Errors[0], "300 bytes, limit 255 (45 over)") {
		t.Errorf("unhelpful message: %q", rep.Errors[0])
	}
	if names := dirNames(t, root); len(names) != 1 || names[0] != "downloads" {
		t.Errorf("nothing may be created: %q", names)
	}
}

func TestSyncRejectsTooLongPath(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	a := newApp(t, root, Limits{Name: 255, Path: 60})

	links, rep := syncDoc(t, a, Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()})
	if rep.Created != 0 || len(links) != 0 || len(rep.Errors) != 1 || !strings.Contains(rep.Errors[0], "limit 60") {
		t.Fatalf("expected a path length error: %+v", rep)
	}
}

// If creating the symlink fails after its folders were created, those folders
// are removed again. Folders that were already there stay.
func TestSyncCleansUpAfterSymlinkFailure(t *testing.T) {
	orig := symlinkFn
	symlinkFn = func(oldname, newname string) error {
		return &os.LinkError{Op: "symlink", Old: oldname, New: newname, Err: syscall.ENAMETOOLONG}
	}
	defer func() { symlinkFn = orig }()
	doc := Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()}

	root := t.TempDir()
	movieSource(t, root)
	links, rep := syncDoc(t, newTestApp(t, root), doc)
	if rep.Created != 0 || len(links) != 0 || len(rep.Errors) != 1 {
		t.Fatalf("expected one error: %+v", rep)
	}
	if !strings.Contains(rep.Errors[0], "too long") || strings.Contains(rep.Errors[0], root) {
		t.Errorf("the message should be short and not repeat the path: %q", rep.Errors[0])
	}
	if names := dirNames(t, root); len(names) != 1 || names[0] != "downloads" {
		t.Errorf("folders were left behind: %q", names)
	}

	root = t.TempDir()
	movieSource(t, root)
	os.Mkdir(filepath.Join(root, "movies"), 0o755) // the library path already exists
	syncDoc(t, newTestApp(t, root), doc)
	if _, err := os.Stat(filepath.Join(root, "movies")); err != nil {
		t.Errorf("an existing folder must stay: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "movies", "Movie (2010)")); !os.IsNotExist(err) {
		t.Errorf("the folder created for the failed link must go: %v", err)
	}
}

func TestMkdirAllTracked(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "a"), 0o755)
	target := filepath.Join(root, "a", "b", "c")

	created, err := mkdirAllTracked(target)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{target, filepath.Join(root, "a", "b")} // innermost first; "a" was there already
	if len(created) != 2 || created[0] != want[0] || created[1] != want[1] {
		t.Errorf("created %q, want %q", created, want)
	}
	if created, _ := mkdirAllTracked(target); len(created) != 0 {
		t.Errorf("nothing to create, got %q", created)
	}
}

func TestEffectiveQuality(t *testing.T) {
	sh := validShow() // quality WEBDL-1080p
	f := defaultFormats()
	f.Show.SingleEpisode = "{Series Title} [{Quality Full}]"
	name := func(se Season, eps ...epRef) string {
		t.Helper()
		got, _, err := linkPathFor(sh, se, fileGroup{Link: "a.mkv", Episodes: eps}, f, 255)
		if err != nil {
			t.Fatal(err)
		}
		return got[strings.LastIndex(got, "/")+1:]
	}
	ep := func(quality string) epRef { return epRef{Num: 1, Title: "A", Quality: quality} }

	cases := []struct {
		name string
		se   Season
		eps  []epRef
		want string
	}{
		{"show quality by default", Season{ID: 1}, []epRef{ep("")}, "Show [WEBDL-1080p].mkv"},
		{"season overrides the show", Season{ID: 1, Quality: "Bluray-2160p"}, []epRef{ep("")}, "Show [Bluray-2160p].mkv"},
		{"episode overrides the season", Season{ID: 1, Quality: "Bluray-2160p"}, []epRef{ep("DVD")}, "Show [DVD].mkv"},
		{"episode overrides the show", Season{ID: 1}, []epRef{ep("DVD")}, "Show [DVD].mkv"},
		{"one file: any row's override applies", Season{ID: 1}, []epRef{ep(""), ep("HDTV-720p")}, "Show [HDTV-720p].mkv"},
		{"one file: the first override wins", Season{ID: 1}, []epRef{ep("DVD"), ep("HDTV-720p")}, "Show [DVD].mkv"},
	}
	for _, tc := range cases {
		if got := name(tc.se, tc.eps...); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The quality of an episode reaches the link name through the whole pipeline.
func TestSyncUsesEpisodeQuality(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "downloads"), 0o755)
	for _, n := range []string{"a.mkv", "b.mkv"} {
		os.WriteFile(filepath.Join(root, "downloads", n), []byte("x"), 0o644)
	}
	f := defaultFormats()
	f.Show.SingleEpisode = "{Series Title} S{season:00}E{episode:00} {Quality Full}"
	sh := validShow(Season{
		ID: 1, Quality: "Bluray-1080p", LinkPaths: []string{"downloads"},
		Episodes: []Episode{
			{Enabled: true, Title: str("A"), Link: str("a.mkv")},
			{Enabled: true, Title: str("B"), Link: str("b.mkv"), Quality: "DVD"},
		},
	})
	_, rep := syncDoc(t, newApp(t, root, Limits{}), Doc{Shows: []Show{sh}, Formats: f})
	if rep.Created != 2 || len(rep.Errors) != 0 {
		t.Fatalf("expected two links: %+v", rep)
	}
	dir := filepath.Join(root, "tv", "Show (2010)", "Season 01")
	for _, name := range []string{"Show S01E01 Bluray-1080p.mkv", "Show S01E02 DVD.mkv"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %q: %v", name, err)
		}
	}
}

// ------------------------------------------------------------------ ledger ---

// newApp makes an App with a ledger in a folder of its own, like the real
// database volume.
func newApp(t *testing.T, root string, limits Limits) *App {
	t.Helper()
	d, err := OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return &App{root: root, limits: limits, db: d, auth: NewAuth(d, false)}
}

// syncDoc applies doc and returns what the ledger holds afterwards.
func syncDoc(t *testing.T, a *App, doc Doc) ([]ledgerRow, Report) {
	t.Helper()
	rep, err := a.sync(doc)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	rows, err := a.db.All()
	if err != nil {
		t.Fatal(err)
	}
	return rows, rep
}

func states(t *testing.T, a *App) map[string]string {
	t.Helper()
	rows, err := a.db.All()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Dest] = r.State
	}
	return out
}

const movieDest = "movies/Movie (2010)/Movie (2010) WEBDL-1080p.mkv"

// The intent is in the ledger before the disk is touched. If the process dies
// after that, the next Apply finishes the job.
func TestSyncFinishesAnInterruptedCreate(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	a := newTestApp(t, root)
	doc := Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()}

	var scratch Report
	if _, err := a.db.Plan(a.desired(doc, &scratch)); err != nil { // the "crash": intent recorded, nothing else
		t.Fatal(err)
	}
	if got := states(t, a); got[movieDest] != statePending || len(got) != 1 {
		t.Fatalf("after the intent: %v", got)
	}
	if _, err := os.Lstat(filepath.Join(root, movieDest)); !os.IsNotExist(err) {
		t.Fatal("nothing may exist on disk yet")
	}

	rows, rep := syncDoc(t, a, doc)
	if rep.Created != 1 || len(rep.Errors) != 0 || len(rows) != 1 || rows[0].State != statePresent {
		t.Fatalf("after the retry: %+v %+v", rep, rows)
	}
}

// The link was created but the process died before it was marked present.
func TestSyncRepairsAnUnmarkedLink(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	a := newTestApp(t, root)
	doc := Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()}
	syncDoc(t, a, doc)

	if _, err := a.db.sqlDB.Exec(`UPDATE links SET state = 'pending'`); err != nil {
		t.Fatal(err)
	}
	rows, rep := syncDoc(t, a, doc)
	if rep.Created != 0 || rep.Kept != 1 || len(rows) != 1 || rows[0].State != statePresent {
		t.Fatalf("expected the link to be kept and marked: %+v %+v", rep, rows)
	}
}

// The link was marked "removing" but the process died before unlinking it.
func TestSyncFinishesAnInterruptedRemove(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	a := newTestApp(t, root)
	doc := Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()}
	syncDoc(t, a, doc)

	doc.Movies[0].Enabled = false
	if _, err := a.db.Plan(map[string]desiredLink{}); err != nil { // the "crash"
		t.Fatal(err)
	}
	if got := states(t, a); got[movieDest] != stateRemoving {
		t.Fatalf("after the intent: %v", got)
	}
	if _, err := os.Lstat(filepath.Join(root, movieDest)); err != nil {
		t.Fatal("the link must still exist")
	}

	rows, rep := syncDoc(t, a, doc)
	if rep.Removed != 1 || len(rows) != 0 {
		t.Fatalf("after the retry: %+v %+v", rep, rows)
	}
	if _, err := os.Lstat(filepath.Join(root, movieDest)); !os.IsNotExist(err) {
		t.Errorf("the link is still there: %v", err)
	}
}

// A link that is already gone is just forgotten.
func TestSyncForgetsLinksThatAreAlreadyGone(t *testing.T) {
	root := t.TempDir()
	a := newTestApp(t, root)
	if _, err := a.db.Plan(map[string]desiredLink{"movies/x/y.mkv": {src: "downloads/y.mkv", dest: "movies/x/y.mkv", owner: owner{Kind: "movie", ID: "m"}}}); err != nil {
		t.Fatal(err)
	}
	rows, rep := syncDoc(t, a, Doc{Formats: defaultFormats()})
	if len(rows) != 0 || len(rep.Errors) != 0 {
		t.Fatalf("expected an empty ledger and no errors: %+v %+v", rows, rep)
	}
}

// An empty ledger takes over links that already exist and are wanted.
func TestSyncAdoptsExistingLinks(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	doc := Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()}
	syncDoc(t, newTestApp(t, root), doc) // creates the link, in a ledger we then throw away

	fresh := newTestApp(t, root)
	if !fresh.lostLedger(doc) {
		t.Error("an empty ledger and a configuration that needs links must be noticed")
	}
	rows, rep := syncDoc(t, fresh, doc)
	if rep.Created != 0 || rep.Kept != 1 || len(rows) != 1 || rows[0].State != statePresent {
		t.Fatalf("expected the link to be adopted: %+v %+v", rep, rows)
	}
	if fresh.lostLedger(doc) {
		t.Error("the ledger is not empty any more")
	}
	if newTestApp(t, root).lostLedger(Doc{Formats: defaultFormats()}) {
		t.Error("nothing to link means nothing is lost")
	}
}

func TestLedgerRecordsOwners(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	os.MkdirAll(filepath.Join(root, "downloads", "S1"), 0o755)
	os.WriteFile(filepath.Join(root, "downloads", "S1", "e1.mkv"), []byte("x"), 0o644)
	a := newTestApp(t, root)

	sh := validShow(Season{
		ID: 3, LinkPaths: []string{"downloads/S1"},
		Episodes: []Episode{{Enabled: true, Title: str("Pilot"), Link: str("e1.mkv")}},
	})
	rows, rep := syncDoc(t, a, Doc{Shows: []Show{sh}, Movies: []Movie{validMovie()}, Formats: defaultFormats()})
	if rep.Created != 2 || len(rows) != 2 {
		t.Fatalf("expected two links: %+v %+v", rep, rows)
	}
	for _, r := range rows {
		switch r.OwnerKind {
		case "movie":
			if r.OwnerID != "m1" || r.Season != nil || r.Src != "downloads/m/movie.mkv" {
				t.Errorf("movie row: %+v", r)
			}
		case "show":
			if r.OwnerID != "a" || r.Season == nil || *r.Season != 3 || r.State != statePresent {
				t.Errorf("show row: %+v", r)
			}
		default:
			t.Errorf("unexpected row: %+v", r)
		}
	}
}

// When the ledger cannot record the intent, nothing on disk is touched.
func TestSyncLedgerUnavailable(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	a := newTestApp(t, root)
	a.db.Close()

	if err := a.db.Ping(); err == nil {
		t.Error("ping must fail on a closed ledger")
	}
	_, err := a.sync(Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()})
	if err == nil || !strings.Contains(err.Error(), "database") {
		t.Fatalf("expected a database error, got %v", err)
	}
	if names := dirNames(t, root); len(names) != 1 || names[0] != "downloads" {
		t.Errorf("nothing may be created: %q", names)
	}
}

// A link that cannot be removed stays in the ledger and is retried.
func TestSyncKeepsLinksItCannotRemove(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not apply to root")
	}
	root := t.TempDir()
	movieSource(t, root)
	a := newTestApp(t, root)
	doc := Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()}
	syncDoc(t, a, doc)

	dir := filepath.Join(root, "movies", "Movie (2010)")
	os.Chmod(dir, 0o555) // the link cannot be unlinked from a read-only folder
	defer os.Chmod(dir, 0o755)

	doc.Movies[0].Enabled = false
	rows, rep := syncDoc(t, a, doc)
	if rep.Removed != 0 || len(rep.Errors) != 1 || len(rows) != 1 || rows[0].State != stateRemoving {
		t.Fatalf("expected the link to stay as \"removing\": %+v %+v", rep, rows)
	}

	os.Chmod(dir, 0o755)
	rows, rep = syncDoc(t, a, doc)
	if rep.Removed != 1 || len(rows) != 0 {
		t.Fatalf("expected the retry to remove it: %+v %+v", rep, rows)
	}
}

func TestSyncKeepsTheOldLinkUntilTheReplacementExists(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	a := newTestApp(t, root)
	doc := Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()}
	syncDoc(t, a, doc)
	old := filepath.Join(root, movieDest)
	doc.Formats.Movie.File = "{Movie Title} renamed"

	check := func(what string, d Doc) {
		t.Helper()
		rows, rep := syncDoc(t, a, d)
		if rep.Removed != 0 || len(rep.Errors) == 0 || len(rows) != 1 || rows[0].Dest != movieDest || rows[0].State != statePresent {
			t.Fatalf("%s: %+v %+v", what, rep, rows)
		}
		if !isSymlink(old) {
			t.Fatalf("%s: the old link is gone", what)
		}
	}

	orig := symlinkFn
	symlinkFn = func(string, string) error { return os.ErrPermission }
	defer func() { symlinkFn = orig }()
	check("the link cannot be created", doc)
	symlinkFn = orig

	long := doc
	long.Formats.Movie.File = strings.Repeat("x", 300)
	check("the name is too long", long)

	missing := doc
	missing.Movies = []Movie{validMovie()}
	missing.Movies[0].Link = "downloads/m/absent.mkv"
	check("the source is missing", missing)

	rows, rep := syncDoc(t, a, doc)
	if rep.Created != 1 || rep.Removed != 1 || len(rep.Errors) != 0 || len(rows) != 1 || isSymlink(old) {
		t.Fatalf("once it works, the old link goes: %+v %+v", rep, rows)
	}
}

func TestSyncCollisionKeepsTheExistingLink(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	if err := os.WriteFile(filepath.Join(root, "downloads", "m", "other.mkv"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	syncDoc(t, a, Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()})
	before, _ := os.Readlink(filepath.Join(root, movieDest))

	newer := validMovie()
	newer.ID, newer.Link = "m2", "downloads/m/other.mkv"
	rows, rep := syncDoc(t, a, Doc{Movies: []Movie{newer, validMovie()}, Formats: defaultFormats()})
	after, _ := os.Readlink(filepath.Join(root, movieDest))
	if after != before || len(rep.Errors) != 1 || len(rows) != 1 || rows[0].OwnerID != "m1" {
		t.Fatalf("the incumbent must keep its link: %q -> %q %+v %+v", before, after, rep, rows)
	}
}

func TestSyncLeavesForeignSymlinksAlone(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	dest := filepath.Join(root, movieDest)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(dest), "elsewhere.mkv"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere.mkv", dest); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	rows, rep := syncDoc(t, a, Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()})
	if target, _ := os.Readlink(dest); target != "elsewhere.mkv" {
		t.Errorf("the link was replaced: %q", target)
	}
	if rep.Created != 0 || len(rep.Errors) != 1 || len(rows) != 0 {
		t.Errorf("expected one error and nothing tracked: %+v %+v", rep, rows)
	}
}

// After a lost ledger, a link to a file that is gone must not block its replacement.
func TestSyncReplacesBrokenUntrackedSymlinks(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	dest := filepath.Join(root, movieDest)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("gone.mkv", dest); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	rows, rep := syncDoc(t, a, Doc{Movies: []Movie{validMovie()}, Formats: defaultFormats()})
	if rep.Created != 1 || len(rep.Errors) != 0 || len(rows) != 1 || rows[0].State != statePresent {
		t.Fatalf("expected the broken link to be replaced: %+v %+v", rep, rows)
	}
	if b, err := os.ReadFile(dest); err != nil || string(b) != "x" {
		t.Errorf("the link does not resolve to the source: %v", err)
	}
}

func TestSyncTakingOverAPath(t *testing.T) {
	root := t.TempDir()
	movieSource(t, root)
	source := filepath.Join(root, "downloads", "m", "movie.mkv")
	if err := os.WriteFile(filepath.Join(root, "downloads", "m", "other.mkv"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	first, second := validMovie(), validMovie()
	second.ID, second.Title, second.Link = "m2", "Other", "downloads/m/other.mkv"
	doc := func() Doc { return Doc{Movies: []Movie{first, second}, Formats: defaultFormats()} }
	syncDoc(t, a, doc())
	at := func(title string) string {
		target, _ := os.Readlink(filepath.Join(root, "movies", title+" (2010)", title+" (2010) WEBDL-1080p.mkv"))
		return filepath.Base(target)
	}

	// The second takes the first one's title, but the first cannot be linked anew.
	first.Title, second.Title = "Third", "Movie"
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // and it stays that way when applied again
		rows, rep := syncDoc(t, a, doc())
		if at("Movie") != "movie.mkv" || at("Other") != "other.mkv" || rep.Removed != 0 || len(rows) != 2 {
			t.Fatalf("both old links must stay: %+v %+v", rep, rows)
		}
	}

	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, rep := syncDoc(t, a, doc())
	if at("Third") != "movie.mkv" || at("Movie") != "other.mkv" || len(rep.Errors) != 0 || len(rows) != 2 {
		t.Fatalf("once it can, both move: %+v %+v", rep, rows)
	}

	// A straight swap works in one go.
	first.Title, second.Title = "Movie", "Third"
	_, rep = syncDoc(t, a, doc())
	if at("Movie") != "movie.mkv" || at("Third") != "other.mkv" || len(rep.Errors) != 0 {
		t.Fatalf("swap: %+v", rep)
	}
}
