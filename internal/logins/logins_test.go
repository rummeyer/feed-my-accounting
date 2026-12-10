package logins

import (
	"testing"
	"time"

	"feed-my-accounting/internal/config"
)

// Each login is noted, the last twelve kept; none in the login test.
func TestLoginsNoted(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	start := time.Date(2026, 11, 17, 8, 30, 0, 0, time.Local)
	for i := 0; i < 20; i++ {
		RecordLogin(cfg, "vodafone", start.AddDate(0, 0, i))
	}
	if n := len(ReadLogins(cfg)["vodafone"]); n != 12 {
		t.Errorf("%d logins kept, want 12", n)
	}
	if last, ok := LastLogin(cfg, "vodafone"); !ok || !last.Equal(start.AddDate(0, 0, 19)) {
		t.Errorf("last login %v, want the 20th", last)
	}
	if err := WithLogin(cfg, "amazon", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if n := len(ReadLogins(cfg)["amazon"]); n != 1 {
		t.Errorf("%d Amazon logins noted, want 1", n)
	}
	cfg.LoginTest = true
	if err := WithLogin(cfg, "amazon", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if n := len(ReadLogins(cfg)["amazon"]); n != 1 {
		t.Errorf("%d Amazon logins noted in the login test, want 1", n)
	}
}
