package web

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/datev"
)

// The login at DATEV, on Einstellungen › DATEV: the tax adviser logs in at DATEV's page with his
// DATEV access, and DATEV sends the browser back to the redirect URI with a code. Where that
// reaches this program, it is finished at once; where not — a redirect URI on localhost, the
// browser on another computer — the address the browser shows is pasted on the page.

// datevConfig is the DATEV section of the configuration as saved now.
func (s *server) datevConfig(w http.ResponseWriter) (config.DatevConfig, bool) {
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return config.DatevConfig{}, false
	}
	return cfg.Datev, true
}

// datevStatus says whether a login at DATEV is kept, where, and since when.
func (s *server) datevStatus(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.datevConfig(w)
	if !ok {
		return
	}
	out := map[string]any{"sandbox": cfg.Sandbox, "loggedIn": false}
	if t, ok := s.datev.Saved(); ok {
		out["loggedIn"] = t.Environment == map[bool]string{true: "sandbox", false: "production"}[cfg.Sandbox]
		out["environment"] = t.Environment
		out["since"] = t.Since
		if !t.RefreshExpiry.IsZero() {
			out["until"] = t.RefreshExpiry
		}
	}
	reply(w, out)
}

// datevLogin starts a login: the address of DATEV's login page, for the page to open.
func (s *server) datevLogin(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.datevConfig(w)
	if !ok {
		return
	}
	address, err := s.datev.Start(cfg)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	log.Printf("DATEV: login started (%s), back by %s", map[bool]string{true: "sandbox", false: "production"}[cfg.Sandbox], cfg.RedirectURI)
	reply(w, map[string]string{"url": address})
}

// datevCallback is where DATEV sends the browser back: the login finished, and the page shown
// again, saying how it went.
func (s *server) datevCallback(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.ReadConfig(s.configPath)
	if err == nil {
		err = s.datev.Finish(cfg.Datev, r.URL.Query())
	}
	// The way back twice — a browser loading it again: the first finished it, the second's state
	// is used up. Logged in a moment ago, that is no failure.
	if errors.Is(err, datev.ErrUnknownLogin) {
		if t, ok := s.datev.Saved(); ok && time.Since(t.Since) < 2*time.Minute {
			log.Printf("DATEV: the way back a second time, logged in already")
			http.Redirect(w, r, "/?datev=ok#settings", http.StatusSeeOther)
			return
		}
	}
	result := "ok"
	if err != nil {
		result = err.Error()
		log.Printf("DATEV: login not finished: %v", err)
	} else {
		log.Printf("DATEV: logged in, token kept")
	}
	http.Redirect(w, r, "/?datev="+url.QueryEscape(result)+"#settings", http.StatusSeeOther)
}

// datevFinish finishes a login with the address pasted: the one DATEV sent the browser to.
func (s *server) datevFinish(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
	}
	if !read(w, r, &in) {
		return
	}
	cfg, ok := s.datevConfig(w)
	if !ok {
		return
	}
	q, err := datev.QueryOf(in.URL)
	if err == nil {
		err = s.datev.Finish(cfg, q)
	}
	if err != nil {
		log.Printf("DATEV: login not finished (address pasted): %v", err)
		fail(w, http.StatusBadRequest, err)
		return
	}
	log.Printf("DATEV: logged in (address pasted), token kept")
	reply(w, map[string]bool{"ok": true})
}

// datevLogout forgets the login, and has DATEV revoke it.
func (s *server) datevLogout(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.datevConfig(w)
	if !ok {
		return
	}
	done(w, s.datev.Logout(cfg))
}

// datevClients are the clients the one logged in at DATEV may work for.
func (s *server) datevClients(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.datevConfig(w)
	if !ok {
		return
	}
	clients, err := s.datev.Clients(cfg)
	if errors.Is(err, datev.ErrNotLoggedIn) {
		fail(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]any{"clients": clients, "at": time.Now()})
}

// invoicesOn lets a customer invoice's call through only while the invoices are on: with DATEV
// chosen, refused, as the page greys them out.
func (s *server) invoicesOn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg, err := config.ReadConfig(s.configPath)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		if cfg.InvoicesOff() {
			fail(w, http.StatusConflict, config.ErrInvoicesOff)
			return
		}
		next(w, r)
	}
}
