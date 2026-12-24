package main

import (
	"sort"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestResolve(t *testing.T) {
	c := nameCtx{
		Title: "The Show: Name (2010)", Year: 2010,
		Quality: "WEBDL-1080p", ExternalID: "TvdbId-123",
		Season: 1, Episode: 5, EpisodeTitle: "Pilot", OriginalFile: "orig",
	}
	cases := []struct {
		tmpl  string
		scope int
		want  string
	}{
		{"{Series Title}", scopeShow, "The Show - Name (2010)"},
		{"{Series TitleYear}", scopeShow, "The Show - Name (2010)"},
		{"{Series TitleWithoutYear}", scopeShow, "The Show - Name"},
		{"{Series TitleThe}", scopeShow, "Show - Name, The"},
		{"{Series CleanTitle}", scopeShow, "The Show Name"},
		{"{Series CleanTitleYear}", scopeShow, "The Show Name 2010"},
		{"{Series Year}", scopeShow, "2010"},
		{"{series title}", scopeShow, "the show - name (2010)"},
		{"{SERIES TITLE}", scopeShow, "THE SHOW - NAME (2010)"},
		{"{Series.Title}", scopeShow, "The.Show.-.Name.(2010)"},
		{"{ExternalId}", scopeShow, "TvdbId-123"},
		{"{externalid}", scopeShow, "tvdbid-123"},
		{"{Series Title} [{externalid}]", scopeShow, "The Show - Name (2010) [tvdbid-123]"},
		{"{Quality Full}", scopeShow, "WEBDL-1080p"},
		{"{Series TitleWithoutYear}.", scopeShow, "The Show - Name"},
		{"Season {season}", scopeSeason, "Season 1"},
		{"Season {season:00}", scopeSeason, "Season 01"},
		{"S{season:000}", scopeSeason, "S001"},
		{"S{season:00}E{episode:00} - {Episode Title}", scopeEpisode, "S01E05 - Pilot"},
		{"{Original Filename} {Quality Full}", scopeEpisode, "orig WEBDL-1080p"},
		// Title Case, lowercase and UPPERCASE are the three accepted spellings.
		{"{series titleyear}", scopeShow, "the show - name (2010)"},
		{"{SERIES TITLEYEAR}", scopeShow, "THE SHOW - NAME (2010)"},
		{"{series.title}", scopeShow, "the.show.-.name.(2010)"},
		{"{SERIES.TITLE}", scopeShow, "THE.SHOW.-.NAME.(2010)"},
		{"{EXTERNALID}", scopeShow, "TVDBID-123"},
		{"{quality full}", scopeShow, "webdl-1080p"},
		{"{QUALITY FULL}", scopeShow, "WEBDL-1080P"},
		{"{Season:00}", scopeSeason, "01"},
		{"{SEASON:00}", scopeSeason, "01"},
		{"{Episode:00}", scopeEpisode, "05"},
		{"{EPISODE}", scopeEpisode, "5"},
	}
	for _, tc := range cases {
		got, err := resolve(tc.tmpl, tc.scope, c)
		if err != nil {
			t.Errorf("resolve(%q): unexpected error: %v", tc.tmpl, err)
			continue
		}
		if got != tc.want {
			t.Errorf("resolve(%q) = %q, want %q", tc.tmpl, got, tc.want)
		}
	}
}

func TestResolveErrors(t *testing.T) {
	cases := []struct {
		tmpl  string
		scope int
	}{
		{"{Nope}", scopeEpisode},
		{"{episode}", scopeSeason},    // episode token not allowed in a season format
		{"{season}", scopeShow},       // season token not allowed in a show format
		{"{Episode Title}", scopeShow}, // episode token not allowed in a show format
		{"{season:0x}", scopeSeason},
		{"{season:}", scopeSeason},
		{"{Series Title:00}", scopeShow},
		{"a/b", scopeShow},
		{"a\\b", scopeShow},
		{"   ", scopeShow},
		// Mixed case is not one of the three accepted spellings.
		{"{Series title}", scopeShow},
		{"{series Title}", scopeShow},
		{"{Series.title}", scopeShow},
		{"{ExternalID}", scopeShow},
		{"{SERIES Title}", scopeShow},
		{"{sEASON}", scopeSeason},
		{"{Quality full}", scopeShow},
	}
	for _, tc := range cases {
		if _, err := resolve(tc.tmpl, tc.scope, sampleCtx); err == nil {
			t.Errorf("resolve(%q, scope %d): expected an error", tc.tmpl, tc.scope)
		}
	}
	// A lone brace is plain text, not a token.
	if got, err := resolve("{Series Title", scopeShow, sampleCtx); err != nil || got != "{Series Title" {
		t.Errorf("lone brace: got %q, %v", got, err)
	}
}

func TestNaturalLess(t *testing.T) {
	in := []string{"e10.mkv", "e2.mkv", "E1.mkv", "e02b.mkv"}
	sort.Slice(in, func(i, j int) bool { return naturalLess(in[i], in[j]) })
	want := []string{"E1.mkv", "e2.mkv", "e02b.mkv", "e10.mkv"}
	for i := range want {
		if in[i] != want[i] {
			t.Fatalf("got %v, want %v", in, want)
		}
	}
}

func TestCleanRel(t *testing.T) {
	if got, err := cleanRel("/a//b/"); err != nil || got != "a/b" {
		t.Errorf("cleanRel = %q, %v", got, err)
	}
	if _, err := cleanRel("a/../../b"); err == nil {
		t.Error("expected error for ..")
	}
	if got, _ := cleanRel("  "); got != "" {
		t.Errorf("blank path should be root, got %q", got)
	}
}

func validShow(seasons ...Season) Show {
	return Show{
		ID: "a", Title: "Show", Year: 2010, Path: "tv", Quality: "WEBDL-1080p",
		SeriesID: [2]string{"TvdbId", "123"}, Seasons: seasons,
	}
}

func hasErr(errs []string, sub string) bool {
	for _, e := range errs {
		if strings.Contains(e, sub) {
			return true
		}
	}
	return false
}

func TestValidate(t *testing.T) {
	doc := func(s Show) Doc { return Doc{Shows: []Show{s}, Formats: defaultFormats()} }

	if errs := validate(doc(validShow(Season{ID: 1}, Season{ID: 2}))); len(errs) != 0 {
		t.Errorf("valid doc rejected: %v", errs)
	}
	if errs := validate(doc(validShow(Season{ID: 1}, Season{ID: 1}))); !hasErr(errs, "season 1 appears more than once") {
		t.Errorf("duplicate season not reported: %v", errs)
	}
	if errs := validate(doc(validShow(Season{ID: -1}))); !hasErr(errs, "season number") {
		t.Errorf("negative season not reported: %v", errs)
	}

	bad := validShow()
	bad.Quality = ""
	bad.SeriesID = [2]string{"TvdbId", "abc"} // TvdbId must be digits
	errs := validate(doc(bad))
	if !hasErr(errs, "quality is required") || !hasErr(errs, "must be digits only") {
		t.Errorf("expected quality and series id errors: %v", errs)
	}

	custom := validShow()
	custom.SeriesID = [2]string{"anidb", "x-1"}
	if errs := validate(doc(custom)); len(errs) != 0 {
		t.Errorf("custom prefix rejected: %v", errs)
	}

	d := doc(validShow())
	d.Formats.Show.Season = "{episode}"
	if errs := validate(d); !hasErr(errs, "Season folder format") {
		t.Errorf("bad format not reported: %v", errs)
	}
}

func multiCtx(nums []int, titles ...string) nameCtx {
	return nameCtx{
		Title: "Show", Year: 2010, Season: 1,
		Episode: nums[0], EpisodeTitle: strings.Join(titles, multiTitleSep),
		Episodes: nums, Titles: titles,
	}
}

func TestMultiEpisodeNaming(t *testing.T) {
	with := func(part string, rng bool) ShowFormats {
		f := defaultFormats().Show
		f.MultiEpisode = Multi{Part: part, Range: rng}
		return f
	}
	cases := []struct {
		name string
		f    ShowFormats
		c    nameCtx
		want string
	}{
		{"single episode is unchanged", with(defaultPart, false), multiCtx([]int{1}, "Pilot"), "Show - S01E01 - Pilot"},
		{"two episodes", with(defaultPart, false), multiCtx([]int{1, 2}, "Pilot", "Second"), "Show - S01E01-E02 - Pilot + Second"},
		{"three episodes list all", with(defaultPart, false), multiCtx([]int{1, 2, 3}, "A", "B", "C"), "Show - S01E01-E02-E03 - A + B + C"},
		{"range only", with(defaultPart, true), multiCtx([]int{1, 2, 3}, "A", "B", "C"), "Show - S01E01-E03 - A + B + C"},
		{"range falls back when not consecutive", with(defaultPart, true), multiCtx([]int{1, 3, 4}, "A", "B", "C"), "Show - S01E01-E03-E04 - A + B + C"},
		{"two episodes in range mode", with(defaultPart, true), multiCtx([]int{4, 5}, "A", "B"), "Show - S01E04-E05 - A + B"},
		{"repeat style", with("E{episode:00}", false), multiCtx([]int{1, 2}, "A", "B"), "Show - S01E01E02 - A + B"},
		{"short style", with("-{episode:00}", false), multiCtx([]int{1, 2}, "A", "B"), "Show - S01E01-02 - A + B"},
		{"part keeps a leading space and uses the episode title", with(" & E{episode:00} {Episode Title}", false), multiCtx([]int{1, 2}, "A", "B"), "Show - S01E01 & E02 B - A + B"},
	}
	for _, tc := range cases {
		got, err := resolveEpisodeFile(tc.f, tc.c)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", tc.name, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	// Only the first {episode} token is extended.
	f := defaultFormats().Show
	f.SingleEpisode = "{Series Title} {episode} {episode:00}"
	if got, _ := resolveEpisodeFile(f, multiCtx([]int{1, 2}, "A", "B")); got != "Show 1-E02 01" {
		t.Errorf("first token only: got %q", got)
	}

	// A format without an {episode} token cannot show the range, but still resolves.
	f.SingleEpisode = "{Series Title}"
	if got, err := resolveEpisodeFile(f, multiCtx([]int{1, 2}, "A", "B")); err != nil || got != "Show" {
		t.Errorf("no episode token: got %q, %v", got, err)
	}

	// Combined clean titles.
	f.SingleEpisode = "{Episode CleanTitle}"
	if got, _ := resolveEpisodeFile(f, multiCtx([]int{1, 2}, "Pilot", "Second")); got != "Pilot Second" {
		t.Errorf("clean titles: got %q", got)
	}
}

func TestValidateMulti(t *testing.T) {
	for _, part := range []string{"-E{episode:00}", "E{Episode}", "-{EPISODE:00}", " & {episode}"} {
		if err := validateMulti(Multi{Part: part}); err != nil {
			t.Errorf("validateMulti(%q): %v", part, err)
		}
	}
	for _, part := range []string{"", "   ", "-E", "{Series Title}", "{Season:00}", "-E{nope}", "/{episode}"} {
		if err := validateMulti(Multi{Part: part}); err == nil {
			t.Errorf("validateMulti(%q): expected an error", part)
		}
	}
	d := Doc{Shows: []Show{validShow()}, Formats: defaultFormats()}
	d.Formats.Show.MultiEpisode.Part = "-E"
	if errs := validate(d); !hasErr(errs, "Multi-episode part") {
		t.Errorf("bad part not reported by validate: %v", errs)
	}
}

func ep(enabled bool, title, link string) Episode {
	e := Episode{Enabled: enabled}
	if title != "" {
		e.Title = &title
	}
	if link != "" {
		e.Link = &link
	}
	return e
}

func nums(g fileGroup) []int {
	var out []int
	for _, e := range g.Episodes {
		out = append(out, e.Num)
	}
	return out
}

func TestGroupEpisodes(t *testing.T) {
	groups := groupEpisodes([]Episode{
		ep(true, "A", "a.mkv"),  // 1
		ep(true, "B", "a.mkv"),  // 2
		ep(false, "C", "a.mkv"), // 3: disabled, stays in the group
		ep(true, "D", "a.mkv"),  // 4
		ep(true, "E", "b.mkv"),  // 5
		ep(true, "", ""),        // 6: no link ends the group
		ep(true, "F", "b.mkv"),  // 7: same file again, but not adjacent
		ep(true, "G", ""),       // 8: no link
	})
	if len(groups) != 3 {
		t.Fatalf("got %d groups: %+v", len(groups), groups)
	}
	want := [][]int{{1, 2, 4}, {5}, {7}}
	for i, g := range groups {
		got := nums(g)
		if len(got) != len(want[i]) {
			t.Fatalf("group %d: got episodes %v, want %v", i, got, want[i])
		}
		for j := range got {
			if got[j] != want[i][j] {
				t.Fatalf("group %d: got episodes %v, want %v", i, got, want[i])
			}
		}
	}

	// A group with every row disabled exists but has no episodes (no symlink).
	only := groupEpisodes([]Episode{ep(false, "A", "a.mkv"), ep(false, "B", "a.mkv")})
	if len(only) != 1 || len(only[0].Episodes) != 0 {
		t.Errorf("all-disabled group: %+v", only)
	}
}

func TestMovieTokens(t *testing.T) {
	c := nameCtx{
		Title: "The Movie: Part 1", Year: 1999, Quality: "Bluray-1080p",
		ExternalID: "TmdbId-42", OriginalFile: "orig",
	}
	cases := []struct{ tmpl, want string }{
		{"{Movie Title}", "The Movie - Part 1"},
		{"{Movie TitleThe}", "Movie - Part 1, The"},
		{"{Movie CleanTitle}", "The Movie Part 1"},
		{"{Release Year}", "1999"},
		{"{release year}", "1999"},
		{"{RELEASE YEAR}", "1999"},
		{"{movie title}", "the movie - part 1"},
		{"{Movie Title} ({Release Year})", "The Movie - Part 1 (1999)"},
		{"{Original Filename}", "orig"},
		{"{movie title} ({release year}) [{externalid}] {Quality Full}", "the movie - part 1 (1999) [tmdbid-42] Bluray-1080p"},
		{"{Movie Title:9} ({Release Year})", "The Movi… (1999)"},
	}
	for _, tc := range cases {
		got, err := resolve(tc.tmpl, scopeMovie, c)
		if err != nil || got != tc.want {
			t.Errorf("resolve(%q) = %q, %v; want %q", tc.tmpl, got, err, tc.want)
		}
	}

	// Show tokens are not available to movies, and movie tokens not to shows.
	// {Movie TitleYear} and friends are not Radarr tokens, so they do not exist.
	for _, tmpl := range []string{
		"{Series Title}", "{Series Year}", "{Season}", "{Episode Title}", "{Episode}",
		"{Movie TitleYear}", "{Movie TitleWithoutYear}", "{Movie CleanTitleYear}", "{Movie Year}",
	} {
		if _, err := resolve(tmpl, scopeMovie, c); err == nil {
			t.Errorf("movie format accepted %q", tmpl)
		}
	}
	for _, scope := range []int{scopeShow, scopeSeason, scopeEpisode} {
		for _, tmpl := range []string{"{Movie Title}", "{Release Year}"} {
			if _, err := resolve(tmpl, scope, c); err == nil {
				t.Errorf("show scope %d accepted %s", scope, tmpl)
			}
		}
	}
}

func TestEmptyExternalID(t *testing.T) {
	c := nameCtx{Title: "Show", Year: 2010, Quality: "WEBDL-1080p"}
	cases := []struct{ tmpl, want string }{
		{"{Series TitleYear} [{ExternalId}]", "Show (2010)"},
		{"{Series Title} ({ExternalId}) - {Quality Full}", "Show - WEBDL-1080p"},
		{"{Series Title} {{ExternalId}}", "Show"},
		{"{ExternalId}", ""},
	}
	for _, tc := range cases {
		got, err := resolve(tc.tmpl, scopeShow, c)
		if tc.want == "" {
			if err == nil {
				t.Errorf("resolve(%q) = %q, expected an empty-name error", tc.tmpl, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("resolve(%q) = %q, %v; want %q", tc.tmpl, got, err, tc.want)
		}
	}

	c.ExternalID = "TvdbId-1"
	if got, _ := resolve("{Series Title} [{ExternalId}]", scopeShow, c); got != "Show [TvdbId-1]" {
		t.Errorf("with an id: got %q", got)
	}
}

func TestExternalIDValidation(t *testing.T) {
	doc := func(s Show) Doc { return Doc{Shows: []Show{s}, Formats: defaultFormats()} }
	try := func(id [2]string) []string {
		s := validShow()
		s.SeriesID = id
		return validate(doc(s))
	}
	if errs := try([2]string{"TvdbId", ""}); len(errs) != 0 {
		t.Errorf("an empty id must be allowed: %v", errs)
	}
	if errs := try([2]string{"", ""}); len(errs) != 0 {
		t.Errorf("no id at all must be allowed: %v", errs)
	}
	if errs := try([2]string{"", "123"}); !hasErr(errs, "prefix is required") {
		t.Errorf("id without prefix: %v", errs)
	}
	if errs := try([2]string{"ImdbId", "123"}); !hasErr(errs, "ImdbId must look like") {
		t.Errorf("bad imdb id: %v", errs)
	}
	if errs := try([2]string{"ImdbId", "tt0123456"}); len(errs) != 0 {
		t.Errorf("good imdb id rejected: %v", errs)
	}
	if errs := try([2]string{"bad prefix", "1"}); !hasErr(errs, "prefix may contain only") {
		t.Errorf("bad prefix: %v", errs)
	}
}

func validMovie() Movie {
	return Movie{
		ID: "m1", Title: "Movie", Year: 2010, Path: "movies", Quality: "WEBDL-1080p",
		MovieID: [2]string{"TmdbId", ""}, Enabled: true, Link: "downloads/m/movie.mkv",
	}
}

func TestValidateMovie(t *testing.T) {
	doc := func(m Movie) Doc { return Doc{Movies: []Movie{m}, Formats: defaultFormats()} }
	if errs := validate(doc(validMovie())); len(errs) != 0 {
		t.Fatalf("valid movie rejected: %v", errs)
	}

	cases := []struct {
		name   string
		mutate func(*Movie)
		want   string
	}{
		{"title", func(m *Movie) { m.Title = "" }, "title is required"},
		{"year", func(m *Movie) { m.Year = 0 }, "year is required"},
		{"quality", func(m *Movie) { m.Quality = "" }, "quality is required"},
		{"unknown quality", func(m *Movie) { m.Quality = "VHS" }, "unknown quality"},
		{"path", func(m *Movie) { m.Path = "" }, "path is required"},
		{"link when enabled", func(m *Movie) { m.Link = "" }, "link path is required"},
		{"link with ..", func(m *Movie) { m.Link = "../x.mkv" }, "'..'"},
		{"movie id", func(m *Movie) { m.MovieID = [2]string{"TmdbId", "abc"} }, "must be digits only"},
	}
	for _, tc := range cases {
		m := validMovie()
		tc.mutate(&m)
		if errs := validate(doc(m)); !hasErr(errs, tc.want) {
			t.Errorf("%s: expected %q in %v", tc.name, tc.want, errs)
		}
	}

	// A disabled movie does not need a link, and the movie id is optional.
	m := validMovie()
	m.Enabled, m.Link = false, ""
	if errs := validate(doc(m)); len(errs) != 0 {
		t.Errorf("disabled movie without a link rejected: %v", errs)
	}

	dup := Doc{Movies: []Movie{validMovie(), validMovie()}, Formats: defaultFormats()}
	if errs := validate(dup); !hasErr(errs, "duplicate internal id") {
		t.Errorf("duplicate id not reported: %v", errs)
	}

	d := doc(validMovie())
	d.Formats.Movie.File = "{Series Title}"
	if errs := validate(d); !hasErr(errs, "Movie file format") {
		t.Errorf("bad movie format not reported: %v", errs)
	}
}

func epAt(source int, e Episode) Episode {
	e.Source = source
	return e
}

func TestGroupEpisodesBySource(t *testing.T) {
	// The same name in two folders is two different files.
	g := groupEpisodes([]Episode{
		epAt(0, ep(true, "A", "e.mkv")),
		epAt(1, ep(true, "B", "e.mkv")),
	})
	if len(g) != 2 || g[0].Source != 0 || g[1].Source != 1 {
		t.Fatalf("different sources must not be grouped: %+v", g)
	}

	// The same file in the same folder is one file covering two episodes.
	g = groupEpisodes([]Episode{
		epAt(1, ep(true, "A", "e.mkv")),
		epAt(1, ep(true, "B", "e.mkv")),
	})
	if len(g) != 1 || len(g[0].Episodes) != 2 || g[0].Source != 1 {
		t.Fatalf("same source must be grouped: %+v", g)
	}
}

func TestValidateLinkPaths(t *testing.T) {
	doc := func(paths []string, eps ...Episode) Doc {
		return Doc{
			Shows:   []Show{validShow(Season{ID: 1, LinkPaths: paths, Episodes: eps})},
			Formats: defaultFormats(),
		}
	}
	one := ep(true, "A", "a.mkv")

	bad := []struct {
		name string
		doc  Doc
		want string
	}{
		{"duplicate path", doc([]string{"a", "a/"}, one), "appears more than once"},
		{"source out of range", doc([]string{"a"}, epAt(2, one)), "does not exist"},
		{"negative source", doc([]string{"a"}, epAt(-1, one)), "does not exist"},
		{"no paths at all", doc(nil, one), "does not exist"},
		{"blank path in use", doc([]string{""}, one), "is required"},
		{"parent path", doc([]string{"../x"}, one), "'..'"},
	}
	for _, tc := range bad {
		if errs := validate(tc.doc); !hasErr(errs, tc.want) {
			t.Errorf("%s: expected %q in %v", tc.name, tc.want, errs)
		}
	}

	good := map[string]Doc{
		"two paths, both used":    doc([]string{"a", "b"}, one, epAt(1, ep(true, "B", "b.mkv"))),
		"blank path nobody uses":  doc([]string{"a", ""}, one),
		"no episodes":             doc([]string{""}),
		"only a disabled episode": doc([]string{}, ep(false, "A", "a.mkv")),
	}
	for name, d := range good {
		if errs := validate(d); len(errs) != 0 {
			t.Errorf("%s: unexpected errors %v", name, errs)
		}
	}
}

// ----------------------------------------------------- truncation and fitting ---

func TestTruncationToken(t *testing.T) {
	c := nameCtx{Title: "A Very Long Show Title", Year: 2010, ExternalID: "TvdbId-1"}
	cases := []struct{ tmpl, want string }{
		{"{Series Title:10}", "A Very Lo…"},
		{"{Series Title:22}", "A Very Long Show Title"}, // exactly fits
		{"{Series Title:50}", "A Very Long Show Title"},
		{"{Series Title:1}", "…"},
		{"{series title:10}", "a very lo…"},
		{"{Series TitleYear:10}", "A Very Lo… (2010)"}, // the year is not part of the cut
		{"{Series Title:10} [{ExternalId}]", "A Very Lo… [TvdbId-1]"},
	}
	for _, tc := range cases {
		got, err := resolve(tc.tmpl, scopeShow, c)
		if err != nil || got != tc.want {
			t.Errorf("resolve(%q) = %q, %v; want %q", tc.tmpl, got, err, tc.want)
		}
	}

	// The length counts characters, not bytes.
	cjk := nameCtx{Title: "日本語のタイトルです"}
	if got, _ := resolve("{Series Title:5}", scopeShow, cjk); got != "日本語の…" {
		t.Errorf("cjk: got %q", got)
	}

	for _, tmpl := range []string{
		"{Series Title:0}", "{Series Title:x}", "{Series Title:-3}", "{Series Title:}", "{Series Title:00}",
		"{Quality Full:5}", "{ExternalId:5}", "{Series Year:4}", // these cannot be shortened
	} {
		if _, err := resolve(tmpl, scopeShow, c); err == nil {
			t.Errorf("resolve(%q): expected an error", tmpl)
		}
	}
}

func TestFitNames(t *testing.T) {
	long := func(n int, s string) string { return strings.Repeat(s, n) }
	episode := defaultFormats().Show.SingleEpisode // {Series Title} - S{season:00}E{episode:00} - {Episode Title}
	base := nameCtx{Title: "Show", Year: 2010, Season: 1, Episode: 1}

	// Fits: untouched.
	c := base
	c.EpisodeTitle = "Pilot"
	got, fitted, err := resolveFit(episode, scopeEpisode, c, nil, 251)
	if err != nil || fitted || got != "Show - S01E01 - Pilot" {
		t.Errorf("fits: %q %v %v", got, fitted, err)
	}

	// The episode title is shortened first, to exactly the room that is left.
	c.EpisodeTitle = long(300, "e")
	got, fitted, err = resolveFit(episode, scopeEpisode, c, nil, 251)
	if err != nil || !fitted || len(got) != 251 || !strings.HasPrefix(got, "Show - S01E01 - ") || !strings.HasSuffix(got, "…") {
		t.Errorf("episode title: %d bytes %q %v %v", len(got), got, fitted, err)
	}

	// The series title is shortened when the episode title is already short.
	c = nameCtx{Title: long(300, "S"), Season: 1, Episode: 1, EpisodeTitle: "Pilot"}
	got, fitted, err = resolveFit("{Series Title} - {Episode Title}", scopeEpisode, c, nil, 255)
	if err != nil || !fitted || len(got) != 255 || !strings.HasSuffix(got, " - Pilot") {
		t.Errorf("series title: %d bytes %v %v", len(got), fitted, err)
	}

	// Both are long: the episode title goes down to its floor first.
	c.EpisodeTitle = long(300, "e")
	got, fitted, err = resolveFit("{Series Title} - {Episode Title}", scopeEpisode, c, nil, 255)
	if err != nil || !fitted || len(got) > 255 || !strings.HasSuffix(got, "…") {
		t.Errorf("both: %d bytes %v %v", len(got), fitted, err)
	}

	// The year is never cut.
	c = nameCtx{Title: long(300, "T"), Year: 2010}
	got, fitted, err = resolveFit("{Series TitleYear}", scopeShow, c, nil, 255)
	if err != nil || !fitted || len(got) != 255 || !strings.HasSuffix(got, " (2010)") {
		t.Errorf("year: %d bytes %.40q %v %v", len(got), got, fitted, err)
	}

	// Cutting never splits a character.
	c = nameCtx{Title: "Show", EpisodeTitle: long(100, "映")} // 300 bytes
	got, fitted, err = resolveFit("{Episode Title}", scopeEpisode, c, nil, 100)
	if err != nil || !fitted || !utf8.ValidString(got) || got != long(32, "映")+"…" {
		t.Errorf("multibyte: %q (%d bytes) %v %v", got, len(got), fitted, err)
	}

	// A long multi-episode title is cut as a whole; the episode numbers stay.
	mc := multiCtx([]int{1, 2}, long(200, "a"), long(200, "b"))
	got, fitted, err = resolveEpisodeFileFit(defaultFormats().Show, mc, 251)
	if err != nil || !fitted || len(got) > 251 || !strings.HasPrefix(got, "Show - S01E01-E02 - ") {
		t.Errorf("multi-episode: %d bytes %.40q %v %v", len(got), got, fitted, err)
	}

	// Nothing to shorten, or not enough: a clear error with the numbers.
	_, _, err = resolveFit(long(300, "a")+"{Series Title}", scopeShow, nameCtx{Title: "Show"}, nil, 255)
	if !isTooLong(err) || !strings.Contains(err.Error(), "is 304 bytes, limit 255 (49 over)") || strings.Contains(err.Error(), "even after") {
		t.Errorf("unfittable: %v", err)
	}
	_, _, err = resolveFit(long(300, "a")+"{Series Title}", scopeShow, nameCtx{Title: long(300, "S")}, nil, 255)
	if !isTooLong(err) || !strings.Contains(err.Error(), "even after shortening titles") {
		t.Errorf("unfittable after shortening: %v", err)
	}

	// Without a budget nothing is shortened.
	c = nameCtx{Title: long(400, "x")}
	if got, fitted, err := resolveFit("{Series Title}", scopeShow, c, nil, 0); err != nil || fitted || len(got) != 400 {
		t.Errorf("no budget: %d %v %v", len(got), fitted, err)
	}
}

func destOfLen(n int) string {
	s := strings.Repeat(strings.Repeat("a", 100)+"/", 60)[:n]
	if strings.HasSuffix(s, "/") {
		s = s[:n-1] + "a"
	}
	return s
}

func TestLengthLimits(t *testing.T) {
	lim := Limits{Name: 255, Path: 4095}
	for _, dest := range []string{
		"tv/Show/Season 01/ep.mkv",
		strings.Repeat("a", 255),
		"x/" + strings.Repeat("映", 85), // 255 bytes
	} {
		if err := lim.check(5, dest); err != nil {
			t.Errorf("check(%.30q): %v", dest, err)
		}
	}
	for _, tc := range []struct{ dest, want string }{
		{strings.Repeat("a", 256), "256 bytes, limit 255 (1 over)"},
		{"x/" + strings.Repeat("映", 86), "258 bytes, limit 255 (3 over)"},
	} {
		if err := lim.check(5, tc.dest); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("check(%.30q): got %v, want %q", tc.dest, err, tc.want)
		}
	}

	// The whole path counts the data directory too: 5 bytes + "/" + dest.
	if err := lim.check(5, destOfLen(4089)); err != nil {
		t.Errorf("4095 bytes must fit: %v", err)
	}
	if err := lim.check(5, destOfLen(4090)); err == nil || !strings.Contains(err.Error(), "path is 4096 bytes, limit 4095 (1 over)") {
		t.Errorf("4096 bytes must not fit: %v", err)
	}

	// A zero Limits means the defaults.
	if err := (Limits{}).check(5, strings.Repeat("a", 256)); err == nil {
		t.Error("zero limits must use the defaults")
	}
}

func TestLoadLimits(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MAX_NAME_BYTES", "")
	t.Setenv("MAX_PATH_BYTES", "")
	if l := loadLimits(dir); l.Name < 1 || l.Name > 255 || l.Path != 4095 {
		t.Errorf("defaults: %+v", l)
	}

	// The variables can only lower the limits.
	t.Setenv("MAX_NAME_BYTES", "100")
	t.Setenv("MAX_PATH_BYTES", "260")
	if l := loadLimits(dir); l.Name > 100 || l.Path != 260 {
		t.Errorf("lowered: %+v", l)
	}
	t.Setenv("MAX_NAME_BYTES", "9999")
	t.Setenv("MAX_PATH_BYTES", "9999")
	if l := loadLimits(dir); l.Name > 255 || l.Path != 4095 {
		t.Errorf("raising must not work: %+v", l)
	}
	t.Setenv("MAX_NAME_BYTES", "abc")
	t.Setenv("MAX_PATH_BYTES", "5") // below the minimum
	if l := loadLimits(dir); l.Name > 255 || l.Path != 4095 {
		t.Errorf("invalid values must be ignored: %+v", l)
	}
}

func TestValidateQuality(t *testing.T) {
	doc := func(se Season) Doc {
		return Doc{Shows: []Show{validShow(se)}, Formats: defaultFormats()}
	}
	episode := func(quality string) Episode {
		return Episode{Enabled: true, Title: str("A"), Link: str("a.mkv"), Quality: quality}
	}
	season := func(quality string, eps ...Episode) Season {
		return Season{ID: 1, Quality: quality, LinkPaths: []string{"a"}, Episodes: eps}
	}

	// Both overrides are optional.
	for name, se := range map[string]Season{
		"none":    season("", episode("")),
		"season":  season("Bluray-1080p", episode("")),
		"episode": season("", episode("DVD")),
		"both":    season("Bluray-1080p", episode("DVD")),
	} {
		if errs := validate(doc(se)); len(errs) != 0 {
			t.Errorf("%s: unexpected errors %v", name, errs)
		}
	}
	if errs := validate(doc(season("VHS", episode("")))); !hasErr(errs, "unknown quality") {
		t.Errorf("bad season quality: %v", errs)
	}
	if errs := validate(doc(season("", episode("VHS")))); !hasErr(errs, "unknown episode quality") {
		t.Errorf("bad episode quality: %v", errs)
	}
}

func TestNamesHaveNoControlCharactersOrLeadingDots(t *testing.T) {
	for title, want := range map[string]string{
		".hack//Sign": "hack--Sign", "A\tB\nC": "A B C", "A\x01B\x7fC": "ABC", "...And Justice": "And Justice",
	} {
		c := sampleCtx
		c.Title = title
		got, err := resolve("{Movie Title}", scopeMovie, c)
		if err != nil || got != want {
			t.Errorf("%q: got %q (%v), want %q", title, got, err, want)
		}
	}
}
