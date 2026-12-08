package web

import (
	"strings"
	"testing"

	"feed-my-accounting/internal/config"
)

// The settings and the schedule saved at one press: the hidden entry neither lost nor doubled —
// kept by the jobs the page loaded the list without.
func TestScheduleSavedWithHidden(t *testing.T) {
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
	if w := call(s, "PUT", "/api/schedule?hidden=", home, two); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	// Loaded with DATEV, invoice-mails hidden; sevDesk saved before the schedule at the same press.
	setProvider(config.ProviderDatevMail)
	setProvider("")
	if w := call(s, "PUT", "/api/schedule?hidden=invoice-mails", home, `[{"job":"apple-invoice","cron":"0 8 10 * *"}]`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if got := strings.Join(jobsOf(), ","); got != "apple-invoice,invoice-mails" {
		t.Errorf("hidden lost: %s", got)
	}
	// Loaded with sevDesk, invoice-mails sent along; DATEV saved before it: not doubled.
	setProvider(config.ProviderDatevMail)
	if w := call(s, "PUT", "/api/schedule?hidden=", home, two); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if got := strings.Join(jobsOf(), ","); got != "apple-invoice,invoice-mails" {
		t.Errorf("doubled: %s", got)
	}
}

// A module switched off: its entries left out of the list and its job out of the choice, kept in
// the file; the closing neither lists nor waits for it.
func TestModuleOff(t *testing.T) {
	s := testServer(t, false, true)
	cfg, _ := config.ReadConfig(s.configPath)
	cfg.Off = []string{"vodafone-invoice"}
	cfg.Schedule = []config.ScheduleEntry{{Job: "vodafone-invoice", Cron: "0 7 21 * *", Enabled: true}, {Job: "apple-invoice", Cron: "0 7 10 * *", Enabled: true}}
	if err := config.SaveConfig(s.configPath, cfg); err != nil {
		t.Fatal(err)
	}
	w := call(s, "GET", "/api/schedule", home, "")
	body := w.Body.String()
	if strings.Contains(body, `"job":"vodafone-invoice"`) || strings.Contains(body, `"vodafone-invoice":`) || !strings.Contains(body, `"hidden":["vodafone-invoice"]`) {
		t.Errorf("shown: %s", body)
	}
	if w := call(s, "PUT", "/api/schedule?hidden=vodafone-invoice", home, `[{"job":"apple-invoice","cron":"0 8 10 * *"}]`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	cfg, _ = config.ReadConfig(s.configPath)
	if len(cfg.Schedule) != 2 {
		t.Errorf("entry lost: %+v", cfg.Schedule)
	}
}
