package billing

import (
	"testing"
	"time"

	"feed-my-accounting/internal/config"
)

// A month invoiced is told: the schedule's draft leaves it alone.
func TestIssuedFor(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	nov := time.Date(2026, 11, 30, 14, 0, 0, 0, time.Local)
	if _, ok := IssuedFor(cfg, nov); ok {
		t.Fatal("nothing issued yet")
	}
	if err := save(cfg, State{Issued: []Issued{{Number: "0204", Month: "2026-11"}}}); err != nil {
		t.Fatal(err)
	}
	if is, ok := IssuedFor(cfg, nov); !ok || is.Number != "0204" {
		t.Errorf("november: %+v %v", is, ok)
	}
	if _, ok := IssuedFor(cfg, nov.AddDate(0, 1, 0)); ok {
		t.Error("december issued")
	}
}
