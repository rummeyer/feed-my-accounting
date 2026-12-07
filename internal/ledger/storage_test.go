package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"feed-my-accounting/internal/config"
)

// The storage tried: what it found kept, for the page's warning — and cleared once it answers.
func TestCheckStorage(t *testing.T) {
	bin := t.TempDir()
	rclone := filepath.Join(bin, "rclone")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg := &config.Config{Dir: t.TempDir(), Archive: config.ArchiveConfig{Enabled: true, Remote: "icloud"}}
	if st := Storage(cfg.Dir); !st.Checked.IsZero() {
		t.Fatalf("not tried yet: %+v", st)
	}

	os.WriteFile(rclone, []byte("#!/bin/sh\necho 'HTTP error 421: Invalid global session' >&2\nexit 1\n"), 0o700)
	if err := CheckStorage(cfg); err == nil {
		t.Fatal("down: said")
	}
	st := Storage(cfg.Dir)
	if st.OK || st.Checked.IsZero() || !strings.Contains(st.Error, "Invalid global session") || !strings.Contains(st.Error, "rclone config reconnect icloud:") {
		t.Errorf("down: %+v", st)
	}

	os.WriteFile(rclone, []byte("#!/bin/sh\necho Belege/\n"), 0o700)
	if err := CheckStorage(cfg); err != nil {
		t.Fatal(err)
	}
	if st := Storage(cfg.Dir); !st.OK || st.Error != "" {
		t.Errorf("back: %+v", st)
	}
}
