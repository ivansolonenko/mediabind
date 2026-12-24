// MediaBind: a small web app for manually binding media files into a
// library layout via relative symlinks. All state lives in one JSON file in
// the root of the media directory.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"mediabind/web"
)

const dataFileName = "mediabind.json"

// version is stamped at build time with -ldflags "-X main.version=...".
var version = "dev"

// ---------------------------------------------------------------- model --

// Field order matters: the frontend compares serialized JSON to detect
// unsaved changes, so keep it identical to the objects the UI creates.

// Episode is one row of a season grid. Its number is its position in the
// grid (first row = episode 1), whether or not it is enabled.
//
//	Title:  the episode title, used for the {Episode Title} token
//	Link:   the file name that gets linked
//	Source: index into the season's LinkPaths: the folder that holds Link
//	Quality: optional; overrides the season's and the show's quality for this file
type Episode struct {
	Enabled bool    `json:"enabled"`
	Title   *string `json:"title"`
	Link    *string `json:"link"`
	Source  int     `json:"source"`
	Quality string  `json:"quality"`
}

// Season lists the folders its files come from. Episodes pick one by index, so
// a season can be assembled from several folders.
type Season struct {
	ID        int       `json:"id"`      // season number, 0 = specials
	Quality   string    `json:"quality"` // optional; overrides the show's quality
	LinkPaths []string  `json:"linkPaths"`
	Episodes  []Episode `json:"episodes"`
}

type Show struct {
	ID       string    `json:"id"` // internal identifier, used by the UI
	Title    string    `json:"title"`
	Year     int       `json:"year"`
	Path     string    `json:"path"` // library directory under the data root
	Quality  string    `json:"quality"`
	SeriesID [2]string `json:"seriesId"` // [prefix, id]; the id is optional
	Seasons  []Season  `json:"seasons"`
}

// Movie is a single file linked into its own folder.
type Movie struct {
	ID      string    `json:"id"` // internal identifier, used by the UI
	Title   string    `json:"title"`
	Year    int       `json:"year"`
	Path    string    `json:"path"` // library directory under the data root
	Quality string    `json:"quality"`
	MovieID [2]string `json:"movieId"` // [prefix, id]; the id is optional
	Enabled bool      `json:"enabled"`
	Link    string    `json:"link"` // source file, relative to the data root
}

type Doc struct {
	Shows   []Show  `json:"shows"`
	Movies  []Movie `json:"movies"`
	Formats Formats `json:"formats"`
}

type Report struct {
	Created   int      `json:"created"`
	Removed   int      `json:"removed"`
	Kept      int      `json:"kept"`
	Shortened int      `json:"shortened"` // links whose names were shortened to fit the filesystem
	Notice    string   `json:"notice,omitempty"`
	Errors    []string `json:"errors"`

	incumbent map[string]string // tracked link -> its source, to settle collisions
	failed    map[string]bool   // entries and destinations that could not be linked
}

// entryKey names what a link belongs to: a movie, or one source file of a show.
func entryKey(kind, id, src string) string {
	if kind == "movie" {
		src = "" // a movie has one link, so replacing its file counts too
	}
	return kind + "\x00" + id + "\x00" + src
}

// hold records a failure, so that the entry's old link is not removed.
func (r *Report) hold(o owner, src, dest string) {
	if r.failed == nil {
		r.failed = map[string]bool{}
	}
	r.failed[entryKey(o.Kind, o.ID, src)] = true
	if dest != "" {
		r.failed[dest] = true
	}
}

func (r *Report) holds(row ledgerRow) bool {
	return r.failed[row.Dest] || r.failed[entryKey(row.OwnerKind, row.OwnerID, row.Src)]
}

// ---------------------------------------------------------------- app ----

type App struct {
	mu     sync.Mutex
	root   string
	limits Limits // zero values mean the defaults
	db     *DB    // the ledger of links, and the account
	auth   *Auth
}

func (a *App) lim() Limits { return a.limits.withDefaults() }

func main() {
	listen := env("LISTEN", ":8080")
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-healthcheck":
			healthcheck(listen)
			return
		case "-reset-auth":
			resetAuth()
			return
		}
	}

	root, err := filepath.Abs(env("DATA_DIR", "/data"))
	if err != nil {
		log.Fatal(err)
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		log.Fatalf("DATA_DIR %q is not a directory", root)
	}
	db, err := OpenDB(env("DB_DIR", defaultDBDir))
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	app := &App{
		root: root, limits: loadLimits(root), db: db,
		auth: NewAuth(db, envBool("TRUST_PROXY")),
	}
	db.PurgeSessions(time.Now(), sessionIdle)
	if prev, err := app.load(); err == nil && app.lostLedger(prev) {
		log.Printf("warning: %s", lostLedgerNotice)
	}
	if _, found, err := db.GetUser(); err == nil && !found {
		log.Printf("there is no account yet: the first person to open the page creates it (listening on %s)", listen)
	}

	srv := &http.Server{
		Addr:              listen,
		Handler:           app.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute, // room for a large Apply over a slow link
		IdleTimeout:       2 * time.Minute,
	}
	log.Printf("mediabind %s: serving %s on %s (name limit %d bytes, path limit %d bytes, database %s)",
		version, root, listen, app.limits.Name, app.limits.Path, db.path)

	// Stop cleanly on SIGTERM (what a container stop sends) so the database's
	// write-ahead log is checkpointed and a backup of the stopped volume is complete.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	select {
	case err := <-failed:
		db.Close()
		log.Fatal(err)
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Printf("shutdown: %v", err)
	}
	if err := db.Close(); err != nil {
		log.Printf("closing the database: %v", err)
	}
}

// routes builds the HTTP handler. Everything under /api needs a signed-in session
// except the health check (the container's health check has no cookie) and the
// auth endpoints themselves; the static files hold no secrets and are open.
func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	protect := a.auth.require

	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /api/auth/status", a.auth.handleStatus)
	mux.HandleFunc("POST /api/auth/signup", a.auth.handleSignup)
	mux.HandleFunc("POST /api/auth/login", a.auth.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", a.auth.handleLogout)
	mux.Handle("POST /api/auth/username", protect(a.auth.handleUsername))
	mux.Handle("POST /api/auth/password", protect(a.auth.handlePassword))

	mux.Handle("GET /api/data", protect(a.handleGet))
	mux.Handle("POST /api/apply", protect(a.handleApply))
	mux.Handle("POST /api/preview", protect(a.handlePreview))
	mux.Handle("GET /api/ls", protect(a.handleLs))
	mux.Handle("GET /api/dirs", protect(a.handleDirs))

	mux.Handle("/", cacheControl(http.FileServer(http.FS(web.FS))))
	return securityHeaders(a.auth.csrf(mux))
}

// resetAuth is the way back in after a lost password: it removes the account and
// every session, so the page asks for a new account. It needs access to the
// container (podman exec), which is the trust boundary. It works while the
// server runs: the database allows a second process.
func resetAuth() {
	db, err := OpenDB(env("DB_DIR", defaultDBDir))
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()
	if err := db.DeleteUser(); err != nil {
		log.Fatalf("removing the account: %v", err)
	}
	fmt.Println("The account and all sessions were removed. Open the page to create a new account.")
}

func envBool(k string) bool {
	switch strings.ToLower(os.Getenv(k)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func healthcheck(listen string) {
	addr := listen
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/api/health")
	if err != nil {
		os.Exit(1)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		os.Exit(1)
	}
}

// cacheControl lets browsers keep the files under /assets/, whose names change with
// their content, and has them check everything else each time.
func cacheControl(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		h.ServeHTTP(w, r)
	})
}

// ------------------------------------------------------------ storage ----

func (a *App) dataFile() string { return filepath.Join(a.root, dataFileName) }

func (a *App) load() (Doc, error) {
	var d Doc
	b, err := os.ReadFile(a.dataFile())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return d, err
	}
	if err == nil {
		if err := json.Unmarshal(b, &d); err != nil {
			return d, fmt.Errorf("%s is not valid JSON: %w", dataFileName, err)
		}
	}
	d.Formats = d.Formats.withDefaults()
	return normalize(d), nil
}

func (a *App) save(d Doc) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(a.root, ".mediabind-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	// On disk before the rename, so a power cut cannot leave an empty configuration.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), a.dataFile())
}

// revision identifies the saved configuration. Apply must name the one the page
// loaded, so that an old page cannot undo newer changes (or edits made by hand).
func (a *App) revision() (string, error) {
	b, err := os.ReadFile(a.dataFile())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

const staleMessage = "The library was changed since this page loaded it. " +
	"Reload the page and make your changes again."

// normalize makes sure no slice is nil so JSON never contains nulls for lists.
func normalize(d Doc) Doc {
	if d.Shows == nil {
		d.Shows = []Show{}
	}
	if d.Movies == nil {
		d.Movies = []Movie{}
	}
	for i := range d.Shows {
		if d.Shows[i].Seasons == nil {
			d.Shows[i].Seasons = []Season{}
		}
		for j := range d.Shows[i].Seasons {
			if d.Shows[i].Seasons[j].Episodes == nil {
				d.Shows[i].Seasons[j].Episodes = []Episode{}
			}
			if d.Shows[i].Seasons[j].LinkPaths == nil {
				d.Shows[i].Seasons[j].LinkPaths = []string{}
			}
		}
	}
	return d
}

// tidy trims whitespace from user-entered text fields.
func tidy(d Doc) Doc {
	trim := func(vs ...*string) {
		for _, v := range vs {
			*v = strings.TrimSpace(*v)
		}
	}
	f := &d.Formats
	trim(&f.Movie.Folder, &f.Movie.File, &f.Show.Folder, &f.Show.Season, &f.Show.SingleEpisode)
	// MultiEpisode.Part is not trimmed: a leading space can be deliberate.
	for i := range d.Shows {
		s := &d.Shows[i]
		trim(&s.Title, &s.Path, &s.Quality, &s.SeriesID[0], &s.SeriesID[1])
		for j := range s.Seasons {
			trim(&s.Seasons[j].Quality)
			for k := range s.Seasons[j].LinkPaths {
				trim(&s.Seasons[j].LinkPaths[k])
			}
			for k := range s.Seasons[j].Episodes {
				trim(&s.Seasons[j].Episodes[k].Quality)
			}
		}
	}
	for i := range d.Movies {
		m := &d.Movies[i]
		trim(&m.Title, &m.Path, &m.Quality, &m.MovieID[0], &m.MovieID[1], &m.Link)
	}
	return d
}

// --------------------------------------------------------- validation ----

// cleanRel validates a user-supplied path and returns it as a clean,
// slash-separated path relative to the data root ("" means the root).
func cleanRel(p string) (string, error) {
	p = strings.TrimSpace(filepath.ToSlash(p))
	p = strings.Trim(p, "/")
	if p == "" {
		return "", nil
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", fmt.Errorf("path %q must not contain '..'", p)
		}
	}
	return path.Clean(p), nil
}

func validName(n string) bool {
	return n != "" && n != "." && n != ".." && !strings.ContainsAny(n, "/\\\x00")
}

// qualities are Sonarr's quality names, offered in a dropdown and available
// through the {Quality Full} token.
var qualities = []string{
	"SDTV", "WEBRip-480p", "WEBDL-480p", "DVD", "Bluray-480p",
	"HDTV-720p", "WEBRip-720p", "WEBDL-720p", "Bluray-720p",
	"HDTV-1080p", "WEBRip-1080p", "WEBDL-1080p", "Bluray-1080p", "Bluray-1080p Remux",
	"HDTV-2160p", "WEBRip-2160p", "WEBDL-2160p", "Bluray-2160p", "Bluray-2160p Remux",
	"Raw-HD",
}

// Suggested id prefixes for the dropdowns; any custom prefix is allowed.
var (
	showIDPrefixes  = []string{"ImdbId", "TvdbId", "TmdbId", "TvMazeId"}
	movieIDPrefixes = []string{"ImdbId", "TmdbId", "TvdbId"}
	digitPrefixes   = []string{"TvdbId", "TmdbId", "TvMazeId"}
)

var (
	reImdb     = regexp.MustCompile(`^tt\d+$`)
	reDigits   = regexp.MustCompile(`^\d+$`)
	rePrefix   = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	reSeriesID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	sampleCtx  = nameCtx{
		Title: "Show Title", Year: 2000, Quality: "WEBDL-1080p", ExternalID: "TvdbId-12345",
		Season: 1, Episode: 1, EpisodeTitle: "Episode Title", OriginalFile: "file",
	}
)

// checkExternalID validates an optional [prefix, id] pair.
func checkExternalID(add func(string, ...any), label, what string, id [2]string) {
	prefix, value := id[0], id[1]
	if value == "" {
		return // optional
	}
	switch {
	case prefix == "":
		add("%s: %s prefix is required", label, what)
	case !rePrefix.MatchString(prefix):
		add("%s: %s prefix may contain only letters, digits and underscores", label, what)
	}
	switch {
	case prefix == "ImdbId" && !reImdb.MatchString(value):
		add("%s: ImdbId must look like tt1234567", label)
	case slices.Contains(digitPrefixes, prefix) && !reDigits.MatchString(value):
		add("%s: %s must be digits only", label, prefix)
	case !reSeriesID.MatchString(value):
		add("%s: %s may contain only letters, digits, '.', '_' and '-'", label, what)
	}
}

// checkCommon validates the fields shows and movies share.
func checkCommon(add func(string, ...any), label, title string, year int, p, quality string) {
	if title == "" {
		add("%s: title is required", label)
	}
	if year < 1800 || year > 2200 {
		add("%s: year is required (1800-2200)", label)
	}
	if rp, err := cleanRel(p); err != nil {
		add("%s: %v", label, err)
	} else if rp == "" {
		add("%s: path is required", label)
	}
	switch {
	case quality == "":
		add("%s: quality is required", label)
	case !slices.Contains(qualities, quality):
		add("%s: unknown quality %q", label, quality)
	}
}

func validate(d Doc) []string {
	var errs []string
	add := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	for _, f := range []struct {
		name, tmpl string
		scope      int
	}{
		{"Movie folder format", d.Formats.Movie.Folder, scopeMovie},
		{"Movie file format", d.Formats.Movie.File, scopeMovie},
		{"Show folder format", d.Formats.Show.Folder, scopeShow},
		{"Season folder format", d.Formats.Show.Season, scopeSeason},
		{"Single episode format", d.Formats.Show.SingleEpisode, scopeEpisode},
	} {
		if _, err := resolve(f.tmpl, f.scope, sampleCtx); err != nil {
			add("%s: %v", f.name, err)
		}
	}
	if err := validateMulti(d.Formats.Show.MultiEpisode); err != nil {
		add("Multi-episode part: %v", err)
	}

	movieIDs := map[string]bool{}
	for i, m := range d.Movies {
		label := m.Title
		if label == "" {
			label = fmt.Sprintf("Movie %d", i+1)
		}
		if m.ID == "" || movieIDs[m.ID] {
			add("%s: missing or duplicate internal id", label)
		}
		movieIDs[m.ID] = true

		checkCommon(add, label, m.Title, m.Year, m.Path, m.Quality)
		checkExternalID(add, label, "movie id", m.MovieID)

		link, err := cleanRel(m.Link)
		switch {
		case err != nil:
			add("%s: link path: %v", label, err)
		case m.Enabled && link == "":
			add("%s: link path is required", label)
		case link != "" && !validName(path.Base(link)):
			add("%s: link path must point to a file", label)
		}
	}

	showIDs := map[string]bool{}
	for i, sh := range d.Shows {
		label := sh.Title
		if label == "" {
			label = fmt.Sprintf("Show %d", i+1)
		}
		if sh.ID == "" || showIDs[sh.ID] {
			add("%s: missing or duplicate internal id", label)
		}
		showIDs[sh.ID] = true

		checkCommon(add, label, sh.Title, sh.Year, sh.Path, sh.Quality)
		checkExternalID(add, label, "series id", sh.SeriesID)

		seasons := map[int]bool{}
		for _, se := range sh.Seasons {
			if se.ID < 0 {
				add("%s: season number must be a whole number, 0 or greater", label)
				continue
			}
			if seasons[se.ID] {
				add("%s: season %d appears more than once", label, se.ID)
			}
			seasons[se.ID] = true

			if se.Quality != "" && !slices.Contains(qualities, se.Quality) {
				add("%s season %d: unknown quality %q", label, se.ID, se.Quality)
			}
			used := map[int]bool{} // sources of the episodes that will be linked
			for _, ep := range se.Episodes {
				for _, n := range []*string{ep.Title, ep.Link} {
					if n != nil && strings.TrimSpace(*n) == "" {
						add("%s season %d: empty values are not allowed", label, se.ID)
					}
				}
				if ep.Quality != "" && !slices.Contains(qualities, ep.Quality) {
					add("%s season %d: unknown episode quality %q", label, se.ID, ep.Quality)
				}
				if ep.Link != nil && !validName(*ep.Link) {
					add("%s season %d: %q is not a valid file name", label, se.ID, *ep.Link)
				}
				if ep.Enabled && ep.Title != nil && ep.Link != nil {
					used[ep.Source] = true
				}
			}

			cleaned := make([]string, len(se.LinkPaths))
			seen := map[string]bool{}
			for i, lp := range se.LinkPaths {
				p, err := cleanRel(lp)
				switch {
				case err != nil:
					add("%s season %d: link path #%d: %v", label, se.ID, i+1, err)
				case p != "":
					if seen[p] {
						add("%s season %d: link path %q appears more than once", label, se.ID, p)
					}
					seen[p] = true
					cleaned[i] = p
				}
			}
			var sources []int
			for src := range used {
				sources = append(sources, src)
			}
			sort.Ints(sources)
			for _, src := range sources {
				switch {
				case src < 0 || src >= len(se.LinkPaths):
					add("%s season %d: episodes use link path #%d, which does not exist", label, se.ID, src+1)
				case cleaned[src] == "":
					// A blank path is only a problem when episodes use it. An invalid one is reported above.
					if _, err := cleanRel(se.LinkPaths[src]); err == nil {
						add("%s season %d: link path #%d is required", label, se.ID, src+1)
					}
				}
			}
		}
	}
	return errs
}

// ---------------------------------------------------------- symlinks -----

// epRef is one enabled episode: its number (row position + 1) and title.
type epRef struct {
	Num     int
	Title   string
	Quality string // the episode's own quality, "" to inherit
}

// fileGroup is one source file and the enabled episodes it covers.
type fileGroup struct {
	Link     string
	Source   int // index into the season's LinkPaths
	Episodes []epRef
}

// groupEpisodes groups adjacent rows that share the same link and source, so
// one file can cover several episodes. The same name in two folders is two files. Disabled rows stay in the group (they do not break
// adjacency) but do not contribute episodes; a row without a link ends the
// group. A group without episodes produces no symlink.
func groupEpisodes(eps []Episode) []fileGroup {
	var out []fileGroup
	cur := -1
	for i, ep := range eps {
		if ep.Link == nil {
			cur = -1
			continue
		}
		if cur < 0 || out[cur].Link != *ep.Link || out[cur].Source != ep.Source {
			out = append(out, fileGroup{Link: *ep.Link, Source: ep.Source})
			cur = len(out) - 1
		}
		if ep.Enabled && ep.Title != nil {
			out[cur].Episodes = append(out[cur].Episodes, epRef{Num: i + 1, Title: *ep.Title, Quality: ep.Quality})
		}
	}
	return out
}

// budgetFor is the room left for a file name's text once its extension is
// counted. 0 means no limit.
func budgetFor(nameMax int, ext string) int {
	if nameMax <= 0 {
		return 0
	}
	if b := nameMax - len(ext); b > 0 {
		return b
	}
	return 1
}

// nameErr words an error from resolving one part of a path.
func nameErr(kind string, err error) error {
	if isTooLong(err) {
		return fmt.Errorf("%s %w", kind, err)
	}
	return fmt.Errorf("%s format: %w", kind, err)
}

// effectiveQuality is the quality of a file: the first episode override among
// the rows that share it, else the season's, else the show's.
func effectiveQuality(sh Show, se Season, g fileGroup) string {
	for _, e := range g.Episodes {
		if e.Quality != "" {
			return e.Quality
		}
	}
	if se.Quality != "" {
		return se.Quality
	}
	return sh.Quality
}

// linkPathFor assembles a show link's path (relative to the data root):
// show path / show folder / season folder / episode file + extension. Each name
// is fitted into nameMax bytes by shortening titles; the bool says whether that
// was needed.
func linkPathFor(sh Show, se Season, g fileGroup, f Formats, nameMax int) (string, bool, error) {
	base, err := cleanRel(sh.Path)
	if err != nil {
		return "", false, err
	}
	if base == "" {
		return "", false, errors.New("show path is required")
	}
	if len(g.Episodes) == 0 {
		return "", false, errors.New("no enabled episodes")
	}
	ext := path.Ext(g.Link)
	nums := make([]int, len(g.Episodes))
	titles := make([]string, len(g.Episodes))
	for i, e := range g.Episodes {
		nums[i], titles[i] = e.Num, e.Title
	}
	c := nameCtx{
		Title: sh.Title, Year: sh.Year, Quality: effectiveQuality(sh, se, g), ExternalID: externalID(sh.SeriesID),
		Season: se.ID, Episode: nums[0],
		EpisodeTitle: strings.Join(titles, multiTitleSep),
		OriginalFile: strings.TrimSuffix(g.Link, ext),
		Episodes:     nums, Titles: titles,
	}
	showDir, s1, err := resolveFit(f.Show.Folder, scopeShow, c, nil, nameMax)
	if err != nil {
		return "", false, nameErr("show folder", err)
	}
	seasonDir, s2, err := resolveFit(f.Show.Season, scopeSeason, c, nil, nameMax)
	if err != nil {
		return "", false, nameErr("season folder", err)
	}
	file, s3, err := resolveEpisodeFileFit(f.Show, c, budgetFor(nameMax, ext))
	if err != nil {
		return "", false, nameErr("episode file", err)
	}
	return path.Join(base, showDir, seasonDir, file+ext), s1 || s2 || s3, nil
}

// movieLinkPathFor assembles a movie link's path (relative to the data root):
// movie path / movie folder / movie file + extension, fitted like linkPathFor.
func movieLinkPathFor(m Movie, f Formats, nameMax int) (string, bool, error) {
	base, err := cleanRel(m.Path)
	if err != nil {
		return "", false, err
	}
	if base == "" {
		return "", false, errors.New("movie path is required")
	}
	link, err := cleanRel(m.Link)
	if err != nil {
		return "", false, err
	}
	name := path.Base(link)
	ext := path.Ext(name)
	c := nameCtx{
		Title: m.Title, Year: m.Year, Quality: m.Quality, ExternalID: externalID(m.MovieID),
		OriginalFile: strings.TrimSuffix(name, ext),
	}
	dir, s1, err := resolveFit(f.Movie.Folder, scopeMovie, c, nil, nameMax)
	if err != nil {
		return "", false, nameErr("movie folder", err)
	}
	file, s2, err := resolveFit(f.Movie.File, scopeMovie, c, nil, budgetFor(nameMax, ext))
	if err != nil {
		return "", false, nameErr("movie file", err)
	}
	return path.Join(base, dir, file+ext), s1 || s2, nil
}

type desiredLink struct {
	src, dest string // relative to the data root
	origin    string // for error messages
	owner     owner
}

func (a *App) desired(d Doc, rep *Report) map[string]desiredLink {
	out := map[string]desiredLink{}
	lim := a.lim()
	add := func(origin, src, dest string, o owner) {
		refuse := func(msg string) {
			rep.Errors = append(rep.Errors, origin+": "+msg)
			rep.hold(o, src, dest)
		}
		switch {
		case dest == dataFileName:
			refuse("refusing to overwrite " + dataFileName)
		case dest == src:
			refuse(dest + " would link to itself")
		default:
			// Names are fitted already; this catches what cannot be fitted, such as a
			// library path with a component that is too long, or a path that is too deep.
			if err := lim.check(len(a.root), dest); err != nil {
				refuse(err.Error())
				return
			}
			if prev, dup := out[dest]; dup {
				// The entry that already has the link keeps it, wherever it is in the list.
				if inc := rep.incumbent[dest]; inc != src || inc == prev.src {
					refuse(dest + " is already used by " + prev.origin)
					return
				}
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %s is already used by %s", prev.origin, dest, origin))
				rep.hold(prev.owner, prev.src, "")
			}
			out[dest] = desiredLink{src: src, dest: dest, origin: origin, owner: o}
		}
	}

	for _, m := range d.Movies {
		if !m.Enabled || m.Link == "" {
			continue
		}
		origin := fmt.Sprintf("%s (%d)", m.Title, m.Year)
		src, err := cleanRel(m.Link)
		if err != nil || src == "" {
			rep.Errors = append(rep.Errors, origin+": link path is invalid")
			continue
		}
		dest, shortened, err := movieLinkPathFor(m, d.Formats, lim.Name)
		if err != nil {
			rep.Errors = append(rep.Errors, origin+": "+err.Error())
			rep.hold(owner{Kind: "movie", ID: m.ID}, src, "")
			continue
		}
		if shortened {
			rep.Shortened++
		}
		add(origin, src, dest, owner{Kind: "movie", ID: m.ID})
	}

	for _, sh := range d.Shows {
		for _, se := range sh.Seasons {
			season := se.ID
			for _, g := range groupEpisodes(se.Episodes) {
				if len(g.Episodes) == 0 {
					continue
				}
				origin := fmt.Sprintf("%s S%02dE%02d", sh.Title, se.ID, g.Episodes[0].Num)
				if len(g.Episodes) > 1 {
					origin += fmt.Sprintf("-E%02d", g.Episodes[len(g.Episodes)-1].Num)
				}
				var lp string
				if g.Source >= 0 && g.Source < len(se.LinkPaths) {
					lp, _ = cleanRel(se.LinkPaths[g.Source])
				}
				if lp == "" {
					rep.Errors = append(rep.Errors, origin+": link path is required")
					continue
				}
				dest, shortened, err := linkPathFor(sh, se, g, d.Formats, lim.Name)
				if err != nil {
					rep.Errors = append(rep.Errors, origin+": "+err.Error())
					rep.hold(owner{Kind: "show", ID: sh.ID}, path.Join(lp, g.Link), "")
					continue
				}
				if shortened {
					rep.Shortened++
				}
				add(origin, path.Join(lp, g.Link), dest, owner{Kind: "show", ID: sh.ID, Season: &season})
			}
		}
	}
	return out
}

func (a *App) abs(rel string) string { return filepath.Join(a.root, filepath.FromSlash(rel)) }

func isSymlink(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode()&os.ModeSymlink != 0
}

// symlinkFn is os.Symlink; tests replace it to simulate failures.
var symlinkFn = os.Symlink

// shortErr words a disk error without repeating the path it carries, which
// os errors include and which would make the Apply report unreadable.
func shortErr(err error) string {
	var pe *os.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		err = pe.Err
	case errors.As(err, &le):
		err = le.Err
	}
	if errors.Is(err, syscall.ENAMETOOLONG) {
		return "a name or the path is too long for this filesystem"
	}
	return err.Error()
}

// mkdirAllTracked creates dir like os.MkdirAll and returns the directories it
// had to create, innermost first. If it fails part way, what it created is
// removed again.
func mkdirAllTracked(dir string) ([]string, error) {
	var created []string
	for p := dir; p != "." && p != string(filepath.Separator); p = filepath.Dir(p) {
		_, err := os.Lstat(p)
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			break
		}
		created = append(created, p)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		removeEmpty(created)
		return nil, err
	}
	return created, nil
}

// removeEmpty removes the given directories, innermost first; a directory that
// is not empty (or already gone) is left alone.
func removeEmpty(dirs []string) {
	for _, p := range dirs {
		os.Remove(p)
	}
}

// pruneEmpty removes dir and then up to levels-1 of its parents, as long as
// they are empty (os.Remove fails on a directory that is not).
func pruneEmpty(dir string, levels int) {
	for i := 0; i < levels; i++ {
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// pruneDepth says how many folders above a dropped link may have been created
// for it. Show links are <path>/<show>/<season>/<file>, so two (season and
// show). Movie links are <path>/<movie>/<file>, so one. The link's own folder
// is always the safe minimum: the library path is never removed. A dropped
// show link is recognised by its show's path, so if that show is gone too, only
// the season folder is pruned and an empty show folder is left behind.
func pruneDepth(dest string, shows []Show) int {
	for _, sh := range shows {
		base, err := cleanRel(sh.Path)
		if err != nil || base == "" || !strings.HasPrefix(dest, base+"/") {
			continue
		}
		if strings.Count(dest[len(base)+1:], "/") == 2 {
			return 2
		}
	}
	return 1
}

// sync creates the wanted links and then drops the ones we created earlier that
// are no longer wanted. An old link stays while its replacement cannot be made.
// It only ever removes symlinks (and empty folders below a show path), never
// regular files.
func (a *App) sync(d Doc) (Report, error) {
	rep := Report{Errors: []string{}, incumbent: map[string]string{}}
	lim := a.lim()
	unavailable := func(err error) error { return fmt.Errorf("the database is not available: %w", err) }
	rows, err := a.db.All()
	if err != nil {
		return rep, unavailable(err)
	}
	tracked := map[string]ledgerRow{}
	for _, r := range rows {
		tracked[r.Dest] = r
		rep.incumbent[r.Dest] = r.Src
	}
	want := a.desired(d, &rep)

	// The intent goes into the ledger first. If that fails nothing has been touched.
	plan, err := a.db.Plan(want)
	if err != nil {
		return rep, unavailable(err)
	}
	ledgerErr := func(err error) {
		if err != nil {
			rep.Errors = append(rep.Errors, "ledger: "+err.Error())
		}
	}

	// Links that are wanted.
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var present, forget []string
	var restore []ledgerRow        // rows of links that stayed as they were
	linked := map[string]string{} // lower-case destination -> destination
	entry := func(w desiredLink) string { return entryKey(w.owner.Kind, w.owner.ID, w.src) }

	// An entry can take over another's path. It must not do so while the other
	// one cannot be linked anew, or that one would be left without any link.
	unmade := map[string]int{}   // links each entry still waits for
	broken := map[string]bool{} // entries that cannot get all their links
	for _, k := range keys {
		w := want[k]
		unmade[entry(w)]++
		if _, err := os.Stat(a.abs(w.src)); err != nil {
			broken[entry(w)] = true
		}
	}
	// displaced names the entry that would lose its link at k, if it still needs one.
	displaced := func(k string) string {
		r, ok := tracked[k]
		if !ok {
			return ""
		}
		old := entryKey(r.OwnerKind, r.OwnerID, r.Src)
		if old == entry(want[k]) {
			return ""
		}
		if _, wanted := unmade[old]; wanted || rep.failed[old] {
			return old
		}
		return ""
	}
	failed := func(k string) {
		w := want[k]
		broken[entry(w)] = true
		rep.hold(w.owner, w.src, "")
		if plan.fresh[k] {
			forget = append(forget, k) // it was never ours: nothing was created
		} else {
			restore = append(restore, tracked[k]) // the ledger must keep describing what is there
		}
	}
	link := func(k string) {
		w := want[k]
		unmade[entry(w)]--
		ours := func() bool { _, ok := tracked[k]; return ok || a.sameAsAny(k, plan.remove) }
		if !a.ensureLink(w, ours, lim, &rep) {
			failed(k)
			return
		}
		linked[strings.ToLower(k)] = k
		if plan.pending[k] {
			present = append(present, k)
		}
	}
	for queue := keys; len(queue) > 0; {
		var waiting []string
		for _, k := range queue {
			switch old := displaced(k); {
			case old == "":
				link(k)
			case broken[old] || rep.failed[old]:
				unmade[entry(want[k])]--
				rep.Errors = append(rep.Errors, want[k].origin+": "+k+" stays until its present owner can be linked elsewhere")
				failed(k)
			case unmade[old] == 0:
				link(k)
			default:
				waiting = append(waiting, k)
			}
		}
		if len(waiting) == len(queue) {
			// Entries swapping paths wait for each other; all their sources exist.
			for _, k := range waiting {
				link(k)
			}
			break
		}
		queue = waiting
	}

	// Links that are no longer wanted.
	held := 0
	for _, r := range plan.remove {
		rel, err := cleanRel(r.Dest)
		if err != nil || rel == "" {
			forget = append(forget, r.Dest)
			continue
		}
		p := a.abs(rel)
		if !isSymlink(p) {
			forget = append(forget, r.Dest) // already gone, or replaced by something that isn't ours
			continue
		}
		// On a filesystem that ignores case, a renamed link can be the new one.
		if now, ok := linked[strings.ToLower(r.Dest)]; ok && a.sameEntry(r.Dest, now) {
			forget = append(forget, r.Dest)
			continue
		}
		if rep.holds(r) {
			present = append(present, r.Dest)
			held++
			rep.Kept++
			continue
		}
		if err := os.Remove(p); err != nil {
			rep.Errors = append(rep.Errors, "remove "+r.Dest+": "+shortErr(err))
			continue // stays "removing" and is retried next time
		}
		rep.Removed++
		forget = append(forget, r.Dest)
		if levels := pruneDepth(rel, d.Shows); strings.Count(rel, "/") > levels {
			pruneEmpty(filepath.Dir(p), levels)
		}
	}
	if held > 0 {
		rep.Errors = append(rep.Errors, fmt.Sprintf("%d old link(s) left in place until the replacement can be created", held))
	}
	ledgerErr(a.db.restore(restore))
	ledgerErr(a.db.markPresent(present))
	ledgerErr(a.db.forget(forget))
	return rep, nil
}

// sameEntry says whether two destinations are one and the same file on disk.
func (a *App) sameEntry(x, y string) bool {
	sx, errX := os.Lstat(a.abs(x))
	sy, errY := os.Lstat(a.abs(y))
	return errX == nil && errY == nil && os.SameFile(sx, sy)
}

// sameAsAny says whether dest is one of these tracked links under another spelling.
func (a *App) sameAsAny(dest string, rows []ledgerRow) bool {
	return slices.ContainsFunc(rows, func(r ledgerRow) bool {
		return strings.EqualFold(r.Dest, dest) && a.sameEntry(r.Dest, dest)
	})
}

// isBroken says whether the target of the symlink p does not exist. Any other
// error, such as a permission problem, does not count.
func isBroken(p string) bool {
	_, err := os.Stat(p)
	return errors.Is(err, os.ErrNotExist)
}

// ensureLink makes sure one wanted link exists and points at its source. It
// reports what went wrong in rep and returns whether the link is in place. A
// symlink that points elsewhere is only replaced if ours says we created it, or
// if it is broken.
func (a *App) ensureLink(w desiredLink, ours func() bool, lim Limits, rep *Report) bool {
	linkAbs := a.abs(w.dest)
	targetAbs := a.abs(w.src)
	warn := func(err error) { rep.Errors = append(rep.Errors, w.dest+": "+shortErr(err)) }

	if _, err := os.Stat(targetAbs); err != nil {
		rep.Errors = append(rep.Errors, "source missing: "+w.src)
		return false
	}
	rel, err := filepath.Rel(filepath.Dir(linkAbs), targetAbs)
	if err != nil {
		warn(err)
		return false
	}
	if len(rel) > lim.Path {
		rep.Errors = append(rep.Errors, fmt.Sprintf("%s: link target is %d bytes, limit %d (%d over)",
			w.dest, len(rel), lim.Path, len(rel)-lim.Path))
		return false
	}

	if st, err := os.Lstat(linkAbs); err == nil {
		if st.Mode()&os.ModeSymlink == 0 {
			rep.Errors = append(rep.Errors, w.dest+" exists and is not a symlink; left untouched")
			return false
		}
		if cur, err := os.Readlink(linkAbs); err == nil && cur == rel {
			rep.Kept++
			return true
		}
		if !isBroken(linkAbs) && !ours() {
			rep.Errors = append(rep.Errors, w.dest+" is a symlink that MediaBind did not create; left untouched")
			return false
		}
		// Made beside it and renamed over it, so a failure leaves the old link.
		tmp := filepath.Join(filepath.Dir(linkAbs), ".mediabind-link.tmp")
		if isSymlink(tmp) {
			os.Remove(tmp)
		}
		if err := symlinkFn(rel, tmp); err != nil {
			warn(err)
			return false
		}
		if err := os.Rename(tmp, linkAbs); err != nil {
			os.Remove(tmp)
			warn(err)
			return false
		}
		rep.Created++
		return true
	} else if !errors.Is(err, os.ErrNotExist) {
		warn(err)
		return false
	}

	// Folders created for a link that then fails are removed again, so a failure
	// leaves nothing behind. Folders that were already there are never touched.
	created, err := mkdirAllTracked(filepath.Dir(linkAbs))
	if err != nil {
		warn(err)
		return false
	}
	if err := symlinkFn(rel, linkAbs); err != nil {
		removeEmpty(created)
		warn(err)
		return false
	}
	rep.Created++
	return true
}

const lostLedgerNotice = "The link ledger is empty although an earlier configuration would have created links; " +
	"this is probably a new database volume. Existing links that match the configuration were taken over, " +
	"but links of shows or movies that were removed from it earlier can no longer be cleaned up."

// lostLedger reports whether the ledger is empty although the saved
// configuration says links should exist.
func (a *App) lostLedger(prev Doc) bool {
	n, err := a.db.Count()
	if err != nil || n > 0 {
		return false
	}
	var scratch Report
	return len(a.desired(prev, &scratch)) > 0
}

// ------------------------------------------------------------ handlers ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (a *App) handleGet(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d, err := a.load()
	if err != nil {
		fail(w, 500, err)
		return
	}
	rev, err := a.revision()
	if err != nil {
		fail(w, 500, err)
		return
	}
	lim := a.lim()
	writeJSON(w, 200, map[string]any{
		"revision": rev,
		"shows": d.Shows, "movies": d.Movies, "formats": d.Formats,
		"qualities":  qualities,
		"idPrefixes": map[string][]string{"show": showIDPrefixes, "movie": movieIDPrefixes},
		"limits":     map[string]int{"name": lim.Name, "path": lim.Path},
	})
}

func (a *App) handleApply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision string  `json:"revision"`
		Shows    []Show  `json:"shows"`
		Movies   []Movie `json:"movies"`
		Formats  Formats `json:"formats"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, 400, fmt.Errorf("bad request: %w", err))
		return
	}
	doc := normalize(tidy(Doc{Shows: in.Shows, Movies: in.Movies, Formats: in.Formats}))
	if errs := validate(doc); len(errs) > 0 {
		writeJSON(w, 400, map[string]any{"error": "Fix these problems before applying.", "errors": errs})
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	rev, err := a.revision()
	if err != nil {
		fail(w, 500, err)
		return
	}
	if in.Revision != rev {
		fail(w, http.StatusConflict, errors.New(staleMessage))
		return
	}
	prev, err := a.load()
	if err != nil {
		fail(w, 500, err)
		return
	}
	notice := ""
	if a.lostLedger(prev) {
		notice = lostLedgerNotice
	}
	rep, err := a.sync(doc)
	if err != nil {
		fail(w, 500, err)
		return
	}
	rep.Notice = notice
	if err := a.save(doc); err != nil {
		fail(w, 500, fmt.Errorf("saving %s: %w", dataFileName, err))
		return
	}
	// The UI shows the first few problems; the log has all of them.
	for _, e := range rep.Errors {
		log.Printf("apply: %s", e)
	}
	if rev, err = a.revision(); err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"revision": rev,
		"shows": doc.Shows, "movies": doc.Movies, "formats": doc.Formats, "report": rep,
	})
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	// No details: this endpoint is open.
	if err := a.db.Ping(); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

type previewPart struct {
	Value     string `json:"value"`
	Error     string `json:"error"`
	Bytes     int    `json:"bytes"`     // size of the value, extension included
	Limit     int    `json:"limit"`     // name limit it has to fit
	Shortened bool   `json:"shortened"` // titles were shortened to fit
}

// handlePreview resolves the formats against samples so the UI can show the
// result (or the error) while the formats are being edited. Names are fitted
// the way Apply fits them.
func (a *App) handlePreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Formats Formats `json:"formats"`
		Show    struct {
			Title        string    `json:"title"`
			Year         int       `json:"year"`
			Quality      string    `json:"quality"`
			SeriesID     [2]string `json:"seriesId"`
			Season       int       `json:"season"`
			Episode      int       `json:"episode"`
			EpisodeTitle string    `json:"episodeTitle"`
			File         string    `json:"file"`
		} `json:"show"`
		Movie struct {
			Title   string    `json:"title"`
			Year    int       `json:"year"`
			Quality string    `json:"quality"`
			MovieID [2]string `json:"movieId"`
			File    string    `json:"file"`
		} `json:"movie"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, 400, fmt.Errorf("bad request: %w", err))
		return
	}
	lim := a.lim()
	// part builds a preview entry; ext is added to file names after fitting.
	part := func(v string, shortened bool, err error, ext string) previewPart {
		if err != nil {
			msg := err.Error()
			if isTooLong(err) {
				msg = "The name " + msg
			}
			return previewPart{Error: msg, Limit: lim.Name}
		}
		v += ext
		return previewPart{Value: v, Bytes: len(v), Limit: lim.Name, Shortened: shortened}
	}
	fallback := func(title *string, year *int, quality, file *string, defFile string) {
		if *title == "" {
			*title = sampleCtx.Title
			if *year == 0 {
				*year = sampleCtx.Year
			}
		}
		if *quality == "" {
			*quality = sampleCtx.Quality
		}
		if !validName(*file) {
			*file = defFile
		}
	}

	// Shows.
	s := in.Show
	fallback(&s.Title, &s.Year, &s.Quality, &s.File, "file.mkv")
	if s.Episode < 1 {
		s.Episode = 1
	}
	if s.Season < 0 {
		s.Season = 0
	}
	if s.EpisodeTitle == "" {
		s.EpisodeTitle = sampleCtx.EpisodeTitle
	}
	ext := path.Ext(s.File)
	sc := nameCtx{
		Title: s.Title, Year: s.Year, Quality: s.Quality, ExternalID: externalID(s.SeriesID),
		Season: s.Season, Episode: s.Episode, EpisodeTitle: s.EpisodeTitle,
		OriginalFile: strings.TrimSuffix(s.File, ext),
	}
	// A three-episode file shows the effect of the multi-episode settings.
	mc := sc
	mc.Episodes = []int{s.Episode, s.Episode + 1, s.Episode + 2}
	mc.Titles = []string{s.EpisodeTitle, "Episode Title 2", "Episode Title 3"}
	mc.EpisodeTitle = strings.Join(mc.Titles, multiTitleSep)

	show := in.Formats.Show
	showFolder, sh1, e1 := resolveFit(show.Folder, scopeShow, sc, nil, lim.Name)
	seasonFolder, sh2, e2 := resolveFit(show.Season, scopeSeason, sc, nil, lim.Name)
	single, sh3, e3 := resolveEpisodeFileFit(show, sc, budgetFor(lim.Name, ext))
	var multi previewPart
	if err := validateMulti(show.MultiEpisode); err != nil {
		multi = previewPart{Error: err.Error(), Limit: lim.Name}
	} else {
		v, sh, err := resolveEpisodeFileFit(show, mc, budgetFor(lim.Name, ext))
		multi = part(v, sh, err, ext)
	}

	// Movies.
	m := in.Movie
	fallback(&m.Title, &m.Year, &m.Quality, &m.File, "movie.mkv")
	mext := path.Ext(m.File)
	movc := nameCtx{
		Title: m.Title, Year: m.Year, Quality: m.Quality, ExternalID: externalID(m.MovieID),
		OriginalFile: strings.TrimSuffix(m.File, mext),
	}
	movieFolder, sh4, e4 := resolveFit(in.Formats.Movie.Folder, scopeMovie, movc, nil, lim.Name)
	movieFile, sh5, e5 := resolveFit(in.Formats.Movie.File, scopeMovie, movc, nil, budgetFor(lim.Name, mext))

	writeJSON(w, 200, map[string]any{
		"movie": map[string]previewPart{
			"folder": part(movieFolder, sh4, e4, ""),
			"file":   part(movieFile, sh5, e5, mext),
		},
		"show": map[string]previewPart{
			"folder":        part(showFolder, sh1, e1, ""),
			"season":        part(seasonFolder, sh2, e2, ""),
			"singleEpisode": part(single, sh3, e3, ext),
			"multiEpisode":  multi,
		},
	})
}

// handleLs lists the files (not directories) inside a directory, naturally
// sorted, so the UI can offer them as a starting point for pasting.
func (a *App) handleLs(w http.ResponseWriter, r *http.Request) {
	rel, err := cleanRel(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, 400, err)
		return
	}
	entries, err := os.ReadDir(a.abs(rel))
	if err != nil {
		fail(w, 404, fmt.Errorf("cannot read %q: %w", rel, errors.Unwrap(err)))
		return
	}
	files := []string{}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || strings.HasPrefix(n, ".") || (rel == "" && n == dataFileName) {
			continue
		}
		files = append(files, n)
	}
	sort.Slice(files, func(i, j int) bool { return naturalLess(files[i], files[j]) })
	writeJSON(w, 200, map[string]any{"files": files})
}

// handleDirs returns directories up to three levels deep for path suggestions.
func (a *App) handleDirs(w http.ResponseWriter, r *http.Request) {
	dirs := []string{}
	filepath.WalkDir(a.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(a.root, p)
		if rel == "." {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		depth := strings.Count(rel, string(filepath.Separator)) + 1
		if depth > 3 || len(dirs) >= 2000 {
			return filepath.SkipDir
		}
		dirs = append(dirs, filepath.ToSlash(rel))
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return naturalLess(dirs[i], dirs[j]) })
	writeJSON(w, 200, map[string]any{"dirs": dirs})
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// naturalLess orders "e2" before "e10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if isDigit(a[i]) && isDigit(b[j]) {
			si, sj := i, j
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			na, nb := strings.TrimLeft(a[si:i], "0"), strings.TrimLeft(b[sj:j], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if a[i] != b[j] {
			return a[i] < b[j]
		}
		i++
		j++
	}
	return len(a)-i < len(b)-j
}
