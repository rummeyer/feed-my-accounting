package jobs

import (
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/logins"
)

// A login to Vodafone the day before holds no run back: the login gate is gone.
func TestRunTimesNotHeldBackByALogin(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	from := time.Date(2026, 11, 17, 8, 30, 0, 0, time.Local)
	logins.RecordLogin(cfg, "vodafone", from)
	spec, err := ParseCron("0 7 * * *")
	if err != nil {
		t.Fatal(err)
	}
	times := RunTimes(cfg, "vodafone-invoice", spec, from, 3)
	if len(times) != 3 || !times[0].Equal(time.Date(2026, 11, 18, 7, 0, 0, 0, time.Local)) {
		t.Errorf("runs %v, want daily from the 18th", times)
	}
}

// Vodafone's run of a month whose Mobilfunk and Kabel are in the books is not one to come: it
// would not log in. One of the two in only, it still is.
func TestRunTimesSkipVodafoneMonthInTheBooks(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	l := ledger.LedgerOf(cfg)
	at := func(name string) email.Attachment {
		return email.Attachment{Filename: name, Key: name, Data: []byte(name)}
	}
	if err := l.Record("Vodafone", []email.Attachment{at("12_2026_Rechnung_Vodafone_Mobilfunk.pdf")}); err != nil {
		t.Fatal(err)
	}
	spec, err := ParseCron("30 7 21 * *")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 12, 11, 9, 0, 0, 0, time.Local)
	if times := RunTimes(cfg, "vodafone-invoice", spec, from, 1); len(times) != 1 || times[0].Month() != time.December {
		t.Errorf("Kabel missing: runs %v, want the 21.12.", times)
	}
	if err := l.Record("Vodafone", []email.Attachment{at("12_2026_Rechnung_Vodafone_Kabel.pdf")}); err != nil {
		t.Fatal(err)
	}
	if times := RunTimes(cfg, "vodafone-invoice", spec, from, 1); len(times) != 1 || !times[0].Equal(time.Date(2027, 1, 21, 7, 30, 0, 0, time.Local)) {
		t.Errorf("both in: runs %v, want the 21.01.", times)
	}
	// Another job at the same time is not skipped.
	if times := RunTimes(cfg, "apple-invoice", spec, from, 1); len(times) != 1 || times[0].Month() != time.December {
		t.Errorf("apple: runs %v, want the 21.12.", times)
	}
}
