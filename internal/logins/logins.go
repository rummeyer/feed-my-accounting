package logins

import (
	"log"
	"path/filepath"
	"sync"
	"time"

	"feed-my-accounting/internal/browser"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/jsonfile"
)

// Each login to Amazon and Vodafone is noted beside the configuration, in
// feed-my-accounting-logins.json: the last sign-in shown on Receipts. No gate holds a login
// back any more (10.12.2026): both keep their login in a browser profile, so a run signs in
// anew only when it has run out.

const loginsFile = "feed-my-accounting-logins.json"

var loginsMu sync.Mutex

// SiteName is a site as the messages name it: vodafone, Vodafone.
func SiteName(site string) string {
	switch site {
	case "vodafone":
		return "Vodafone"
	case "amazon":
		return "Amazon"
	}
	return site
}

// loginsPath is the file beside the configuration where the logins are noted; empty without one.
func loginsPath(cfg *config.Config) string {
	if cfg.Dir == "" {
		return ""
	}
	return filepath.Join(cfg.Dir, loginsFile)
}

// ReadLogins are the logins noted, by site, oldest first.
func ReadLogins(cfg *config.Config) map[string][]time.Time {
	lg := map[string][]time.Time{}
	if path := loginsPath(cfg); path != "" {
		_ = jsonfile.Read(path, &lg)
	}
	return lg
}

// LastLogin is the site's latest login noted, if there is one.
func LastLogin(cfg *config.Config, site string) (time.Time, bool) {
	loginsMu.Lock()
	defer loginsMu.Unlock()
	times := ReadLogins(cfg)[site]
	if len(times) == 0 {
		return time.Time{}, false
	}
	return times[len(times)-1], true
}

// WithLogin runs a login to site, noted as one — unless it ended for want of someone in the
// live view: no code given, nobody there at the schedule's run (17.11.2026). Then no login
// was made, and one by hand, with the code, may follow at once.
func WithLogin(cfg *config.Config, site string, run func() error) error {
	if cfg.LoginTest {
		log.Printf("%s: login test, not counted as a login", SiteName(site))
		return run()
	}
	at := time.Now()
	RecordLogin(cfg, site, at)
	err := run()
	if browser.Unanswered(err) {
		dropLogin(cfg, site, at)
		log.Printf("%s: nobody in the live view, not counted as a login", SiteName(site))
	}
	return err
}

// dropLogin takes the login to site at at off the notes again.
func dropLogin(cfg *config.Config, site string, at time.Time) {
	path := loginsPath(cfg)
	if path == "" {
		return
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	lg := ReadLogins(cfg)
	times := lg[site][:0]
	for _, t := range lg[site] {
		if !t.Equal(at) {
			times = append(times, t)
		}
	}
	if len(times) == 0 {
		delete(lg, site)
	} else {
		lg[site] = times
	}
	_ = jsonfile.Write(path, lg)
}

// RecordLogin notes a login to site at at, the last twelve kept.
func RecordLogin(cfg *config.Config, site string, at time.Time) {
	path := loginsPath(cfg)
	if path == "" {
		return
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	lg := ReadLogins(cfg)
	times := append(lg[site], at)
	if len(times) > 12 {
		times = times[len(times)-12:]
	}
	lg[site] = times
	_ = jsonfile.Write(path, lg)
}
