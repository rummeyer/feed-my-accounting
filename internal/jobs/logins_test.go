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

// Several expressions split by ";": the job runs when any matches; the next run is the earliest.
func TestCronSeveral(t *testing.T) {
	spec, err := ParseCron("0 6 * * 1; 0 18 L * *")
	if err != nil {
		t.Fatal(err)
	}
	mon := time.Date(2026, 12, 14, 6, 0, 0, 0, time.Local)   // a Monday
	last := time.Date(2026, 12, 31, 18, 0, 0, 0, time.Local) // a Thursday, the last
	if !spec.Matches(mon) || !spec.Matches(last) || spec.Matches(mon.Add(time.Hour)) || spec.Matches(last.AddDate(0, 0, -1)) {
		t.Error("matches")
	}
	if got := spec.next(time.Date(2026, 12, 28, 7, 0, 0, 0, time.Local)); !got.Equal(last) {
		t.Errorf("next %v", got)
	}
	// Months of the second only: the first's months no hindrance.
	spec, _ = ParseCron("0 7 1 JAN *; 0 7 1 JUN *")
	if got := spec.next(time.Date(2026, 2, 1, 0, 0, 0, 0, time.Local)); !got.Equal(time.Date(2026, 6, 1, 7, 0, 0, 0, time.Local)) {
		t.Errorf("next in June: %v", got)
	}
	for _, bad := range []string{"0 6 * * 1; 0 18", ";", "0 6 * * 1,"} {
		if _, err := ParseCron(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
}
