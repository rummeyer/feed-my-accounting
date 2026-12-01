package logins

import (
	"errors"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
)

func TestLoginGate(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if err := LoginGate(cfg, "vodafone", at("2026-11-17 08:30")); err != nil {
		t.Fatalf("no login yet, held back: %v", err)
	}
	RecordLogin(cfg, "vodafone", at("2026-11-17 08:30"))
	for _, c := range []struct {
		now  string
		held bool
	}{
		{"2026-11-17 09:00", true},  // the same day
		{"2026-12-14 07:00", true},  // 27 days on
		{"2026-12-15 08:30", false}, // 28 days on
		{"2026-12-15 06:00", false}, // 28 days on, earlier in the day
		{"2026-12-21 07:00", false}, // the next month's run
	} {
		err := LoginGate(cfg, "vodafone", at(c.now))
		if held := errors.Is(err, ErrGated); held != c.held {
			t.Errorf("%s: held back %v, want %v (%v)", c.now, held, c.held, err)
		}
	}
	// February's run: 28 days after January's.
	feb := &config.Config{Dir: t.TempDir()}
	RecordLogin(feb, "vodafone", at("2027-02-21 07:00"))
	if err := LoginGate(feb, "vodafone", at("2027-03-21 07:00")); err != nil {
		t.Errorf("28 days on, held back: %v", err)
	}
	if next := NextLogin(cfg, "vodafone", at("2026-11-20 10:00")); !next.Equal(at("2026-12-15 00:00")) {
		t.Errorf("next login %v, want 15.12. 00:00", next)
	}
	if err := LoginGate(cfg, "amazon", at("2026-11-17 09:00")); err != nil {
		t.Errorf("another site held back: %v", err)
	}
	for i := 0; i < 20; i++ {
		RecordLogin(cfg, "vodafone", at("2026-11-17 08:30").AddDate(0, i+1, 0))
	}
	if n := len(ReadLogins(cfg)["vodafone"]); n != 12 {
		t.Errorf("%d logins kept, want 12", n)
	}
}

func TestGateInDays(t *testing.T) {
	at := func(s string) time.Time {
		v, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		return v
	}
	cfg := &config.Config{Dir: t.TempDir()}
	RecordLogin(cfg, "vodafone", at("2027-01-31 18:00"))
	if err := LoginGate(cfg, "vodafone", at("2027-02-28 09:00")); err != nil {
		t.Errorf("February's last day, in the morning: held back: %v", err)
	}
	if err := LoginGate(cfg, "vodafone", at("2027-02-27 23:59")); !errors.Is(err, ErrGated) {
		t.Errorf("a day early: not held back")
	}
}
