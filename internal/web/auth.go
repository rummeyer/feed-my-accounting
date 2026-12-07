package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"feed-my-accounting/internal/jsonfile"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"feed-my-accounting/internal/config"
)

// Logging in: as an employee. From the home network by choosing the name, no password asked;
// from outside — through Caddy, say — with the password set for them under Einstellungen ›
// Mitarbeiter. As soon as one employee has a password, every page and every call needs a
// session; as long as none has, the web interface answers the home network only, open as before.

const (
	sessionCookie = "fma_session"
	sessionIdle   = 24 * time.Hour   // a session ends after this long without a request
	maxFailures   = 5                // failed logins from one address before it waits
	lockedFor     = 15 * time.Minute // how long it waits, the first time
	// maxLockedFor is the longest an address waits: each lockout doubles the one before —
	// 15 minutes, 30, an hour … — up to a day. An address quiet for as long is forgotten,
	// and starts over at lockedFor.
	maxLockedFor = 24 * time.Hour
	// maxAllFailures are the failed logins from all addresses together, within lockedFor, before
	// logins from outside wait: many addresses trying, as a botnet would. At home no password
	// is asked, so it still lets in.
	maxAllFailures = 20
)

// sessions are the logged-in browsers: the token's SHA-256, never the token, with the employee
// and when it expires. Kept beside the configuration, readable only by its owner, so that a
// restart logs no one out.
// The browsers trusted for the second factor are kept so too, for trustedFor.
type sessions struct {
	path string
	life time.Duration // how long one lasts: sessionIdle, or trustedFor
	mu   sync.Mutex
	m    map[string]session
}

// session is a login: whose, and until when.
type session struct {
	Name    string    `json:"name"`
	Expires time.Time `json:"expires"`
}

// newSessions are the logins kept in path, each lasting life, read back as they were saved: a
// restart logs no one out.
func newSessions(path string, life time.Duration) *sessions {
	s := &sessions{path: path, life: life, m: map[string]session{}}
	_ = jsonfile.Read(path, &s.m)
	// None lasts longer than life from now: those of the 30 days sessions had before.
	for h, got := range s.m {
		if limit := time.Now().Add(s.life); got.Expires.After(limit) {
			got.Expires = limit
			s.m[h] = got
		}
	}
	return s
}

// tokenHash is the SHA-256 a session is kept under: the cookie's token itself is never saved.
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// start is a new session for the employee: its token, for the cookie.
func (s *sessions) start(name string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[tokenHash(token)] = session{Name: name, Expires: time.Now().Add(s.life)}
	return token, s.save()
}

// who is the employee the token's session is for; empty if there is none, or it has expired.
// With touch, a request of the employee's: the session lasts life from now — saved at most
// once a minute, renewed says when.
func (s *sessions) who(token string, touch bool) (name string, renewed bool) {
	if token == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := tokenHash(token)
	got, ok := s.m[h]
	now := time.Now()
	if !ok || now.After(got.Expires) {
		return "", false
	}
	if touch && got.Expires.Sub(now) < s.life-time.Minute {
		got.Expires = now.Add(s.life)
		s.m[h] = got
		_ = s.save()
		return got.Name, true
	}
	return got.Name, false
}

// end ends the session of a token: a logout.
func (s *sessions) end(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, tokenHash(token))
	_ = s.save()
}

// endFor ends the employee's sessions but the one kept: after a new password, or with the
// employee gone. keep is a token, empty for none.
func (s *sessions) endFor(name, keep string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, got := range s.m {
		if got.Name == name && (keep == "" || h != tokenHash(keep)) {
			delete(s.m, h)
		}
	}
	_ = s.save()
}

// save writes the sessions not expired; called with mu held.
func (s *sessions) save() error {
	for h, got := range s.m {
		if time.Now().After(got.Expires) {
			delete(s.m, h)
		}
	}
	return jsonfile.Write(s.path, s.m)
}

// failures counts failed logins by address, so that passwords cannot be tried one after another,
// and all of them together, so that they cannot be tried from many addresses at once either.
type failures struct {
	mu  sync.Mutex
	m   map[string]failure
	all []time.Time // the failures within lockedFor, from any address
	// allUntil is when logins from outside may go on, after maxAllFailures.
	allUntil time.Time
}

// failure is an address's failed logins: how many since its last lockout, the last, until when
// it is locked out, and how often it was.
type failure struct {
	n        int
	last     time.Time
	until    time.Time
	lockouts int
}

// lockout is how long an address waits that was locked out so often before: lockedFor doubled
// each time, maxLockedFor at most.
func lockout(before int) time.Duration {
	d := lockedFor
	for range before {
		if d *= 2; d >= maxLockedFor {
			return maxLockedFor
		}
	}
	return d
}

// locked says whether an address is locked out for its failed logins now.
func (f *failures) locked(ip string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	return now.Before(f.allUntil) || now.Before(f.m[ip].until)
}

// lockedHome is locked for an address at home: its own lockout only — the one of all logins
// from outside, a botnet trying, does not keep the home network out.
func (f *failures) lockedHome(ip string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return time.Now().Before(f.m[ip].until)
}

// failed counts a failed login of an address, locking it out once there are too many.
func (f *failures) failed(ip string) {
	f.count(ip, true)
}

// failedHome counts a failed login at home: for its address, not towards the lockout of all.
func (f *failures) failedHome(ip string) {
	f.count(ip, false)
}

func (f *failures) count(ip string, outside bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	if f.m == nil {
		f.m = map[string]failure{}
	}
	// Addresses quiet for maxLockedFor, their lockout over, are forgotten: the map does not
	// grow with every one tried — and maxAllFailures keeps it to a few thousand a day.
	for a, got := range f.m {
		if now.Sub(got.last) > maxLockedFor && now.Sub(got.until) > maxLockedFor {
			delete(f.m, a)
		}
	}
	got := f.m[ip]
	// Failures further apart than lockedFor are no series: counted anew, the lockouts kept.
	if now.Sub(got.last) > lockedFor {
		got.n = 0
	}
	got.n++
	got.last = now
	if got.n >= maxFailures {
		got.n, got.until = 0, now.Add(lockout(got.lockouts))
		got.lockouts++
	}
	f.m[ip] = got
	if !outside {
		return
	}

	f.all = append(slices.DeleteFunc(f.all, func(t time.Time) bool { return now.Sub(t) > lockedFor }), now)
	if len(f.all) >= maxAllFailures {
		f.all, f.allUntil = nil, now.Add(lockedFor)
	}
}

// succeeded forgets an address's failed logins: it got in.
func (f *failures) succeeded(ip string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.m, ip)
}

// dummyHash is a hash to compare with for a name without a password: made once.
var dummyHash = sync.OnceValue(func() string {
	hash, _ := hashPassword("no one's password")
	return hash
})

// hashPassword is the password as kept: bcrypt.
func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

// ---------------------------------------------------------------------------
// Where a request comes from
// ---------------------------------------------------------------------------

// proxied says the request came through a reverse proxy with the client's address in
// X-Forwarded-For: one in the home network — Caddy on this machine or on another — or one that
// sent the proxy token. Only from there is the header believed: from outside, or from a Docker
// container, it is the client's own say. A proxy elsewhere in the home network must count too,
// or everyone it lets in from the internet would be at home.
func proxied(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") == "" {
		return false
	}
	trusted, _ := r.Context().Value(trustedProxy{}).(bool)
	return trusted || homeAddress(net.ParseIP(remoteHost(r.RemoteAddr)))
}

// trustedProxy marks a request whose proxy sent the token.
type trustedProxy struct{}

// proxyTokenHeader carries the proxy token: see WebConfig.ProxyToken.
const proxyTokenHeader = "X-Proxy-Token"

// withProxy is the request as the proxy's headers are to be taken: marked when the proxy sent the
// token, the forwarding headers dropped when they are not to be believed. The token itself goes
// no further.
func withProxy(r *http.Request, token string) *http.Request {
	sent := r.Header.Get(proxyTokenHeader)
	r.Header.Del(proxyTokenHeader)
	if token != "" && subtle.ConstantTimeCompare([]byte(sent), []byte(token)) == 1 {
		return r.WithContext(context.WithValue(r.Context(), trustedProxy{}, true))
	}
	if !proxied(r) {
		r.Header.Del("X-Forwarded-For")
		r.Header.Del("X-Forwarded-Proto")
	}
	return r
}

// remoteHost is the host of a request's remote address, without its port.
func remoteHost(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

// clientIP is the address the request comes from: through the proxy, the one it added last to
// X-Forwarded-For — the others the client could have written itself.
func clientIP(r *http.Request) string {
	if proxied(r) {
		parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	return remoteHost(r.RemoteAddr)
}

// overHTTPS says the browser talks HTTPS: to us, or to the proxy in front.
func overHTTPS(r *http.Request) bool {
	return r.TLS != nil || (proxied(r) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

// ---------------------------------------------------------------------------
// Login and logout
// ---------------------------------------------------------------------------

// open are the paths the login page needs before a login.
var open = map[string]bool{
	"/login": true, "/login.html": true, "/login.js": true, "/theme.js": true, "/lang.js": true,
	"/style.css": true, "/logo.webp": true, "/api/login": true, "/api/session": true,
	// The icons, for the browser's tab and the phone's home screen: asked for before any login.
	"/favicon.ico": true, "/apple-touch-icon.png": true,
	// The manifest and its icons, for the page added to the home screen as an app of its own.
	"/manifest.json": true, "/icon-192.png": true, "/icon-512.png": true,
	// DATEV's login sends the browser back here: without our cookie, which stays home on a
	// redirect from another site. The login's state, made here and used once, and PKCE guard it.
	"/api/datev/callback": true,
}

// loggedIn is the employee the request's session is for; empty without one.
func (s *server) loggedIn(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	name, _ := s.sessions.who(cookie.Value, false)
	return name
}

// background are the calls the page makes by itself, every few seconds: they do not keep a
// session alive, or an open tab would never log out.
var background = map[string]bool{"/api/overview": true}

// active is loggedIn for a request of the employee's: the session renewed for another
// sessionIdle, and its cookie with it.
func (s *server) active(w http.ResponseWriter, r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	name, renewed := s.sessions.who(cookie.Value, !background[r.URL.Path])
	if renewed {
		http.SetCookie(w, sessionCookieFor(r, cookie.Value))
	}
	return name
}

// sessionCookieFor is the session's cookie — not for the page's scripts, over HTTPS only when
// the browser talks HTTPS, only sent from this site's pages — lasting as the session does.
func sessionCookieFor(r *http.Request, token string) *http.Cookie {
	return cookie(r, sessionCookie, token, "/", sessionIdle)
}

// cookie is one of ours: not for the page's scripts, over HTTPS only when the browser talks
// HTTPS, only sent from this site's pages, for path, lasting life — removed with a negative one.
func cookie(r *http.Request, name, value, path string, life time.Duration) *http.Cookie {
	maxAge := int(life.Seconds())
	if life < 0 {
		maxAge = -1
	}
	return &http.Cookie{
		Name: name, Value: value, Path: path, MaxAge: maxAge,
		HttpOnly: true, Secure: overHTTPS(r), SameSite: http.SameSiteStrictMode,
	}
}

// session says whether logging in is needed, whether with a password, for whom it could be,
// and who is logged in. At home every employee, without a password; from outside those with one.
func (s *server) session(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// No employees shown: the email is typed, at home too, and the password always.
	reply(w, map[string]any{"required": len(cfg.Staff.Logins) > 0, "password": true, "user": s.loggedIn(r)})
}

// login checks an employee's name and password and starts a session, its token in a cookie;
// failed logins lock the address out for a while.
func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Code     string `json:"code"` // the authenticator's, if the employee has one
	}
	if !read(w, r, &in) {
		return
	}
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// At home the email and the password — no 2FA code: someone there is in the home network
	// already. A lockout at home is the address's own.
	if fromHome(r) {
		name, known := cfg.Staff.Named(in.Name)
		hash := cfg.Staff.Logins[name]
		if !known || hash == "" {
			hash = dummyHash() // as long as for one known: who is there is not told by the time
		}
		ip := clientIP(r)
		if s.failures.lockedHome(ip) {
			fail(w, http.StatusTooManyRequests, errors.New(say(r, "zu viele Versuche — später wieder", "too many tries — try again later")))
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil || !known || cfg.Staff.Logins[name] == "" {
			s.failures.failedHome(ip)
			fail(w, http.StatusUnauthorized, errors.New(say(r, "E-Mail oder Passwort falsch", "wrong email or password")))
			return
		}
		s.startSession(w, r, name)
		return
	}
	ip := clientIP(r)
	if s.failures.locked(ip) {
		fail(w, http.StatusTooManyRequests, errors.New(say(r, "zu viele Versuche — später wieder", "too many tries — try again later")))
		return
	}
	// From outside the mail address is typed — or the name, as before: of an employee there,
	// nobody else's login of before.
	if name, ok := cfg.Staff.Named(in.Name); ok {
		in.Name = name
	} else {
		in.Name = ""
	}
	hash := cfg.Staff.Logins[in.Name]
	// Compared even without an employee of that name, so the answer takes as long either way.
	if hash == "" {
		hash = dummyHash()
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil || cfg.Staff.Logins[in.Name] == "" {
		s.failures.failed(ip)
		fail(w, http.StatusUnauthorized, errors.New(say(r, "E-Mail oder Passwort falsch", "wrong email or password")))
		return
	}
	// From outside, 2FA is a must: the logins of Amazon, Vodafone and sevDesk are behind this page.
	if cfg.Staff.TOTP[in.Name] == "" {
		fail(w, http.StatusForbidden, errors.New(say(r, "von außen nur mit 2FA — erst im Heimnetz unter Einstellungen › Mitarbeiter einrichten", "from outside only with 2FA — set it up at home first, under Settings › Employees")))
		return
	}
	// Its code — unless this browser gave one within trustedFor. Asked for, without one: the
	// password was right, the page shows the field.
	if secret := cfg.Staff.TOTP[in.Name]; !s.trustedBrowser(r, in.Name) {
		// askCode answers that the code is wanted: the page shows its screen.
		askCode := func(msg string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": msg, "code": true})
		}
		if strings.TrimSpace(in.Code) == "" {
			askCode(say(r, "Code aus der Authenticator-App eingeben", "enter the code from the authenticator app"))
			return
		}
		if !s.totp.check(in.Name, secret, in.Code) {
			s.failures.failed(ip)
			askCode(say(r, "Code falsch", "wrong code"))
			return
		}
		if err := s.trust(w, r, in.Name); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.failures.succeeded(ip)
	s.startSession(w, r, in.Name)
}

// startSession logs the employee in: a session, and its cookie.
func (s *server) startSession(w http.ResponseWriter, r *http.Request, name string) {
	token, err := s.sessions.start(name)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	http.SetCookie(w, sessionCookieFor(r, token))
	reply(w, map[string]string{"user": name})
}

// logout ends the session and removes its cookie.
func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		s.sessions.end(cookie.Value)
	}
	http.SetCookie(w, cookie(r, sessionCookie, "", "/", -1))
	reply(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------------------
// The gate
// ---------------------------------------------------------------------------

// auth guards every request. The home network only, with web.homeOnly — the address seen
// through the proxy, not the proxy's — and always while no employee has a password. A session,
// as soon as one has. Calls that change something only from this page: their Origin, when the
// browser sends one, is this host.
func (s *server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		securityHeaders(w)
		cfg, err := config.ReadConfig(s.configPath)
		if err != nil {
			http.Error(w, "config: "+err.Error(), http.StatusInternalServerError)
			return
		}
		r = withProxy(r, cfg.Web.ProxyToken)
		required := len(cfg.Staff.Logins) > 0
		if (cfg.Web.OnlyAtHome() || !required) && !fromHome(r) {
			http.Error(w, "only reachable from the home network", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			http.Error(w, "not from this page", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/login" {
			r.URL.Path = "/login.html"
		}
		// From outside, a session counts only for an employee with 2FA: one begun at home without
		// it does not.
		user := ""
		if required && !open[r.URL.Path] {
			if user = s.active(w, r); user != "" && !fromHome(r) && cfg.Staff.TOTP[user] == "" {
				user = ""
			}
		}
		if required && !open[r.URL.Path] && user == "" {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				fail(w, http.StatusUnauthorized, errors.New(say(r, "nicht angemeldet", "not logged in")))
			} else {
				http.Redirect(w, r, "/login", http.StatusFound)
			}
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin says a changing call comes from a page of this host: by its Origin, or Referer.
// Neither sent, as by curl, counts: a browser always sends one of them.
func sameOrigin(r *http.Request) bool {
	from := r.Header.Get("Origin")
	if from == "" {
		from = r.Header.Get("Referer")
	}
	if from == "" {
		return true
	}
	u, err := url.Parse(from)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// securityHeaders keep the page from being framed, sniffed or leaking where it is, and let it
// load only its own scripts.
func securityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
}

// SetPassword gives an employee a new password, as the settings page would — at least 8
// characters, an employee known — written into the configuration at configPath: the way back in
// from the terminal when it is forgotten.
func SetPassword(configPath, name, password string) error {
	cfg, err := config.ReadConfig(configPath)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if !slices.Contains(cfg.Staff.Names, name) {
		return fmt.Errorf("no employee %q (Settings › Company: %s)", name, strings.Join(cfg.Staff.Names, ", "))
	}
	if len(strings.TrimSpace(password)) < 8 {
		return errors.New("shorter than 8 characters — nothing changed")
	}
	hash, err := hashPassword(strings.TrimSpace(password))
	if err != nil {
		return err
	}
	if cfg.Staff.Logins == nil {
		cfg.Staff.Logins = map[string]string{}
	}
	cfg.Staff.Logins[name] = hash
	return config.SaveConfig(configPath, cfg)
}
