package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

var testParams = argonParams{memory: 64, time: 1, threads: 1}

func TestMain(m *testing.M) {
	// Production settings in every test would be slow.
	passwordParams = testParams
	os.Exit(m.Run())
}

// ------------------------------------------------------------- passwords ---

// Hashes made by another implementation verify.
func TestStoredHashesFromAnotherImplementation(t *testing.T) {
	for _, h := range []string{
		"$argon2id$v=19$m=64,t=1,p=1$MDEyMzQ1Njc4OWFiY2RlZg$MjZP1+1U9JUbDWvDvtLyEsZiNXOKEUxfi6O2oe46uxA",
		"$argon2id$v=19$m=19456,t=2,p=1$MDEyMzQ1Njc4OWFiY2RlZg$rk2Mi3E4dgRMg0fHaYaptWVZRKqs//6b6k3/nntqGJk",
	} {
		if !verifyPassword("correct horse", h) {
			t.Errorf("%.40s: must verify", h)
		}
		if verifyPassword("correct horsf", h) {
			t.Errorf("%.40s: a wrong password must not verify", h)
		}
	}
}

func TestHashAndVerify(t *testing.T) {
	if defaultArgon != (argonParams{memory: 19456, time: 2, threads: 1}) {
		t.Errorf("the production parameters changed to %+v", defaultArgon)
	}
	h, err := hashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=64,t=1,p=1$") || strings.Count(h, "$") != 5 {
		t.Fatalf("unexpected format: %s", h)
	}
	if !verifyPassword("correct horse", h) {
		t.Error("the right password must verify")
	}
	if verifyPassword("correct horsf", h) {
		t.Error("a wrong password must fail")
	}
	if h2, _ := hashPassword("correct horse"); h2 == h {
		t.Error("every hash needs its own salt")
	}
}

func TestMalformedHashesNeverVerify(t *testing.T) {
	good, _ := hashPassword("pw")
	p := strings.Split(good, "$") // "", algorithm, version, parameters, salt, hash
	with := func(i int, v string) string {
		q := append([]string(nil), p...)
		q[i] = v
		return strings.Join(q, "$")
	}
	for _, bad := range []string{
		"", "plain", "$argon2id$", good + "$extra",
		with(1, "argon2i"), with(2, "v=16"),
		with(3, "m=64,t=0,p=1"), with(3, "m=64,t=1,p=0"), // would panic
		with(3, "m=4294967295,t=1,p=1"), with(3, "m=64,t=1000,p=1"), // would exhaust the server
		with(3, "m=64,t=1"), with(3, "t=1,m=64,p=1"),
		with(4, "not base64!"), with(4, "AAAA"), with(5, "AAAA"),
	} {
		if verifyPassword("pw", bad) {
			t.Errorf("%q must not verify", bad)
		}
	}
}

func TestPasswordRules(t *testing.T) {
	for _, tc := range []struct {
		password, username string
		ok                 bool
	}{
		{"1234567", "", false},                      // too short
		{"12345678", "", true},                      // the minimum is 8
		{"ääääääää", "", true},                      // characters count, not bytes
		{strings.Repeat("a", 128), "", true},        // the maximum is 128
		{strings.Repeat("a", 129), "", false},       // too long
		{"Alice123", "alice123", false},             // must differ from the username, ignoring case
		{"Alice123", "  Alice123  ", false},         // and from the trimmed username
		{"no composition rules", "someone", true},   // only length matters
	} {
		if err := validatePassword(tc.password, tc.username); (err == nil) != tc.ok {
			t.Errorf("validatePassword(%.20q, %q) = %v, want ok=%v", tc.password, tc.username, err, tc.ok)
		}
	}

	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"ab", "", false}, {"abc", "abc", true}, {"  bob  ", "bob", true},
		{strings.Repeat("a", 64), strings.Repeat("a", 64), true}, {strings.Repeat("a", 65), "", false},
		{"bo\x00b", "", false}, {"   ", "", false}, {"Zoë", "Zoë", true},
	} {
		got, err := validateUsername(tc.in)
		if (err == nil) != tc.ok || (tc.ok && got != tc.want) {
			t.Errorf("validateUsername(%q) = %q, %v", tc.in, got, err)
		}
	}

	if _, problems := validateCredentials("a", "short"); len(problems) != 2 {
		t.Errorf("both problems must be reported: %v", problems)
	}
}

// --------------------------------------------------------------- storage ---

func TestOneAccountOnly(t *testing.T) {
	d, err := OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	now := time.Now()

	if _, found, err := d.GetUser(); err != nil || found {
		t.Fatalf("a new database has no account: %v %v", found, err)
	}
	if err := d.CreateUser("alice", "hash1", now); err != nil {
		t.Fatal(err)
	}
	if err := d.CreateUser("bob", "hash2", now); err != errUserExists {
		t.Fatalf("a second account must be refused, got %v", err)
	}
	u, found, err := d.GetUser()
	if err != nil || !found || u.Username != "alice" || u.PasswordHash != "hash1" {
		t.Fatalf("%+v %v %v", u, found, err)
	}

	d.UpdateUsername("alicia", now)
	d.UpdatePasswordHash("hash3", now)
	if u, _, _ := d.GetUser(); u.Username != "alicia" || u.PasswordHash != "hash3" {
		t.Errorf("after the updates: %+v", u)
	}

	// The table itself refuses a second row, whatever the code does.
	if _, err := d.sqlDB.Exec(`INSERT INTO users (id, username, password_hash, created_at, updated_at) VALUES (2, 'x', 'y', 0, 0)`); err == nil {
		t.Error("the database must refuse a second account")
	}

	if err := d.DeleteUser(); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := d.GetUser(); found {
		t.Error("the account must be gone")
	}
}

func TestSimultaneousSignupsCreateOneAccount(t *testing.T) {
	d, err := OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var wg sync.WaitGroup
	var mu sync.Mutex
	created, refused := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := d.CreateUser("user"+string(rune('a'+i)), "hash", time.Now())
			mu.Lock()
			defer mu.Unlock()
			switch err {
			case nil:
				created++
			case errUserExists:
				refused++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if created != 1 || refused != 7 {
		t.Errorf("created %d, refused %d", created, refused)
	}
}

func TestSessionStorage(t *testing.T) {
	d, err := OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	now := time.Now()
	d.CreateUser("alice", "hash", now)

	d.CreateSession("fresh", now, now.Add(sessionAbsolute), "10.0.0.1", "agent")
	d.CreateSession("expired", now.Add(-48*time.Hour), now.Add(-time.Hour), "", "")
	d.CreateSession("idle", now.Add(-30*24*time.Hour), now.Add(10*24*time.Hour), "", "") // valid, but unused for 30 days
	d.CreateSession("other", now, now.Add(sessionAbsolute), "", "")

	row, ok, err := d.GetSession("fresh")
	if err != nil || !ok || row.Username != "alice" || row.Expires != now.Add(sessionAbsolute).Unix() {
		t.Fatalf("%+v %v %v", row, ok, err)
	}
	if _, ok, _ := d.GetSession("nope"); ok {
		t.Error("an unknown session must not be found")
	}

	d.TouchSession("fresh", now.Add(time.Hour))
	if row, _, _ := d.GetSession("fresh"); row.LastSeen != now.Add(time.Hour).Unix() {
		t.Errorf("last seen was not updated: %+v", row)
	}

	d.PurgeSessions(now, sessionIdle) // drops "expired" and "idle"
	if n, _ := d.CountSessions(); n != 2 {
		t.Errorf("%d sessions left after the purge, want 2", n)
	}
	d.DeleteOtherSessions("fresh")
	if n, _ := d.CountSessions(); n != 1 {
		t.Errorf("%d sessions left, want 1", n)
	}
	d.DeleteSession("fresh")
	if n, _ := d.CountSessions(); n != 0 {
		t.Errorf("%d sessions left, want 0", n)
	}

	// Removing the account removes its sessions.
	d.CreateSession("again", now, now.Add(time.Hour), "", "")
	d.DeleteUser()
	if n, _ := d.CountSessions(); n != 0 {
		t.Errorf("%d sessions survived the account", n)
	}
}

// ------------------------------------------------------------------ HTTP ---

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// client is a browser: it keeps the session cookie.
type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
	remote string
}

func newClient(t *testing.T, a *App) *client {
	return &client{t: t, h: a.routes(), remote: "192.0.2.1:4321"}
}

func (c *client) do(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.RemoteAddr = c.remote
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == cookiePlain || ck.Name == cookieSecure {
			if ck.MaxAge < 0 {
				c.cookie = nil
			} else {
				c.cookie = ck
			}
		}
	}
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("not JSON (%d): %q", rec.Code, rec.Body.String())
	}
	return m
}

func newAuthApp(t *testing.T) *App { return newTestApp(t, t.TempDir()) }

func signup(t *testing.T, c *client, user, password string) *httptest.ResponseRecorder {
	t.Helper()
	return c.do("POST", "/api/auth/signup", map[string]string{"username": user, "password": password}, nil)
}

func login(c *client, user, password string) *httptest.ResponseRecorder {
	return c.do("POST", "/api/auth/login", map[string]string{"username": user, "password": password}, nil)
}

func TestEverythingIsClosedUntilSignedIn(t *testing.T) {
	c := newClient(t, newAuthApp(t))

	st := decode(t, c.do("GET", "/api/auth/status", nil, nil))
	if st["setup"] != true || st["authenticated"] != false {
		t.Errorf("a new installation needs setup: %v", st)
	}
	for _, p := range []string{"/api/data", "/api/ls?path=", "/api/dirs"} {
		if rec := c.do("GET", p, nil, nil); rec.Code != 401 {
			t.Errorf("GET %s = %d, want 401", p, rec.Code)
		}
	}
	for _, p := range []string{"/api/apply", "/api/preview", "/api/auth/username", "/api/auth/password"} {
		if rec := c.do("POST", p, map[string]string{}, nil); rec.Code != 401 {
			t.Errorf("POST %s = %d, want 401", p, rec.Code)
		}
	}
	// The container's health check has no cookie, and the page itself holds no secrets.
	if rec := c.do("GET", "/api/health", nil, nil); rec.Code != 200 || rec.Body.String() != "ok" {
		t.Errorf("health = %d %q", rec.Code, rec.Body.String())
	}
	if rec := c.do("GET", "/", nil, nil); rec.Code != 200 {
		t.Errorf("the page must load: %d", rec.Code)
	}
	if rec := login(c, "alice", "password1"); rec.Code != 409 {
		t.Errorf("signing in before there is an account = %d, want 409", rec.Code)
	}
}

func TestSignup(t *testing.T) {
	c := newClient(t, newAuthApp(t))

	rec := signup(t, c, "al", "short")
	if m := decode(t, rec); rec.Code != 400 || len(m["errors"].([]any)) != 2 {
		t.Errorf("weak credentials: %d %v", rec.Code, m)
	}
	if rec := c.do("POST", "/api/auth/signup", strings.Repeat("x", 10_000), nil); rec.Code != 400 {
		t.Errorf("an oversized or malformed body = %d, want 400", rec.Code)
	}

	rec = signup(t, c, "alice", "correct horse")
	if rec.Code != 201 || decode(t, rec)["username"] != "alice" {
		t.Fatalf("signup: %d %s", rec.Code, rec.Body.String())
	}
	ck := c.cookie
	if ck == nil || ck.Name != cookiePlain || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" || ck.Secure || ck.MaxAge <= 0 {
		t.Errorf("cookie: %+v", ck)
	}
	if len(ck.Value) < 40 {
		t.Errorf("the session id is too short: %q", ck.Value)
	}

	st := decode(t, c.do("GET", "/api/auth/status", nil, nil))
	if st["authenticated"] != true || st["username"] != "alice" || st["setup"] != false {
		t.Errorf("status: %v", st)
	}
	if rec := c.do("GET", "/api/data", nil, nil); rec.Code != 200 {
		t.Errorf("signed in, /api/data = %d", rec.Code)
	}

	if rec := signup(t, c, "mallory", "another password"); rec.Code != 409 {
		t.Errorf("only one account is allowed, got %d", rec.Code)
	}
}

func TestLogin(t *testing.T) {
	a := newAuthApp(t)
	c := newClient(t, a)
	signup(t, c, "alice", "correct horse")

	fresh := newClient(t, a)
	before := verifyCount.Load()
	wrongUser := login(fresh, "mallory", "correct horse")
	if verifyCount.Load() != before+1 {
		t.Error("a wrong username must cost the same hashing work as a wrong password")
	}
	wrongPass := login(fresh, "alice", "wrong password")
	if wrongUser.Code != 401 || wrongPass.Code != 401 {
		t.Fatalf("codes: %d %d", wrongUser.Code, wrongPass.Code)
	}
	if decode(t, wrongUser)["error"] != loginFailed || decode(t, wrongPass)["error"] != loginFailed {
		t.Error("the two failures must be indistinguishable")
	}
	if fresh.cookie != nil {
		t.Error("a failed sign-in must not start a session")
	}

	rec := login(fresh, "ALICE", "correct horse") // the username ignores case
	if rec.Code != 200 || fresh.cookie == nil {
		t.Fatalf("sign-in: %d %s", rec.Code, rec.Body.String())
	}
	if fresh.cookie.Value == c.cookie.Value {
		t.Error("every sign-in needs its own session id")
	}
	if rec := fresh.do("GET", "/api/data", nil, nil); rec.Code != 200 {
		t.Errorf("signed in, /api/data = %d", rec.Code)
	}
}

func TestLogout(t *testing.T) {
	c := newClient(t, newAuthApp(t))
	signup(t, c, "alice", "correct horse")
	old := c.cookie

	if rec := c.do("POST", "/api/auth/logout", map[string]string{}, nil); rec.Code != 204 {
		t.Fatalf("logout = %d", rec.Code)
	}
	if c.cookie != nil {
		t.Error("the cookie must be cleared")
	}
	c.cookie = old // a stolen copy of the old cookie is useless now
	if rec := c.do("GET", "/api/data", nil, nil); rec.Code != 401 {
		t.Errorf("the old session still works: %d", rec.Code)
	}
	if rec := c.do("POST", "/api/auth/logout", map[string]string{}, nil); rec.Code != 204 {
		t.Errorf("logging out again must be harmless: %d", rec.Code)
	}
}

func TestCrossSiteRequestsAreRefused(t *testing.T) {
	c := newClient(t, newAuthApp(t))
	signup(t, c, "alice", "correct horse")
	creds := map[string]string{"username": "alice", "password": "wrong password"}

	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"same origin", map[string]string{"Origin": "http://example.com"}, 401},
		{"same-origin fetch metadata", map[string]string{"Sec-Fetch-Site": "same-origin"}, 401},
		{"no browser headers (curl)", nil, 401},
		{"another origin", map[string]string{"Origin": "http://evil.example"}, 403},
		{"opaque origin", map[string]string{"Origin": "null"}, 403},
		{"cross-site fetch metadata", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"same-site (a sibling subdomain)", map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"form post", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 415},
		{"plain text", map[string]string{"Content-Type": "text/plain"}, 415},
	}
	for i, tc := range cases {
		c.remote = "198.51.100." + string(rune('1'+i)) + ":1" // a different client each time, so the throttle stays out of it
		if rec := c.do("POST", "/api/auth/login", creds, tc.headers); rec.Code != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, rec.Code, tc.want)
		}
	}
	// Reading is not affected.
	if rec := c.do("GET", "/api/auth/status", nil, map[string]string{"Origin": "http://evil.example"}); rec.Code != 200 {
		t.Errorf("GET = %d", rec.Code)
	}
}

func TestChangingThePassword(t *testing.T) {
	a := newAuthApp(t)
	one := newClient(t, a)
	signup(t, one, "alice", "correct horse")
	two := newClient(t, a) // a second browser
	login(two, "alice", "correct horse")
	first := one.cookie.Value

	change := func(current, next string) *httptest.ResponseRecorder {
		return one.do("POST", "/api/auth/password", map[string]string{"currentPassword": current, "newPassword": next}, nil)
	}
	if rec := change("wrong password", "a new password"); rec.Code != 403 {
		t.Errorf("a wrong current password = %d, want 403 (not 401, which would end the session)", rec.Code)
	}
	if rec := one.do("GET", "/api/data", nil, nil); rec.Code != 200 {
		t.Error("the session must survive a wrong current password")
	}
	if rec := change("correct horse", "short"); rec.Code != 400 {
		t.Errorf("a weak new password = %d, want 400", rec.Code)
	}
	if rec := change("correct horse", "ALICE"+"123"); rec.Code != 200 {
		t.Fatalf("the change: %d %s", rec.Code, rec.Body.String())
	}

	if one.cookie.Value == first {
		t.Error("the session id must change with the password")
	}
	if rec := one.do("GET", "/api/data", nil, nil); rec.Code != 200 {
		t.Errorf("this session must continue: %d", rec.Code)
	}
	if rec := two.do("GET", "/api/data", nil, nil); rec.Code != 401 {
		t.Errorf("other sessions must be signed out: %d", rec.Code)
	}
	if n, _ := a.db.CountSessions(); n != 1 {
		t.Errorf("%d sessions, want 1", n)
	}
	fresh := newClient(t, a)
	if rec := login(fresh, "alice", "correct horse"); rec.Code != 401 {
		t.Error("the old password must stop working")
	}
	if rec := login(fresh, "alice", "ALICE123"); rec.Code != 200 {
		t.Errorf("the new password must work: %d", rec.Code)
	}
}

func TestChangingTheUsername(t *testing.T) {
	a := newAuthApp(t)
	c := newClient(t, a)
	signup(t, c, "alice", "correct horse")

	change := func(current, name string) *httptest.ResponseRecorder {
		return c.do("POST", "/api/auth/username", map[string]string{"currentPassword": current, "username": name}, nil)
	}
	if rec := change("wrong password", "alicia"); rec.Code != 403 {
		t.Errorf("wrong current password = %d, want 403", rec.Code)
	}
	if rec := change("correct horse", "al"); rec.Code != 400 {
		t.Errorf("a bad username = %d, want 400", rec.Code)
	}
	if rec := change("correct horse", "  alicia  "); rec.Code != 200 || decode(t, rec)["username"] != "alicia" {
		t.Fatalf("the change: %d", rec.Code)
	}
	if st := decode(t, c.do("GET", "/api/auth/status", nil, nil)); st["username"] != "alicia" {
		t.Errorf("status: %v", st)
	}
	fresh := newClient(t, a)
	if rec := login(fresh, "alice", "correct horse"); rec.Code != 401 {
		t.Error("the old username must stop working")
	}
	if rec := login(fresh, "alicia", "correct horse"); rec.Code != 200 {
		t.Errorf("the new username must work: %d", rec.Code)
	}
}

func TestGuessingIsSlowedDown(t *testing.T) {
	a := newAuthApp(t)
	clk := &clock{t: time.Now()}
	a.auth.limiter.now = clk.now
	c := newClient(t, a)
	signup(t, c, "alice", "correct horse")

	guesser := newClient(t, a)
	guesser.remote = "203.0.113.9:1"
	for i := 0; i < 5; i++ {
		if rec := login(guesser, "alice", "guess"+string(rune('a'+i))); rec.Code != 401 {
			t.Fatalf("attempt %d = %d", i+1, rec.Code)
		}
	}
	rec := login(guesser, "alice", "correct horse") // even the right password waits
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("attempt 6 = %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if rec := login(c, "alice", "correct horse"); rec.Code != 200 {
		t.Errorf("another client must not be affected: %d", rec.Code)
	}

	clk.advance(31 * time.Second) // it delays, it never locks
	if rec := login(guesser, "alice", "correct horse"); rec.Code != 200 {
		t.Errorf("after the wait: %d", rec.Code)
	}
}

func TestSessionsExpire(t *testing.T) {
	a := newAuthApp(t)
	clk := &clock{t: time.Now()}
	a.auth.now = clk.now
	a.auth.limiter.now = clk.now

	idle := newClient(t, a)
	signup(t, idle, "alice", "correct horse")
	clk.advance(sessionIdle + time.Second)
	if rec := idle.do("GET", "/api/data", nil, nil); rec.Code != 401 {
		t.Errorf("an unused session must end: %d", rec.Code)
	}
	if n, _ := a.db.CountSessions(); n != 0 {
		t.Errorf("the expired row must be deleted, %d left", n)
	}

	busy := newClient(t, a)
	login(busy, "alice", "correct horse")
	for day := 1; day < 30; day++ { // used every day: it stays alive...
		clk.advance(24 * time.Hour)
		if rec := busy.do("GET", "/api/data", nil, nil); rec.Code != 200 {
			t.Fatalf("day %d: %d", day, rec.Code)
		}
	}
	clk.advance(25 * time.Hour) // ...until the absolute limit of 30 days
	if rec := busy.do("GET", "/api/data", nil, nil); rec.Code != 401 {
		t.Errorf("a session must not outlive 30 days: %d", rec.Code)
	}
}

func TestBehindAProxy(t *testing.T) {
	d, err := OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	trusted := &App{root: t.TempDir(), db: d, auth: NewAuth(d, true)}
	c := newClient(t, trusted)

	signup(t, c, "alice", "correct horse")
	if c.cookie.Name != cookiePlain || c.cookie.Secure {
		t.Errorf("plain HTTP gets a plain cookie: %+v", c.cookie)
	}
	c.do("POST", "/api/auth/logout", map[string]string{}, nil)
	login(c, "alice", "correct horse")
	c2 := newClient(t, trusted)
	c2.do("POST", "/api/auth/login", map[string]string{"username": "alice", "password": "correct horse"},
		map[string]string{"X-Forwarded-Proto": "https"})
	if c2.cookie == nil || c2.cookie.Name != cookieSecure || !c2.cookie.Secure {
		t.Errorf("HTTPS through a trusted proxy gets a __Host- cookie: %+v", c2.cookie)
	}

	// The client address is what the proxy appended, not what the client claims.
	for i := 0; i < 5; i++ {
		c.cookie = nil
		c.do("POST", "/api/auth/login", map[string]string{"username": "alice", "password": "bad"},
			map[string]string{"X-Forwarded-For": "6.6.6.6, 9.9.9.9"})
	}
	if rec := c.do("POST", "/api/auth/login", map[string]string{"username": "alice", "password": "bad"},
		map[string]string{"X-Forwarded-For": "1.2.3.4, 9.9.9.9"}); rec.Code != 429 {
		t.Errorf("the throttle must follow the proxy's address, got %d", rec.Code)
	}

	// The origin is compared with the host the proxy was asked for.
	hdr := map[string]string{"Origin": "https://media.example", "X-Forwarded-Host": "media.example"}
	other := newClient(t, trusted)
	other.remote = "203.0.113.50:1"
	if rec := other.do("POST", "/api/auth/login", map[string]string{"username": "alice", "password": "bad"}, hdr); rec.Code != 401 {
		t.Errorf("trusted forwarded host: %d, want 401", rec.Code)
	}

	// Without trust the forwarded headers are ignored.
	plain := newClient(t, newAuthApp(t))
	signup(t, plain, "alice", "correct horse")
	plain.cookie = nil
	plain.do("POST", "/api/auth/login", map[string]string{"username": "alice", "password": "correct horse"},
		map[string]string{"X-Forwarded-Proto": "https"})
	if plain.cookie == nil || plain.cookie.Name != cookiePlain || plain.cookie.Secure {
		t.Errorf("untrusted forwarded headers must be ignored: %+v", plain.cookie)
	}
	if rec := plain.do("POST", "/api/auth/login", map[string]string{"username": "alice", "password": "bad"}, hdr); rec.Code != 403 {
		t.Errorf("untrusted forwarded host: %d, want 403", rec.Code)
	}
}

func TestCacheControl(t *testing.T) {
	h := cacheControl(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for path, want := range map[string]string{"/": "no-cache", "/theme.js": "no-cache", "/assets/index-abc.js": "public, max-age=31536000, immutable"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	c := newClient(t, newAuthApp(t))
	for _, path := range []string{"/", "/api/health", "/api/auth/status"} {
		h := c.do("GET", path, nil, nil).Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self';", "frame-ancestors 'none'", "base-uri 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: the policy lacks %q: %s", path, want, csp)
			}
		}
		if strings.Contains(csp, "unsafe-eval") {
			t.Errorf("%s: eval must stay blocked", path)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers %v", path, h)
		}
	}
	if got := c.do("GET", "/api/auth/status", nil, nil).Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("API responses must not be cached: %q", got)
	}
}

func TestResetAuth(t *testing.T) {
	dir := t.TempDir()
	d, err := OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	d.CreateUser("alice", "hash", time.Now())
	d.CreateSession("s", time.Now(), time.Now().Add(time.Hour), "", "")
	d.Close()

	t.Setenv("DB_DIR", dir)
	resetAuth()

	d, err = OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, found, _ := d.GetUser(); found {
		t.Error("the account must be gone")
	}
	if n, _ := d.CountSessions(); n != 0 {
		t.Errorf("%d sessions left", n)
	}
	c := newClient(t, &App{root: t.TempDir(), db: d, auth: NewAuth(d, false)})
	if st := decode(t, c.do("GET", "/api/auth/status", nil, nil)); st["setup"] != true {
		t.Errorf("the page must ask for a new account: %v", st)
	}
}

func TestApplyRejectsAStalePage(t *testing.T) {
	c := newClient(t, newAuthApp(t))
	signup(t, c, "alice", "long enough")
	var page struct {
		Revision string  `json:"revision"`
		Formats  Formats `json:"formats"`
	}
	if err := json.Unmarshal(c.do("GET", "/api/data", nil, nil).Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	apply := func(revision string) *httptest.ResponseRecorder {
		return c.do("POST", "/api/apply", map[string]any{
			"revision": revision, "shows": []Show{}, "movies": []Movie{}, "formats": page.Formats,
		}, nil)
	}
	first := apply(page.Revision)
	if first.Code != 200 {
		t.Fatalf("first apply: %d %s", first.Code, first.Body)
	}
	if rec := apply(page.Revision); rec.Code != 409 {
		t.Fatalf("a stale apply: %d %s", rec.Code, rec.Body)
	}
	var next struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &next); err != nil {
		t.Fatal(err)
	}
	if rec := apply(next.Revision); rec.Code != 200 {
		t.Fatalf("with the new revision: %d %s", rec.Code, rec.Body)
	}
}
