package main

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Formats are the naming templates used to assemble link paths:
//
//	shows:  <show path>/<show folder>/<season folder>/<episode file><ext>
//	movies: <movie path>/<movie folder>/<movie file><ext>
//
// They use a subset of Sonarr's (and Radarr's) file name tokens.
type Formats struct {
	Movie MovieFormats `json:"movie"`
	Show  ShowFormats  `json:"show"`
}

type MovieFormats struct {
	Folder string `json:"folder"`
	File   string `json:"file"`
}

type ShowFormats struct {
	Folder        string `json:"folder"`
	Season        string `json:"season"`
	SingleEpisode string `json:"singleEpisode"`
	MultiEpisode  Multi  `json:"multiEpisode"`
}

// Multi controls how a file that covers several episodes is named. The single
// episode format is resolved for the first episode, then Part is appended
// directly after the first {episode} token once for every further episode.
type Multi struct {
	Part  string `json:"part"`
	Range bool   `json:"range"` // append only the last episode when they are consecutive
}

const (
	multiTitleSep = " + "
	defaultPart   = "-E{episode:00}"

	// ellipsis marks a shortened title. It is not "...": a trailing dot would be
	// removed again by the cleanup that Windows readers need.
	ellipsis = "…"
	// A title is not shortened below this many bytes before the next group of
	// titles is shortened.
	fitFloor = 12
)

func defaultFormats() Formats {
	return Formats{
		Movie: MovieFormats{
			Folder: "{Movie Title} ({Release Year})",
			File:   "{Movie Title} ({Release Year}) {Quality Full}",
		},
		Show: ShowFormats{
			Folder:        "{Series TitleYear}",
			Season:        "Season {season:00}",
			SingleEpisode: "{Series Title} - S{season:00}E{episode:00} - {Episode Title}",
			MultiEpisode:  Multi{Part: defaultPart},
		},
	}
}

func (f Formats) withDefaults() Formats {
	d := defaultFormats()
	fill := func(v *string, def string) {
		if strings.TrimSpace(*v) == "" {
			*v = def
		}
	}
	fill(&f.Movie.Folder, d.Movie.Folder)
	fill(&f.Movie.File, d.Movie.File)
	fill(&f.Show.Folder, d.Show.Folder)
	fill(&f.Show.Season, d.Show.Season)
	fill(&f.Show.SingleEpisode, d.Show.SingleEpisode)
	fill(&f.Show.MultiEpisode.Part, d.Show.MultiEpisode.Part)
	return f
}

// Scopes say where a token may be used. A format is resolved for exactly one
// scope, and a token is allowed when its scopes include it.
const (
	scopeShow    = 1 << iota // show folder
	scopeSeason              // season folder
	scopeEpisode             // episode file
	scopeMovie               // movie folder and movie file

	scopesSeries = scopeShow | scopeSeason | scopeEpisode
	scopesAll    = scopesSeries | scopeMovie
)

type nameCtx struct {
	Title        string
	Year         int
	Quality      string
	ExternalID   string // prefix and id, for example TvdbId-12345; empty when not set
	Season       int
	Episode      int
	EpisodeTitle string
	OriginalFile string // link file name without extension

	// Set for a file that covers several episodes. Episode is then the first
	// one and EpisodeTitle the titles joined with multiTitleSep.
	Episodes []int
	Titles   []string // parallel to Episodes
}

// externalID joins a [prefix, id] pair, or returns "" when there is no id.
func externalID(id [2]string) string {
	switch {
	case id[1] == "":
		return ""
	case id[0] == "":
		return id[1]
	}
	return id[0] + "-" + id[1]
}

type token struct {
	scopes  int
	numeric bool
	// shrink says whether, and in which order, a token may be shortened when a
	// name is too long: 1 first, then 2, then 3. 0 means never. Only shrinkable
	// tokens accept a length, as in {Episode Title:40}.
	shrink int
	str    func(nameCtx) string
	suffix func(nameCtx) string // fixed text after the shortenable part, for example " (2010)"
	num    func(nameCtx) int
}

var (
	yearSuffix  = regexp.MustCompile(`\s*\((\d{4})\)\s*$`)
	leadingArt  = regexp.MustCompile(`^(?i:(the|an|a))\s+(.+)$`)
	tokenRe     = regexp.MustCompile(`\{([^{}]+)\}`)
	emptyGroups = regexp.MustCompile(`\s*(?:\[\]|\(\)|\{\})`)
	fsReplacer  = strings.NewReplacer(
		": ", " - ", ":", "-", "/", "-", "\\", "-",
		"*", "", "?", "", "\"", "", "<", "", ">", "", "|", "", "\x00", "",
	)
	sepReplacer = strings.NewReplacer(".", " ", "-", " ", "_", " ")
)

func titleNoYear(c nameCtx) string {
	return strings.TrimSpace(yearSuffix.ReplaceAllString(c.Title, ""))
}

func cleanTitle(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func yearOrEmpty(y int) string {
	if y > 0 {
		return fmt.Sprint(y)
	}
	return ""
}

// titleForms are the title tokens: all of them as "Series ...", and the ones
// Radarr has as "Movie ..." (movie: true). The year is a fixed suffix, so
// shortening a title never cuts the year.
var titleForms = []struct {
	name   string
	str    func(nameCtx) string
	suffix func(nameCtx) string
	fixed  bool // never shortened
	movie  bool // also offered for movies
}{
	{name: "Title", str: func(c nameCtx) string { return c.Title }, movie: true},
	{name: "TitleYear", str: titleNoYear, suffix: func(c nameCtx) string {
		if c.Year > 0 {
			return fmt.Sprintf(" (%d)", c.Year)
		}
		return ""
	}},
	{name: "TitleWithoutYear", str: titleNoYear},
	{name: "TitleThe", str: func(c nameCtx) string { return leadingArt.ReplaceAllString(titleNoYear(c), "$2, $1") }, movie: true},
	{name: "CleanTitle", str: func(c nameCtx) string { return cleanTitle(titleNoYear(c)) }, movie: true},
	{name: "CleanTitleYear", str: func(c nameCtx) string { return cleanTitle(titleNoYear(c)) }, suffix: func(c nameCtx) string {
		if c.Year > 0 {
			return fmt.Sprintf(" %d", c.Year)
		}
		return ""
	}},
	{name: "Year", str: func(c nameCtx) string { return yearOrEmpty(c.Year) }, fixed: true},
}

type tokenDef struct {
	name string // Title Case spelling
	t    token
}

// tokenDefs lists the supported tokens in display order.
var tokenDefs = buildTokenDefs()

func buildTokenDefs() []tokenDef {
	var defs []tokenDef
	for _, p := range []struct {
		prefix string
		scopes int
		movies bool
	}{{"Series", scopesSeries, false}, {"Movie", scopeMovie, true}} {
		for _, f := range titleForms {
			if p.movies && !f.movie {
				continue
			}
			t := token{scopes: p.scopes, str: f.str, suffix: f.suffix, shrink: 2}
			if f.fixed {
				t.shrink = 0
			}
			defs = append(defs, tokenDef{p.prefix + " " + f.name, t})
		}
	}
	return append(defs,
		tokenDef{"Release Year", token{scopes: scopeMovie, str: func(c nameCtx) string { return yearOrEmpty(c.Year) }}},
		tokenDef{"ExternalId", token{scopes: scopesAll, str: func(c nameCtx) string { return c.ExternalID }}},
		tokenDef{"Quality Full", token{scopes: scopesAll, str: func(c nameCtx) string { return c.Quality }}},
		tokenDef{"Season", token{scopes: scopeSeason | scopeEpisode, numeric: true, num: func(c nameCtx) int { return c.Season }}},
		tokenDef{"Episode", token{scopes: scopeEpisode, numeric: true, num: func(c nameCtx) int { return c.Episode }}},
		tokenDef{"Episode Title", token{scopes: scopeEpisode, shrink: 1, str: func(c nameCtx) string { return c.EpisodeTitle }}},
		tokenDef{"Episode CleanTitle", token{scopes: scopeEpisode, shrink: 1, str: func(c nameCtx) string { return cleanTitle(c.EpisodeTitle) }}},
		tokenDef{"Original Filename", token{scopes: scopeEpisode | scopeMovie, shrink: 3, str: func(c nameCtx) string { return c.OriginalFile }}},
	)
}

type caseMode int

const (
	caseAsIs  caseMode = iota // Title Case token name: value as is
	caseLower                 // lowercase token name: value lowercased
	caseUpper                 // UPPERCASE token name: value uppercased
)

type tokenForm struct {
	t    token
	mode caseMode
}

// tokenForms holds exactly three accepted spellings per token: Title Case (the
// name in tokenDefs), lowercase and UPPERCASE. Matching is case sensitive, so
// any other mix of cases is not a token.
var tokenForms = func() map[string]tokenForm {
	m := map[string]tokenForm{}
	for _, d := range tokenDefs {
		m[d.name] = tokenForm{d.t, caseAsIs}
		m[strings.ToLower(d.name)] = tokenForm{d.t, caseLower}
		m[strings.ToUpper(d.name)] = tokenForm{d.t, caseUpper}
	}
	return m
}()

func available(scope int) string {
	var names []string
	for _, d := range tokenDefs {
		if d.t.scopes&scope == 0 {
			continue
		}
		n := d.name
		if d.t.numeric {
			n += ":00"
		}
		names = append(names, "{"+n+"}")
	}
	return strings.Join(names, " ")
}

// piece is a part of an expanded template: literal text, or a token's value.
// A shrinkable token keeps its shortenable part in base and the fixed rest in
// tail, so a name that is too long can be fitted without touching the rest.
type piece struct {
	base  string
	tail  string
	group int // shrink order of the token; 0 for literals and fixed tokens
}

// text renders the piece; a cap of -1 means as is, otherwise base is cut to
// at most cap bytes.
func (p piece) text(capBytes int) string {
	if capBytes >= 0 && p.group > 0 {
		return cutBytes(p.base, capBytes) + p.tail
	}
	return p.base + p.tail
}

// expandToken resolves one token (the text between braces). Like Sonarr:
//   - token names are case sensitive and the case of the name selects the case
//     of the value: {Series Title} as is, {series title} lower, {SERIES TITLE}
//     upper. Other mixes, such as {Series title}, are rejected
//   - a separator inside the name ({Series.Title}, {Series_Title}) replaces
//     spaces in the value
//   - numeric tokens take a zero-padding format ({season:00}), and title tokens
//     a length in characters ({Episode Title:40}); a longer title is cut and
//     ends with an ellipsis
func expandToken(inner string, scope int, c nameCtx) (piece, error) {
	name, format, hasFmt := strings.Cut(inner, ":")
	name = strings.TrimSpace(name)

	sep := " "
	for _, s := range []string{".", "-", "_"} {
		if strings.Contains(name, s) {
			sep = s
			break
		}
	}
	words := sepReplacer.Replace(name)
	form, ok := tokenForms[words]
	if !ok {
		if _, known := tokenForms[strings.ToLower(words)]; known {
			return piece{}, fmt.Errorf("{%s}: token names are case sensitive; write them in Title Case, lowercase or UPPERCASE", inner)
		}
		return piece{}, fmt.Errorf("unknown token {%s}. Available: %s", inner, available(scope))
	}
	t := form.t
	if t.scopes&scope == 0 {
		return piece{}, fmt.Errorf("{%s} is not available in this format. Available: %s", inner, available(scope))
	}

	if t.numeric {
		width := 0
		if hasFmt {
			if format == "" || strings.Trim(format, "0") != "" {
				return piece{}, fmt.Errorf("{%s}: the format must be zeros, for example {%s:00}", inner, name)
			}
			width = len(format)
		}
		return piece{tail: fmt.Sprintf("%0*d", width, t.num(c))}, nil
	}

	limit := 0
	if hasFmt {
		if t.shrink == 0 {
			return piece{}, fmt.Errorf("{%s} does not take a format", inner)
		}
		n, err := strconv.Atoi(format)
		if err != nil || n < 1 {
			return piece{}, fmt.Errorf("{%s}: the format must be a length of 1 or more, for example {%s:40}", inner, name)
		}
		limit = n
	}

	shape := func(v string, trim bool) string {
		// Tabs and line breaks become spaces; other control characters are dropped.
		v = strings.Map(func(r rune) rune {
			switch {
			case !unicode.IsControl(r):
				return r
			case unicode.IsSpace(r):
				return ' '
			}
			return -1
		}, v)
		v = fsReplacer.Replace(v)
		if trim {
			v = strings.TrimSpace(v)
		}
		if sep != " " {
			v = strings.ReplaceAll(v, " ", sep)
		}
		switch form.mode {
		case caseLower:
			v = strings.ToLower(v)
		case caseUpper:
			v = strings.ToUpper(v)
		}
		return v
	}
	p := piece{base: shape(t.str(c), true), group: t.shrink}
	if limit > 0 {
		p.base = truncRunes(p.base, limit)
	}
	if t.suffix != nil {
		p.tail = shape(t.suffix(c), false)
	}
	return p, nil
}

// truncRunes keeps at most n characters, the last one being the ellipsis when
// the text was cut.
func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:n-1]), " ") + ellipsis
}

// prefixBytes returns the longest prefix of s of at most n bytes that does not
// split a character.
func prefixBytes(s string, n int) string {
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// cutBytes shortens s to at most limit bytes, ending with the ellipsis.
func cutBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	if limit <= len(ellipsis) {
		return prefixBytes(s, limit)
	}
	return strings.TrimRight(prefixBytes(s, limit-len(ellipsis)), " ") + ellipsis
}

// expandPieces replaces every token in tmpl. If after is set it is called for
// each token that expanded, and what it returns is appended to its value.
func expandPieces(tmpl string, scope int, c nameCtx, after func(inner string) (string, error)) ([]piece, error) {
	if strings.ContainsAny(tmpl, "/\\") {
		return nil, fmt.Errorf("format must not contain / or \\")
	}
	var out []piece
	last := 0
	for _, m := range tokenRe.FindAllStringSubmatchIndex(tmpl, -1) {
		if m[0] > last {
			out = append(out, piece{tail: tmpl[last:m[0]]})
		}
		inner := tmpl[m[2]:m[3]]
		p, err := expandToken(inner, scope, c)
		if err == nil && after != nil {
			var extra string
			if extra, err = after(inner); err == nil {
				p.tail += extra
			}
		}
		if err != nil {
			return nil, err
		}
		out = append(out, p)
		last = m[1]
	}
	if last < len(tmpl) {
		out = append(out, piece{tail: tmpl[last:]})
	}
	return out, nil
}

func render(ps []piece, caps []int) string {
	var b strings.Builder
	for i, p := range ps {
		capBytes := -1
		if caps != nil {
			capBytes = caps[i]
		}
		b.WriteString(p.text(capBytes))
	}
	return b.String()
}

// expandTemplate resolves a template without any fitting or cleanup.
func expandTemplate(tmpl string, scope int, c nameCtx, after func(inner string) (string, error)) (string, error) {
	ps, err := expandPieces(tmpl, scope, c, after)
	if err != nil {
		return "", err
	}
	return render(ps, nil), nil
}

// finish cleans a resolved name. When there is no external id, groups left
// empty by it ("[]", "()", "{}") are dropped together with the space before
// them.
func finish(out string, c nameCtx) string {
	out = strings.TrimSpace(out)
	if c.ExternalID == "" {
		out = strings.TrimSpace(emptyGroups.ReplaceAllString(out, ""))
	}
	// A leading dot would hide the file or folder.
	return strings.TrimRight(strings.TrimLeft(out, ". "), ". ")
}

// tooLongError says a name does not fit even after fitting it.
type tooLongError struct {
	Got, Limit int
	Shortened  bool // titles were shortened and it still did not fit
}

func (e *tooLongError) Error() string {
	s := fmt.Sprintf("is %d bytes, limit %d (%d over)", e.Got, e.Limit, e.Got-e.Limit)
	if e.Shortened {
		s += " even after shortening titles"
	}
	return s
}

// fitCaps decides how far the titles have to be cut to save need bytes. Titles
// are shortened in groups (episode titles, then series or movie titles, then
// the original file name); inside a group the longest ones are cut first, so
// short titles stay whole. No title is cut below fitFloor bytes. The result
// holds a byte cap per piece, -1 for pieces that stay as they are.
func fitCaps(ps []piece, need int) []int {
	caps := make([]int, len(ps))
	for i := range caps {
		caps[i] = -1
	}
	for g := 1; g <= 3 && need > 0; g++ {
		var idx []int
		longest := 0
		for i, p := range ps {
			if p.group == g && len(p.base) > fitFloor {
				idx = append(idx, i)
				if len(p.base) > longest {
					longest = len(p.base)
				}
			}
		}
		if len(idx) == 0 {
			continue
		}
		// The largest cap that saves enough, or the floor if even that is not enough.
		capBytes := longest
		for ; capBytes > fitFloor; capBytes-- {
			saved := 0
			for _, i := range idx {
				if l := len(ps[i].base); l > capBytes {
					saved += l - capBytes
				}
			}
			if saved >= need {
				break
			}
		}
		for _, i := range idx {
			if l := len(ps[i].base); l > capBytes {
				caps[i] = capBytes
				need -= l - capBytes
			}
		}
	}
	return caps
}

// resolveFit turns a template into a single path component of at most budget
// bytes (0 means no limit). A name that is too long is fitted by shortening
// titles; the result says whether that happened. If it still does not fit the
// error is a *tooLongError.
func resolveFit(tmpl string, scope int, c nameCtx, after func(inner string) (string, error), budget int) (string, bool, error) {
	if strings.TrimSpace(tmpl) == "" {
		return "", false, fmt.Errorf("format is empty")
	}
	ps, err := expandPieces(tmpl, scope, c, after)
	if err != nil {
		return "", false, err
	}
	out := finish(render(ps, nil), c)
	if out == "" {
		return "", false, fmt.Errorf("format resolves to an empty name")
	}
	if budget <= 0 || len(out) <= budget {
		return out, false, nil
	}

	caps := fitCaps(ps, len(out)-budget)
	shortened := false
	for _, v := range caps {
		if v >= 0 {
			shortened = true
		}
	}
	out = finish(render(ps, caps), c)
	if out == "" {
		return "", false, fmt.Errorf("format resolves to an empty name")
	}
	if len(out) > budget {
		return "", false, &tooLongError{Got: len(out), Limit: budget, Shortened: shortened}
	}
	return out, true, nil
}

func resolveWith(tmpl string, scope int, c nameCtx, after func(inner string) (string, error)) (string, error) {
	out, _, err := resolveFit(tmpl, scope, c, after, 0)
	return out, err
}

// resolve turns a template into a single path component, without a size limit.
func resolve(tmpl string, scope int, c nameCtx) (string, error) {
	return resolveWith(tmpl, scope, c, nil)
}

// isTooLong reports whether err is a *tooLongError.
func isTooLong(err error) bool {
	var tl *tooLongError
	return errors.As(err, &tl)
}

// isEpisodeToken reports whether the token text (between braces) is {Episode}
// in any of its accepted spellings.
func isEpisodeToken(inner string) bool {
	name, _, _ := strings.Cut(inner, ":")
	words := sepReplacer.Replace(strings.TrimSpace(name))
	form, ok := tokenForms[words]
	return ok && form.t.numeric && form.t.scopes == scopeEpisode
}

func consecutive(nums []int) bool {
	for i := 1; i < len(nums); i++ {
		if nums[i] != nums[i-1]+1 {
			return false
		}
	}
	return true
}

// multiSuffix builds the text appended after the first {episode} token of a
// file that covers several episodes.
func multiSuffix(m Multi, c nameCtx) (string, error) {
	var idx []int
	for i := 1; i < len(c.Episodes); i++ {
		idx = append(idx, i)
	}
	if m.Range && len(idx) > 1 && consecutive(c.Episodes) {
		idx = idx[len(idx)-1:]
	}
	var b strings.Builder
	for _, i := range idx {
		ec := c
		ec.Episode = c.Episodes[i]
		ec.EpisodeTitle = c.Titles[i]
		part, err := expandTemplate(m.Part, scopeEpisode, ec, nil)
		if err != nil {
			return "", err
		}
		b.WriteString(part)
	}
	return b.String(), nil
}

// resolveEpisodeFileFit resolves the single episode format for one link, within
// budget bytes (0 means no limit). For a file with several episodes only the
// first {episode} token is extended.
func resolveEpisodeFileFit(f ShowFormats, c nameCtx, budget int) (string, bool, error) {
	if len(c.Episodes) < 2 {
		return resolveFit(f.SingleEpisode, scopeEpisode, c, nil, budget)
	}
	done := false
	return resolveFit(f.SingleEpisode, scopeEpisode, c, func(inner string) (string, error) {
		if done || !isEpisodeToken(inner) {
			return "", nil
		}
		done = true
		return multiSuffix(f.MultiEpisode, c)
	}, budget)
}

func resolveEpisodeFile(f ShowFormats, c nameCtx) (string, error) {
	out, _, err := resolveEpisodeFileFit(f, c, 0)
	return out, err
}

// validateMulti checks the multi-episode part template.
func validateMulti(m Multi) error {
	if strings.TrimSpace(m.Part) == "" {
		return fmt.Errorf("part is empty")
	}
	hasEpisode := false
	_, err := expandTemplate(m.Part, scopeEpisode, sampleCtx, func(inner string) (string, error) {
		if isEpisodeToken(inner) {
			hasEpisode = true
		}
		return "", nil
	})
	if err != nil {
		return err
	}
	if !hasEpisode {
		return fmt.Errorf("part must contain an {Episode} token, for example %s", defaultPart)
	}
	return nil
}
