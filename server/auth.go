package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// A session ends after a week without use, and after 30 days in any case.
	sessionIdle     = 7 * 24 * time.Hour
	sessionAbsolute = 30 * 24 * time.Hour
	// last-seen is only written when it is this old, not on every request.
	touchInterval = 5 * time.Minute

	cookiePlain  = "mediabind"
	cookieSecure = "__Host-mediabind" // the prefix makes browsers insist on Secure, Path=/ and no Domain
	maxAuthBody  = 4 << 10

	loginFailed = "Invalid username or password."
)

// Auth holds the sign-in logic for the single account.
type Auth struct {
	db         *DB
	trustProxy bool // believe X-Forwarded-* headers; only behind a proxy you control
	limiter    *limiter
	now        func() time.Time
}

func NewAuth(db *DB, trustProxy bool) *Auth {
	return &Auth{db: db, trustProxy: trustProxy, limiter: newLimiter(time.Now), now: time.Now}
}

func jsonError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// serverError logs the real cause and tells the client nothing about it.
func serverError(w http.ResponseWriter, what string, err error) {
	log.Printf("auth: %s: %v", what, err)
	jsonError(w, http.StatusInternalServerError, "Something went wrong.")
}

// ---------------------------------------------------------------- tokens ---

// newToken returns 256 random bits for a session cookie.
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken is what is stored: a database leak does not yield live sessions.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ------------------------------------------------------------ the request ---

func (a *Auth) secure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if a.trustProxy {
		proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])
		return strings.EqualFold(proto, "https")
	}
	return false
}

// clientIP is the peer address; behind a trusted proxy it is the address the
// proxy appended to X-Forwarded-For, which the client cannot forge.
func (a *Auth) clientIP(r *http.Request) string {
	if a.trustProxy {
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			parts := strings.Split(v, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *Auth) host(r *http.Request) string {
	if a.trustProxy {
		if h := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); h != "" {
			return h
		}
	}
	return r.Host
}

// ----------------------------------------------------------- the cookie ---

func (a *Auth) setCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := a.secure(r)
	name := cookiePlain
	if secure {
		name = cookieSecure
	}
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: token, Path: "/",
		MaxAge:   int(sessionAbsolute / time.Second),
		HttpOnly: true, // not readable by scripts
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *Auth) clearCookies(w http.ResponseWriter) {
	for _, name := range []string{cookiePlain, cookieSecure} {
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: "", Path: "/", MaxAge: -1,
			HttpOnly: true, Secure: name == cookieSecure, SameSite: http.SameSiteLaxMode,
		})
	}
}

func tokenFrom(r *http.Request) string {
	for _, name := range []string{cookieSecure, cookiePlain} {
		if c, err := r.Cookie(name); err == nil && c.Value != "" && len(c.Value) <= 128 {
			return c.Value
		}
	}
	return ""
}

// ---------------------------------------------------------------- sessions ---

type session struct {
	hash     string
	username string
}

// session returns the signed-in session of a request, if there is one.
func (a *Auth) session(r *http.Request) (session, bool) {
	token := tokenFrom(r)
	if token == "" {
		return session{}, false
	}
	h := hashToken(token)
	row, ok, err := a.db.GetSession(h)
	if err != nil || !ok {
		return session{}, false
	}
	now := a.now()
	lastSeen := time.Unix(row.LastSeen, 0)
	if !now.Before(time.Unix(row.Expires, 0)) || !now.Before(lastSeen.Add(sessionIdle)) {
		a.db.DeleteSession(h)
		return session{}, false
	}
	if now.Sub(lastSeen) >= touchInterval {
		a.db.TouchSession(h, now)
	}
	return session{hash: h, username: row.Username}, true
}

// startSession signs the request's client in, with a fresh session id.
func (a *Auth) startSession(w http.ResponseWriter, r *http.Request) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	ua := r.UserAgent()
	if len(ua) > 200 {
		ua = ua[:200]
	}
	now := a.now()
	h := hashToken(token)
	if err := a.db.CreateSession(h, now, now.Add(sessionAbsolute), a.clientIP(r), ua); err != nil {
		return "", err
	}
	a.setCookie(w, r, token)
	return h, nil
}

// require lets only signed-in requests through.
func (a *Auth) require(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.session(r); !ok {
			jsonError(w, http.StatusUnauthorized, "Sign in to continue.")
			return
		}
		next(w, r)
	})
}

// -------------------------------------------------------------- the guards ---

// csrf rejects state-changing requests that a malicious page could cause: they
// must be JSON (which a cross-site form cannot send), and must not come from
// another site according to the browser's Sec-Fetch-Site and Origin headers.
// Requests without those headers (curl, scripts) are fine; they carry no cookie
// a third party could ride on.
func (a *Auth) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			jsonError(w, http.StatusForbidden, "Cross-site requests are not allowed.")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, a.host(r)) {
				jsonError(w, http.StatusForbidden, "Cross-site requests are not allowed.")
				return
			}
		}
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
			jsonError(w, http.StatusUnsupportedMediaType, "Requests must be JSON.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Templates are compiled ahead of time (by Vite), so no eval is needed;
// everything is rendered through text interpolation, never as HTML.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; " +
	"style-src-attr 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------- throttle ---

// limiter slows down guessing: every attempt costs a token, a client gets a
// burst of five and then one more every 30 seconds, and all clients together are
// capped as well. Sign-ins that succeed give their token back. It delays and never
// locks, so an attacker cannot lock the only user out. It lives in memory, which
// is fine for a single instance.
type limiter struct {
	mu     sync.Mutex
	now    func() time.Time
	perKey map[string]*bucket
	global bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

const (
	keyBurst     = 5.0
	keyEvery     = 30 * time.Second
	globalBurst  = 30.0
	globalEvery  = 2 * time.Second
	limiterLimit = 1024 // buckets kept before old ones are dropped
)

func newLimiter(now func() time.Time) *limiter {
	return &limiter{now: now, perKey: map[string]*bucket{}, global: bucket{tokens: globalBurst, last: now()}}
}

func (b *bucket) refill(now time.Time, burst float64, every time.Duration) {
	if el := now.Sub(b.last); el > 0 {
		b.tokens = math.Min(burst, b.tokens+float64(el)/float64(every))
		b.last = now
	}
}

func waitFor(tokens float64, every time.Duration) time.Duration {
	return time.Duration((1 - tokens) * float64(every))
}

// take spends a token, or says how long to wait.
func (l *limiter) take(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.perKey[key]
	if b == nil {
		b = &bucket{tokens: keyBurst, last: now}
		l.perKey[key] = b
	}
	b.refill(now, keyBurst, keyEvery)
	l.global.refill(now, globalBurst, globalEvery)
	if b.tokens < 1 {
		return false, waitFor(b.tokens, keyEvery)
	}
	if l.global.tokens < 1 {
		return false, waitFor(l.global.tokens, globalEvery)
	}
	b.tokens--
	l.global.tokens--
	if len(l.perKey) > limiterLimit {
		for k, o := range l.perKey {
			if now.Sub(o.last) > keyEvery*time.Duration(keyBurst) {
				delete(l.perKey, k)
			}
		}
	}
	return true, 0
}

// refund gives a token back after a success.
func (l *limiter) refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b := l.perKey[key]; b != nil {
		b.tokens = math.Min(keyBurst, b.tokens+1)
	}
	l.global.tokens = math.Min(globalBurst, l.global.tokens+1)
}

// allow spends a token for this client, or answers 429.
func (a *Auth) allow(w http.ResponseWriter, r *http.Request) bool {
	ok, retry := a.limiter.take(a.clientIP(r))
	if ok {
		return true
	}
	secs := int(math.Ceil(retry.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	jsonError(w, http.StatusTooManyRequests, "Too many attempts. Try again later.")
	return false
}

// ---------------------------------------------------------------- handlers ---

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBody)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		jsonError(w, http.StatusBadRequest, "Bad request.")
		return false
	}
	return true
}

// handleStatus tells the page which screen to show.
func (a *Auth) handleStatus(w http.ResponseWriter, r *http.Request) {
	_, found, err := a.db.GetUser()
	if err != nil {
		serverError(w, "reading the account", err)
		return
	}
	if !found {
		writeJSON(w, 200, map[string]any{"setup": true, "authenticated": false})
		return
	}
	resp := map[string]any{"setup": false, "authenticated": false}
	if s, ok := a.session(r); ok {
		resp["authenticated"] = true
		resp["username"] = s.username
	}
	writeJSON(w, 200, resp)
}

// handleSignup creates the one account, and only while there is none.
func (a *Auth) handleSignup(w http.ResponseWriter, r *http.Request) {
	if !a.allow(w, r) {
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readBody(w, r, &req) {
		return
	}
	if _, found, err := a.db.GetUser(); err != nil {
		serverError(w, "reading the account", err)
		return
	} else if found {
		jsonError(w, http.StatusConflict, "An account already exists.")
		return
	}
	name, problems := validateCredentials(req.Username, req.Password)
	if len(problems) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": problems[0], "errors": problems})
		return
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		serverError(w, "hashing the password", err)
		return
	}
	if err := a.db.CreateUser(name, hash, a.now()); errors.Is(err, errUserExists) {
		jsonError(w, http.StatusConflict, "An account already exists.")
		return
	} else if err != nil {
		serverError(w, "creating the account", err)
		return
	}
	if _, err := a.startSession(w, r); err != nil {
		serverError(w, "starting a session", err)
		return
	}
	a.limiter.refund(a.clientIP(r))
	log.Printf("auth: the account was created (from %s)", a.clientIP(r))
	writeJSON(w, http.StatusCreated, map[string]string{"username": name})
}

// handleLogin signs in. A wrong username and a wrong password look the same, and
// cost the same: the password is always checked, whatever the username.
func (a *Auth) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !a.allow(w, r) {
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readBody(w, r, &req) {
		return
	}
	if len(req.Password) > 4*maxPasswordLen {
		jsonError(w, http.StatusUnauthorized, loginFailed)
		return
	}
	user, found, err := a.db.GetUser()
	if err != nil {
		serverError(w, "reading the account", err)
		return
	}
	if !found {
		jsonError(w, http.StatusConflict, "There is no account yet.")
		return
	}
	nameOK := strings.EqualFold(strings.TrimSpace(req.Username), user.Username)
	passOK := verifyPassword(req.Password, user.PasswordHash)
	if !nameOK || !passOK {
		log.Printf("auth: sign-in failed (from %s)", a.clientIP(r))
		jsonError(w, http.StatusUnauthorized, loginFailed)
		return
	}
	a.db.PurgeSessions(a.now(), sessionIdle)
	if _, err := a.startSession(w, r); err != nil {
		serverError(w, "starting a session", err)
		return
	}
	a.limiter.refund(a.clientIP(r))
	writeJSON(w, 200, map[string]string{"username": user.Username})
}

// handleLogout ends the session. It works without one, so it can always be called.
func (a *Auth) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s, ok := a.session(r); ok {
		a.db.DeleteSession(s.hash)
	}
	a.clearCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

// currentUser re-checks the password that account changes ask for. A wrong one
// is a 403, not a 401, so the page does not mistake it for an expired session.
func (a *Auth) currentUser(w http.ResponseWriter, password string) (User, bool) {
	user, found, err := a.db.GetUser()
	if err != nil || !found {
		serverError(w, "reading the account", err)
		return User{}, false
	}
	if !verifyPassword(password, user.PasswordHash) {
		jsonError(w, http.StatusForbidden, "The current password is wrong.")
		return User{}, false
	}
	return user, true
}

func (a *Auth) handleUsername(w http.ResponseWriter, r *http.Request) {
	if !a.allow(w, r) {
		return
	}
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		Username        string `json:"username"`
	}
	if !readBody(w, r, &req) {
		return
	}
	if _, ok := a.currentUser(w, req.CurrentPassword); !ok {
		return
	}
	name, err := validateUsername(req.Username)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.db.UpdateUsername(name, a.now()); err != nil {
		serverError(w, "changing the username", err)
		return
	}
	a.limiter.refund(a.clientIP(r))
	log.Printf("auth: the username was changed (from %s)", a.clientIP(r))
	writeJSON(w, 200, map[string]string{"username": name})
}

// handlePassword changes the password, signs every other session out, and gives
// this one a new id.
func (a *Auth) handlePassword(w http.ResponseWriter, r *http.Request) {
	if !a.allow(w, r) {
		return
	}
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !readBody(w, r, &req) {
		return
	}
	user, ok := a.currentUser(w, req.CurrentPassword)
	if !ok {
		return
	}
	if err := validatePassword(req.NewPassword, user.Username); err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := hashPassword(req.NewPassword)
	if err != nil {
		serverError(w, "hashing the password", err)
		return
	}
	if err := a.db.UpdatePasswordHash(hash, a.now()); err != nil {
		serverError(w, "changing the password", err)
		return
	}
	keep, err := a.startSession(w, r)
	if err != nil {
		serverError(w, "starting a session", err)
		return
	}
	if err := a.db.DeleteOtherSessions(keep); err != nil {
		serverError(w, "ending the other sessions", err)
		return
	}
	a.limiter.refund(a.clientIP(r))
	log.Printf("auth: the password was changed (from %s)", a.clientIP(r))
	writeJSON(w, 200, map[string]string{"username": user.Username})
}
