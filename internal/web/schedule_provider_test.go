package web

import (
	"strings"
	"testing"

	"feed-my-accounting/internal/config"
)

// The provider and the schedule saved at one press: the hidden entry neither lost nor doubled —
// kept by the provider the page loaded the list under.
func TestScheduleSavedWithTheProvider(t *testing.T) {
	s := testServer(t, false, true)
	jobsOf := func() []string {
		cfg, err := config.ReadConfig(s.configPath)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range cfg.Schedule {
			out = append(out, e.Job)
		}
		return out
	}
	setProvider := func(p string) {
		cfg, _ := config.ReadConfig(s.configPath)
		cfg.Accounting.Provider = p
		if err := config.SaveConfig(s.configPath, cfg); err != nil {
			t.Fatal(err)
		}
	}
	two := `[{"job":"apple-invoice","cron":"0 7 10 * *"},{"job":"invoice-mails","cron":"0 7 1 * *"}]`
	if w := call(s, "PUT", "/api/schedule?provider=sevdesk", home, two); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	// Loaded with DATEV, invoice-mails hidden; sevDesk saved before the schedule at the same press.
	setProvider(config.ProviderDatevMail)
	setProvider("")
	if w := call(s, "PUT", "/api/schedule?provider=datev-mail", home, `[{"job":"apple-invoice","cron":"0 8 10 * *"}]`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if got := strings.Join(jobsOf(), ","); got != "apple-invoice,invoice-mails" {
		t.Errorf("hidden lost: %s", got)
	}
	// Loaded with sevDesk, invoice-mails sent along; DATEV saved before it: not doubled.
	setProvider(config.ProviderDatevMail)
	if w := call(s, "PUT", "/api/schedule?provider=sevdesk", home, two); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if got := strings.Join(jobsOf(), ","); got != "apple-invoice,invoice-mails" {
		t.Errorf("doubled: %s", got)
	}
}
