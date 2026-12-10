package jobs

import (
	"testing"
	"time"

	"feed-my-accounting/internal/config"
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
