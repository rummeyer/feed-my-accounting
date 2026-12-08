package closing

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/jobs"
	"feed-my-accounting/internal/ledger"
	mailreceipts "feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/notify"
)

func TestClosingSaysWhatAMonthWaitsFor(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	cfg.Schedule = []config.ScheduleEntry{
		{Job: "apple-invoice", Cron: "0 7 3 * *", Enabled: true},
		{Job: "vodafone-invoice", Cron: "0 7 21 * *", Enabled: true},
		{Job: "mail-receipts", Cron: "0 7 L * *", Enabled: true},
	}
	cfg.MailReceipts.Rules = []mailreceipts.Rule{{Name: "Anthropic", From: "mail.anthropic.com"}, {Name: "Strato", From: "strato.de"}, {Name: "Alt", From: "x.de", Off: true}}
	l := ledger.LedgerOf(cfg)
	_ = l.Record("Anthropic", []email.Attachment{{Filename: "11_2026_Rechnung_Anthropic_12112026.pdf", Data: []byte("a")}})
	_ = l.Checked("Apple", time.Date(2026, 11, 3, 0, 0, 0, 0, time.Local)) // looked, nothing there
	d, _ := l.Data()
	last := map[string]jobs.Job{"vodafone-invoice": {Kind: "vodafone-invoice", Status: "failed", Error: "login failed"}}
	rows := Closing(cfg, d, time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local), last, time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local))

	by := map[string]closingRow{}
	var names []string
	for _, r := range rows {
		by[r.Source] = r
		names = append(names, r.Source)
	}
	if got := strings.Join(names, ","); got != "Apple,Vodafone,Anthropic,Strato" {
		t.Errorf("sources: %s", got)
	}
	if r := by["Anthropic"]; r.Open || len(r.Docs) != 1 {
		t.Errorf("Anthropic sent one: %+v", r)
	}
	if r := by["Apple"]; r.Open || r.Checked.IsZero() {
		t.Errorf("Apple looked and found nothing: done %+v", r)
	}
	if r := by["Vodafone"]; !r.Open || r.Failed != "login failed" {
		t.Errorf("Vodafone still open, its last run failed: %+v", r)
	}
	if r := by["Strato"]; !r.Open || !r.Rule {
		t.Errorf("Strato, a rule the schedule runs, still open: %+v", r)
	}
	if by["Anthropic"].Next.IsZero() {
		t.Error("the next run of a scheduled source")
	}
}

// A module switched off: not listed, not waited for — the further senders with theirs.
func TestClosingLeavesOutModulesOff(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir(), Off: []string{"vodafone-invoice", "mail-receipts", "travel-expense"}}
	cfg.Schedule = []config.ScheduleEntry{{Job: "vodafone-invoice", Cron: "0 7 21 * *", Enabled: true}, {Job: "apple-invoice", Cron: "0 7 10 * *", Enabled: true}, {Job: "mail-receipts", Cron: "0 7 L * *", Enabled: true}, {Job: "harvest-invoice", Cron: "0 16 LW * *", Enabled: true}}
	cfg.MailReceipts.Rules = []mailreceipts.Rule{{Name: "Strato", From: "strato.de"}}
	d, _ := ledger.LedgerOf(cfg).Data()
	var names []string
	for _, r := range Closing(cfg, d, time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local), nil, time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local)) {
		names = append(names, r.Source)
	}
	if got := strings.Join(names, ","); got != "Kundenrechnung,Apple" {
		t.Errorf("sources: %s", got)
	}
}

func TestReminderNamesWhatIsOpen(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got = append(got, r.Form.Get("title")+": "+r.Form.Get("message")+" @"+r.Form.Get("device"))
		w.Write([]byte(`{"status":1}`))
	}))
	defer srv.Close()
	old := notify.PushoverURL
	notify.PushoverURL = srv.URL
	defer func() { notify.PushoverURL = old }()

	cfg := &config.Config{}
	cfg.Notify.Pushover.Enabled, cfg.Notify.Pushover.Token, cfg.Notify.Pushover.User, cfg.Notify.Pushover.Device = true, "t", "u", "iPhone"
	month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	RemindClosing(cfg, []closingRow{{Source: "Apple"}, {Source: "Vodafone", Open: true}, {Source: "Strato", Open: true}}, month)
	RemindClosing(cfg, []closingRow{{Source: "Apple"}}, month)
	if len(got) != 1 || !strings.Contains(got[0], "November 2026") || !strings.Contains(got[0], "Vodafone, Strato") || !strings.HasSuffix(got[0], "@iPhone") {
		t.Errorf("one notification of what is open, none when complete: %q", got)
	}
	cfg.Notify.Pushover.Enabled = false
	if err := notify.Push(cfg, "x", "y"); err != nil || len(got) != 1 {
		t.Error("switched off, nothing is sent")
	}
}

// No days away in the month: no travel expenses waited for. A month said to have no customer
// invoice: not open, and done without one.
func TestClosingWithoutTravelOrInvoice(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	cfg.Staff.Current = "Max Mustermann"
	cfg.Schedule = []config.ScheduleEntry{{Job: "travel-expense", Cron: "0 7 5 * *", Enabled: true}, {Job: "harvest-invoice", Cron: "0 16 LW * *", Enabled: true}}
	month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local)
	l := ledger.LedgerOf(cfg)
	sources := func() (string, []closingRow) {
		d, _ := l.Data()
		rows := Closing(cfg, d, month, nil, now)
		var names []string
		for _, r := range rows {
			names = append(names, r.Source)
		}
		return strings.Join(names, ","), rows
	}
	if got, _ := sources(); strings.Contains(got, "Reisekosten") {
		t.Errorf("no client, no days away: %s", got)
	}
	cfg.TravelExpense.Clients = []config.Client{{ID: "1", Name: "Globex", Distance: 20}}
	if got, _ := sources(); !strings.HasPrefix(got, "Reisekosten,") {
		t.Errorf("days away: %s", got)
	}
	cfg.TravelExpense.Clients = nil
	_, rows := sources()
	if !rows[0].Open || ClosingState(rows) == "done" {
		t.Fatalf("invoice open: %+v", rows)
	}
	if err := l.SetNone("Kundenrechnung", month, true); err != nil {
		t.Fatal(err)
	}
	if _, rows = sources(); rows[0].Open || rows[0].None.IsZero() || ClosingState(rows) != "done" {
		t.Errorf("no invoice this month: %+v %s", rows[0], ClosingState(rows))
	}
	_ = l.SetNone("Kundenrechnung", month, false)
	if _, rows = sources(); !rows[0].Open {
		t.Errorf("taken back: %+v", rows[0])
	}
}
