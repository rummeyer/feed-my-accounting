package datev

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"feed-my-accounting/internal/config"
)

// Endpoints are DATEV's addresses for one environment: the login's, from its OpenID
// configuration, and the APIs'.
type Endpoints struct {
	Authorize string
	Token     string
	Revoke    string
	// Documents is accounting:documents, version 2: the clients the login may work for, and
	// their Belege online, where receipts are uploaded.
	Documents string
}

// Sandbox and Production are the two environments: the Developer Portal's test one, and the real
// one, for an app DATEV has approved.
var (
	Sandbox = Endpoints{
		Authorize: "https://login.datev.de/openidsandbox/authorize",
		Token:     "https://sandbox-api.datev.de/token",
		Revoke:    "https://sandbox-api.datev.de/revoke",
		Documents: "https://accounting-documents.api.datev.de/platform-sandbox/v2",
	}
	Production = Endpoints{
		Authorize: "https://login.datev.de/openid/authorize",
		Token:     "https://api.datev.de/token",
		Revoke:    "https://api.datev.de/revoke",
		Documents: "https://accounting-documents.api.datev.de/platform/v2",
	}
)

// EndpointsFor are the environment's addresses the configuration chose.
func EndpointsFor(cfg config.DatevConfig) Endpoints {
	if cfg.Sandbox {
		return Sandbox
	}
	return Production
}

// TokenFile is where the login's token is kept, beside the configuration: only for its owner.
const TokenFile = "feed-my-accounting-datev.json"

// loginFor is how long a login started may be finished: DATEV's page, two factors and back.
const loginFor = 15 * time.Minute

// Token is what DATEV gave for the login: the access token for the APIs, until Expiry, and the
// refresh token for a new one without logging in again.
type Token struct {
	Access  string    `json:"access_token"`
	Refresh string    `json:"refresh_token"`
	Expiry  time.Time `json:"expiry"`
	// RefreshExpiry is when the refresh token runs out, if DATEV said: logging in is needed again.
	RefreshExpiry time.Time `json:"refresh_expiry,omitempty"`
	// Environment is "sandbox" or "production": a token is only good where it came from.
	Environment string    `json:"environment"`
	Since       time.Time `json:"since"`
}

// pending is a login started: its PKCE verifier, the nonce, and until when it may be finished.
type pending struct {
	Verifier string    `json:"verifier"`
	Nonce    string    `json:"nonce"`
	Until    time.Time `json:"until"`
}

// PendingFile keeps the logins started, beside the token: a restart between DATEV's login page
// and its way back loses none. For this program's user only, as the token.
const PendingFile = "feed-my-accounting-datev-pending.json"

// loadPending reads the logins started that are not too old yet; none without the file.
func (c *Connection) loadPending() {
	raw, err := os.ReadFile(filepath.Join(c.dir, PendingFile))
	if err != nil {
		return
	}
	var all map[string]pending
	if json.Unmarshal(raw, &all) != nil {
		return
	}
	now := time.Now()
	for k, p := range all {
		if now.Before(p.Until) {
			c.pending[k] = p
		}
	}
}

// savePending keeps the logins started; called with c.mu held. Failing, the login still works
// without a restart in between.
func (c *Connection) savePending() {
	if c.dir == "" {
		return
	}
	raw, err := json.Marshal(c.pending)
	if err != nil {
		return
	}
	path := filepath.Join(c.dir, PendingFile)
	if len(c.pending) == 0 {
		os.Remove(path)
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		os.Rename(tmp, path)
	}
}

// Connection is the way to DATEV: logins started, the token kept and renewed.
type Connection struct {
	dir    string
	client *http.Client

	mu      sync.Mutex
	pending map[string]pending // by state

	// endpoints are DATEV's addresses for the configuration: another in the tests.
	endpoints func(config.DatevConfig) Endpoints
}

// connections are the connections by folder: one for the page and the runs alike, so that a
// token is renewed once, not twice at the same moment.
var (
	connMu      sync.Mutex
	connections = map[string]*Connection{}
)

// For is the connection whose token is kept in dir — the same each time.
func For(dir string) *Connection {
	connMu.Lock()
	defer connMu.Unlock()
	if c, ok := connections[dir]; ok {
		return c
	}
	c := New(dir)
	connections[dir] = c
	return c
}

// New is the connection whose token is kept in dir, beside the configuration.
func New(dir string) *Connection {
	c := &Connection{dir: dir, client: &http.Client{Timeout: 30 * time.Second}, pending: map[string]pending{}, endpoints: EndpointsFor}
	c.loadPending()
	return c
}

func (c *Connection) tokenPath() string { return filepath.Join(c.dir, TokenFile) }

func environment(cfg config.DatevConfig) string {
	if cfg.Sandbox {
		return "sandbox"
	}
	return "production"
}

// usable says what is missing for logging in: an app's client ID and secret, a redirect URI.
func usable(cfg config.DatevConfig) error {
	switch {
	case strings.TrimSpace(cfg.ClientID) == "" || cfg.ClientSecret == "":
		return errors.New("client ID and secret of the DATEV app are not set")
	case strings.TrimSpace(cfg.RedirectURI) == "":
		return errors.New("the redirect URI of the DATEV app is not set")
	}
	return nil
}

func scopes(cfg config.DatevConfig) string {
	if s := strings.Join(strings.Fields(cfg.Scopes), " "); s != "" {
		return s
	}
	return config.DefaultDatevScopes
}

// random is n random bytes, URL-safe base64 without padding.
func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Start is the address of DATEV's login page for a new login: with a state to know it again by,
// and PKCE, so that only this program can turn its code into a token.
func (c *Connection) Start(cfg config.DatevConfig) (string, error) {
	if err := usable(cfg); err != nil {
		return "", err
	}
	state, verifier, nonce := random(24), random(48), random(24)
	sum := sha256.Sum256([]byte(verifier))
	c.mu.Lock()
	now := time.Now()
	for k, p := range c.pending {
		if now.After(p.Until) {
			delete(c.pending, k)
		}
	}
	c.pending[state] = pending{Verifier: verifier, Nonce: nonce, Until: now.Add(loginFor)}
	c.savePending()
	c.mu.Unlock()
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {strings.TrimSpace(cfg.ClientID)},
		"redirect_uri":          {strings.TrimSpace(cfg.RedirectURI)},
		"scope":                 {scopes(cfg)},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	return c.endpoints(cfg).Authorize + "?" + q.Encode(), nil
}

// ErrUnknownLogin is a state no login was started with here, or one too old.
var ErrUnknownLogin = errors.New("this login was not started here, or it took too long: log in anew")

// Finish takes what DATEV sent back to the redirect URI — the query of the address, or the
// whole address pasted — and turns its code into a token, kept for the next calls.
func (c *Connection) Finish(cfg config.DatevConfig, query url.Values) error {
	if msg := query.Get("error"); msg != "" {
		if d := query.Get("error_description"); d != "" {
			msg += ": " + d
		}
		return fmt.Errorf("DATEV: %s", msg)
	}
	state, code := query.Get("state"), query.Get("code")
	c.mu.Lock()
	p, ok := c.pending[state]
	if ok {
		delete(c.pending, state)
		c.savePending()
	}
	c.mu.Unlock()
	if !ok || state == "" || time.Now().After(p.Until) {
		return ErrUnknownLogin
	}
	if code == "" {
		return errors.New("DATEV sent no code back")
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {strings.TrimSpace(cfg.RedirectURI)},
		"code_verifier": {p.Verifier},
	}
	t, err := c.token(cfg, form)
	if err != nil {
		return err
	}
	return c.save(t)
}

// QueryOf is the query of a pasted address — the one the browser shows after DATEV's login — or
// of a pasted query alone.
func QueryOf(pasted string) (url.Values, error) {
	pasted = strings.TrimSpace(pasted)
	if i := strings.Index(pasted, "?"); i >= 0 {
		pasted = pasted[i+1:]
	}
	if i := strings.Index(pasted, "#"); i >= 0 {
		pasted = pasted[:i]
	}
	q, err := url.ParseQuery(pasted)
	if err != nil || (q.Get("code") == "" && q.Get("error") == "") {
		return nil, errors.New("that is not the address DATEV sent back to: it has no code")
	}
	return q, nil
}

// tokenReply is DATEV's token endpoint's answer.
type tokenReply struct {
	Access           string `json:"access_token"`
	Refresh          string `json:"refresh_token"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshExpiresIn int    `json:"refresh_token_expires_in"`
	Error            string `json:"error"`
	Description      string `json:"error_description"`
}

// token asks DATEV's token endpoint, the app authenticated with its client ID and secret.
func (c *Connection) token(cfg config.DatevConfig, form url.Values) (Token, error) {
	req, err := http.NewRequest(http.MethodPost, c.endpoints(cfg).Token, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(url.QueryEscape(strings.TrimSpace(cfg.ClientID)), url.QueryEscape(cfg.ClientSecret))
	resp, err := c.client.Do(req)
	if err != nil {
		return Token{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var r tokenReply
	_ = json.Unmarshal(body, &r)
	if resp.StatusCode != http.StatusOK || r.Access == "" {
		msg := r.Error
		if r.Description != "" {
			msg += ": " + r.Description
		}
		if msg == "" {
			msg = strings.TrimSpace(string(body))
			if len(msg) > 200 {
				msg = msg[:200]
			}
		}
		return Token{}, fmt.Errorf("DATEV token: %s (%s)", msg, resp.Status)
	}
	now := time.Now()
	t := Token{Access: r.Access, Refresh: r.Refresh, Expiry: now.Add(time.Duration(r.ExpiresIn) * time.Second), Environment: environment(cfg), Since: now}
	if r.RefreshExpiresIn > 0 {
		t.RefreshExpiry = now.Add(time.Duration(r.RefreshExpiresIn) * time.Second)
	}
	return t, nil
}

// save keeps the token, readable by this program's user only.
func (c *Connection) save(t Token) error {
	raw, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.tokenPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.tokenPath())
}

// Saved is the token kept; ok false without one.
func (c *Connection) Saved() (Token, bool) {
	raw, err := os.ReadFile(c.tokenPath())
	if err != nil {
		return Token{}, false
	}
	var t Token
	if json.Unmarshal(raw, &t) != nil || t.Access == "" {
		return Token{}, false
	}
	return t, true
}

// ErrNotLoggedIn is no login at DATEV kept for this environment: one is needed on the page.
var ErrNotLoggedIn = errors.New("not logged in at DATEV")

// Access is an access token good for a minute at least: the one kept, or a new one by the
// refresh token, kept in its place. A refresh token can be used once: one at a time.
func (c *Connection) Access(cfg config.DatevConfig) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.Saved()
	if !ok || t.Environment != environment(cfg) {
		return "", ErrNotLoggedIn
	}
	if time.Until(t.Expiry) > time.Minute {
		return t.Access, nil
	}
	if t.Refresh == "" {
		return "", ErrNotLoggedIn
	}
	fresh, err := c.token(cfg, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}})
	if err != nil {
		return "", fmt.Errorf("%w — log in at DATEV anew", err)
	}
	fresh.Since = t.Since
	// A refresh token may come anew, or not; how long logging in lasts stays as DATEV said.
	if fresh.Refresh == "" {
		fresh.Refresh = t.Refresh
	}
	if fresh.RefreshExpiry.IsZero() {
		fresh.RefreshExpiry = t.RefreshExpiry
	}
	if err := c.save(fresh); err != nil {
		return "", err
	}
	return fresh.Access, nil
}

// Logout forgets the token, and tells DATEV to revoke its refresh token.
func (c *Connection) Logout(cfg config.DatevConfig) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.Saved()
	if ok && t.Refresh != "" && usable(cfg) == nil {
		form := url.Values{"token": {t.Refresh}, "token_type_hint": {"refresh_token"}}
		if req, err := http.NewRequest(http.MethodPost, c.endpoints(cfg).Revoke, strings.NewReader(form.Encode())); err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetBasicAuth(url.QueryEscape(strings.TrimSpace(cfg.ClientID)), url.QueryEscape(cfg.ClientSecret))
			if resp, err := c.client.Do(req); err == nil {
				resp.Body.Close()
			}
		}
	}
	if err := os.Remove(c.tokenPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Client is a client of the tax adviser's, as DATEV lists it: who, its numbers, and the data
// services set up for it.
type Client struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	ConsultantNumber int      `json:"consultantNumber"`
	ClientNumber     int      `json:"clientNumber"`
	Services         []string `json:"services"`
}

// Clients are the clients the one logged in may work for.
func (c *Connection) Clients(cfg config.DatevConfig) ([]Client, error) {
	var raw []map[string]any
	if err := c.get(cfg, c.endpoints(cfg).Documents+"/clients", &raw); err != nil {
		return nil, err
	}
	out := make([]Client, 0, len(raw))
	for _, r := range raw {
		cl := Client{ID: str(r["id"]), Name: str(r["name"]), ConsultantNumber: num(r["consultant_number"]), ClientNumber: num(r["client_number"])}
		if services, ok := r["services"].([]any); ok {
			for _, s := range services {
				if m, ok := s.(map[string]any); ok && str(m["name"]) != "" {
					cl.Services = append(cl.Services, str(m["name"]))
				}
			}
		}
		out = append(out, cl)
	}
	return out, nil
}

// get calls an API with the access token and the app's client ID, as DATEV asks.
func (c *Connection) get(cfg config.DatevConfig, address string, into any) error {
	access, err := c.Access(cfg)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("X-DATEV-Client-Id", strings.TrimSpace(cfg.ClientID))
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("DATEV %s: %s %s", req.URL.Path, resp.Status, msg)
	}
	return json.Unmarshal(body, into)
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return fmt.Sprint(int64(x))
	}
	return ""
}

func num(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		var n int
		fmt.Sscan(x, &n)
		return n
	}
	return 0
}
