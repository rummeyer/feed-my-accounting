package logins

import (
	"errors"
	"fmt"
	"testing"

	"feed-my-accounting/internal/browser"
	"feed-my-accounting/internal/config"
)

func TestWithLoginUnanswered(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	err := WithLogin(cfg, "amazon", func() error {
		return fmt.Errorf("login failed: %w", fmt.Errorf("%w after 10 min", browser.ErrNoAnswer))
	})
	if !browser.Unanswered(err) {
		t.Fatalf("not unanswered: %v", err)
	}
	if _, ok := LastLogin(cfg, "amazon"); ok {
		t.Error("a run nobody answered counted as a login")
	}
	WithLogin(cfg, "amazon", func() error { return errors.New("no order list found") })
	if _, ok := LastLogin(cfg, "amazon"); !ok {
		t.Error("a run that failed otherwise not counted")
	}
}

func TestWithLoginNoLiveView(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	WithLogin(cfg, "amazon", func() error {
		return fmt.Errorf("login failed: %w", fmt.Errorf("one-time code asked, log in via web interface (%w)", browser.ErrNoLiveView))
	})
	if _, ok := LastLogin(cfg, "amazon"); ok {
		t.Error("a run on the command line with no one to ask counted as a login")
	}
}
