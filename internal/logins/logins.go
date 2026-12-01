package logins

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"feed-my-accounting/internal/browser"
	"feed-my-accounting/internal/config"
)

// The login gate: a site whose bot check takes a run's logins for an attacker — Vodafone reset
// the password after three on three days, and blocked the address after a day of tries with it
// (13.–17.11.2026) — is logged into once in 28 days at the most: once a month, February's too.
// Each login is noted beside the configuration, in feed-my-accounting-logins.json.

const loginsFile = "feed-my-accounting-logins.json"

// gapDays is how many days after a login another is held back, counted in days, not hours:
// the books closed on the 31st of January in the evening, February's 28th in the morning is
// 28 days on all the same.
const gapDays = 28

// allowedFrom is when a login after one at last is allowed: the start of the day gapDays on.
func AllowedFrom(last time.Time) time.Time {
	return time.Date(last.Year(), last.Month(), last.Day()+gapDays, 0, 0, 0, 0, last.Location())
}

var loginsMu sync.Mutex

// errGated is a login held back by the gate: run anyway only when someone says so.
var ErrGated = errors.New("login gate")

// gatedError says when the last login was, and why another is held back.
type gatedError struct {
	site string
	last time.Time
}

// Error says when the gate opens again, and why it is shut.
func (e gatedError) Error() string {
	return fmt.Sprintf("%s: logged in already on %s — once a month only, the next from %s; another login this soon risks the account being blocked",
		SiteName(e.site), e.last.Format("02.01.2006 15:04"), AllowedFrom(e.last).Format("02.01.2006"))
}

// Unwrap makes a gatedError an errGated for errors.Is.
func (e gatedError) Unwrap() error { return ErrGated }

// siteName is a site as the messages name it: vodafone, Vodafone.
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

// readLogins are the logins noted, by site, oldest first.
func ReadLogins(cfg *config.Config) map[string][]time.Time {
	lg := map[string][]time.Time{}
	if path := loginsPath(cfg); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &lg)
		}
	}
	return lg
}

// lastLogin is the site's latest login noted, if there is one.
func LastLogin(cfg *config.Config, site string) (time.Time, bool) {
	loginsMu.Lock()
	defer loginsMu.Unlock()
	times := ReadLogins(cfg)[site]
	if len(times) == 0 {
		return time.Time{}, false
	}
	return times[len(times)-1], true
}

// loginGate holds a login to site back within 28 days of the last.
func LoginGate(cfg *config.Config, site string, now time.Time) error {
	last, ok := LastLogin(cfg, site)
	if ok && now.Before(AllowedFrom(last)) {
		return gatedError{site, last}
	}
	return nil
}

// nextLogin is when the gate lets a login to site through again; zero if it does now.
func NextLogin(cfg *config.Config, site string, now time.Time) time.Time {
	if last, ok := LastLogin(cfg, site); ok && now.Before(AllowedFrom(last)) {
		return AllowedFrom(last)
	}
	return time.Time{}
}

// withLogin runs a login to site, noted as one — unless it ended for want of someone in the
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
	if data, err := json.MarshalIndent(lg, "", "  "); err == nil {
		_ = os.WriteFile(path, data, 0o600)
	}
}

// recordLogin notes a login to site at at, the last twelve kept.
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
	if data, err := json.MarshalIndent(lg, "", "  "); err == nil {
		_ = os.WriteFile(path, data, 0o600)
	}
}
