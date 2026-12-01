package jobs

import (
	"errors"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/logins"
)

func TestRunTimesSkipGated(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	at := func(s string) time.Time {
		v, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		return v
	}
	spec, err := ParseCron("0 7 * * *") // daily: only every 28th day may log in
	if err != nil {
		t.Fatal(err)
	}
	logins.RecordLogin(cfg, "vodafone", at("2026-11-17 08:30"))
	got := RunTimes(cfg, "vodafone-invoice", spec, at("2026-11-18 00:00"), 2)
	if len(got) != 2 || !got[0].Equal(at("2026-12-15 07:00")) || !got[1].Equal(at("2027-01-12 07:00")) {
		t.Errorf("got %v", got)
	}
	monthly, _ := ParseCron("0 7 21 * *")
	got = RunTimes(cfg, "vodafone-invoice", monthly, at("2026-11-18 00:00"), 1)
	if len(got) != 1 || !got[0].Equal(at("2026-12-21 07:00")) {
		t.Errorf("monthly: got %v", got)
	}
	if got := RunTimes(cfg, "apple-invoice", spec, at("2026-11-18 00:00"), 1); !got[0].Equal(at("2026-11-18 07:00")) {
		t.Errorf("an ungated job skipped: %v", got)
	}
}

func TestManualGateLeavesTheScheduleItsRun(t *testing.T) {
	at := func(s string) time.Time {
		v, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		return v
	}
	cfg := &config.Config{Dir: t.TempDir(), Schedule: []config.ScheduleEntry{{Job: "vodafone-invoice", Cron: "0 7 21 * *", Enabled: true}}}
	logins.RecordLogin(cfg, "vodafone", at("2026-10-21 07:00"))
	// The 19th: 28 days after the last, but two before the schedule's run.
	if err := ManualGate(cfg, "vodafone", at("2026-11-19 10:00")); !errors.Is(err, logins.ErrGated) {
		t.Errorf("by hand before the schedule's run: not held back")
	}
	if got := ScheduledLoginRun(cfg, "vodafone", at("2026-11-19 10:00")); !got.Equal(at("2026-11-21 07:00")) {
		t.Errorf("schedule's run %v, want 21.11.", got)
	}
	cfg.Schedule[0].Enabled = false
	if err := ManualGate(cfg, "vodafone", at("2026-11-19 10:00")); err != nil {
		t.Errorf("schedule off, held back: %v", err)
	}
}

func TestManualGateWithoutSchedule(t *testing.T) {
	at := func(s string) time.Time {
		v, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		return v
	}
	cfg := &config.Config{Dir: t.TempDir(), Schedule: []config.ScheduleEntry{{Job: "vodafone-invoice", Cron: "0 7 21 * *", Enabled: false}}}
	logins.RecordLogin(cfg, "vodafone", at("2026-11-17 08:30"))
	if err := ManualGate(cfg, "vodafone", at("2026-11-20 10:00")); !errors.Is(err, logins.ErrGated) {
		t.Errorf("3 days after the last login, no schedule: not held back")
	}
	if got := ScheduledLoginRun(cfg, "vodafone", at("2026-11-20 10:00")); !got.IsZero() {
		t.Errorf("schedule off, a scheduled run %v", got)
	}
	if next := logins.NextLogin(cfg, "vodafone", at("2026-11-20 10:00")); !next.Equal(at("2026-12-15 00:00")) {
		t.Errorf("next login %v, want 15.12. 00:00", next)
	}
	if err := ManualGate(cfg, "vodafone", at("2026-12-15 00:00")); err != nil {
		t.Errorf("28 days on, no schedule: held back: %v", err)
	}
}

// The login test lifts the gate for logins by hand and notes none: the schedule's runs stay as
// planned.
func TestLoginTestLiftsTheGateAndNotesNothing(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir(), LoginTest: true}
	now := time.Now()
	logins.RecordLogin(cfg, "vodafone", now.Add(-time.Hour))
	if err := ManualGate(cfg, "vodafone", now); err != nil {
		t.Fatalf("gate closed in the login test: %v", err)
	}
	if err := logins.WithLogin(cfg, "vodafone", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := len(logins.ReadLogins(cfg)["vodafone"]); got != 1 {
		t.Errorf("%d logins noted, want the one of before", got)
	}
	cfg.LoginTest = false
	if ManualGate(cfg, "vodafone", now) == nil {
		t.Error("the gate open with the test off")
	}
}
