package datev

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
)

// fakeDatev is DATEV's token endpoint and clients API, as far as the login uses them.
type fakeDatev struct {
	challenge string // the code challenge of the login started
	refreshes int
	expiresIn int
}

func (f *fakeDatev) server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			id, secret, ok := r.BasicAuth()
			if !ok || id != "app-id" || secret != "app-secret" {
				http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
				return
			}
			_ = r.ParseForm()
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if r.Form.Get("code") != "the-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || r.Form.Get("redirect_uri") != "https://fma.example/api/datev/callback" {
					http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": f.expiresIn, "refresh_token_expires_in": 3600 * 24 * 11})
			case "refresh_token":
				f.refreshes++
				if r.Form.Get("refresh_token") != "refresh-1" {
					http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"access_token": "access-2", "refresh_token": "refresh-2", "expires_in": 900})
			}
		case "/clients":
			if r.Header.Get("Authorization") != "Bearer access-2" && r.Header.Get("Authorization") != "Bearer access-1" || r.Header.Get("X-DATEV-Client-Id") != "app-id" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`[{"id":"455148-1","name":"Acme GmbH","consultant_number":455148,"client_number":1,"services":[{"name":"accountingDocuments"},{"name":"accountingExtf"}]}]`))
		}
	}))
}

func testConnection(t *testing.T, f *fakeDatev) (*Connection, config.DatevConfig) {
	srv := f.server(t)
	t.Cleanup(srv.Close)
	c := New(t.TempDir())
	c.endpoints = func(config.DatevConfig) Endpoints {
		return Endpoints{Authorize: "https://login.example/authorize", Token: srv.URL + "/token", Revoke: srv.URL + "/revoke", Clients: srv.URL + "/clients"}
	}
	cfg := config.DatevConfig{Enabled: true, Sandbox: true, ClientID: "app-id", ClientSecret: "app-secret", RedirectURI: "https://fma.example/api/datev/callback"}
	return c, cfg
}

// login starts a login and finishes it as DATEV's redirect would.
func login(t *testing.T, c *Connection, cfg config.DatevConfig, f *fakeDatev) {
	t.Helper()
	address, err := c.Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(address)
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "app-id" || q.Get("scope") != config.DefaultDatevScopes || q.Get("nonce") == "" {
		t.Fatalf("login address: %s", address)
	}
	f.challenge = q.Get("code_challenge")
	pasted := "https://fma.example/api/datev/callback?code=the-code&state=" + url.QueryEscape(q.Get("state"))
	back, err := QueryOf(pasted)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Finish(cfg, back); err != nil {
		t.Fatal(err)
	}
}

func TestLoginKeepsTheTokenForItsOwnerOnly(t *testing.T) {
	f := &fakeDatev{expiresIn: 900}
	c, cfg := testConnection(t, f)
	login(t, c, cfg, f)
	tok, ok := c.Saved()
	if !ok || tok.Access != "access-1" || tok.Refresh != "refresh-1" || tok.Environment != "sandbox" || tok.RefreshExpiry.IsZero() {
		t.Fatalf("token: %+v", tok)
	}
	info, err := os.Stat(filepath.Join(c.dir, TokenFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token file: %v %v", info.Mode(), err)
	}
	clients, err := c.Clients(cfg)
	if err != nil || len(clients) != 1 || clients[0].Name != "Acme GmbH" || clients[0].ConsultantNumber != 455148 || clients[0].ClientNumber != 1 || len(clients[0].Services) != 2 {
		t.Fatalf("clients: %+v %v", clients, err)
	}
}

func TestAStateIsUsedOnceAndOnlyFromHere(t *testing.T) {
	f := &fakeDatev{expiresIn: 900}
	c, cfg := testConnection(t, f)
	if err := c.Finish(cfg, url.Values{"code": {"the-code"}, "state": {"made-up"}}); err != ErrUnknownLogin {
		t.Fatalf("a state not started here: %v", err)
	}
	address, _ := c.Start(cfg)
	u, _ := url.Parse(address)
	f.challenge = u.Query().Get("code_challenge")
	back := url.Values{"code": {"the-code"}, "state": {u.Query().Get("state")}}
	if err := c.Finish(cfg, back); err != nil {
		t.Fatal(err)
	}
	if err := c.Finish(cfg, back); err != ErrUnknownLogin {
		t.Fatalf("the same state again: %v", err)
	}
	if err := c.Finish(cfg, url.Values{"error": {"access_denied"}, "error_description": {"cancelled"}}); err == nil || !strings.Contains(err.Error(), "access_denied") {
		t.Fatalf("an error from DATEV: %v", err)
	}
}

func TestAnExpiredTokenIsRenewedByItsRefreshToken(t *testing.T) {
	f := &fakeDatev{expiresIn: 30} // less than the minute it must be good for
	c, cfg := testConnection(t, f)
	login(t, c, cfg, f)
	access, err := c.Access(cfg)
	if err != nil || access != "access-2" || f.refreshes != 1 {
		t.Fatalf("access %q, %d refreshes, %v", access, f.refreshes, err)
	}
	tok, _ := c.Saved()
	if tok.Refresh != "refresh-2" || time.Until(tok.Expiry) < 10*time.Minute || tok.RefreshExpiry.IsZero() {
		t.Fatalf("kept: %+v", tok)
	}
	if access, _ := c.Access(cfg); access != "access-2" || f.refreshes != 1 {
		t.Fatal("a good token is not renewed")
	}
}

func TestATokenIsOnlyGoodWhereItCameFrom(t *testing.T) {
	f := &fakeDatev{expiresIn: 900}
	c, cfg := testConnection(t, f)
	login(t, c, cfg, f)
	cfg.Sandbox = false
	if _, err := c.Access(cfg); err != ErrNotLoggedIn {
		t.Fatalf("a sandbox token in production: %v", err)
	}
}

func TestLoggingInNeedsTheApp(t *testing.T) {
	c := New(t.TempDir())
	if _, err := c.Start(config.DatevConfig{RedirectURI: "https://fma.example/cb"}); err == nil {
		t.Fatal("no client ID")
	}
	if _, err := c.Start(config.DatevConfig{ClientID: "a", ClientSecret: "b"}); err == nil {
		t.Fatal("no redirect URI")
	}
	if _, err := QueryOf("https://fma.example/"); err == nil {
		t.Fatal("an address without a code")
	}
}
