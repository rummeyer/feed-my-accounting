package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"feed-my-accounting/internal/config"
)

// Whether the storage answers — iCloud wants a new login every month or two, and says so only
// to the next run that tries it. What the last try found is kept beside the configuration, and
// the page shows a warning while it failed: the daily check's, a run's, the queue's.

const storageFile = "feed-my-accounting-storage.json"

// StorageState is what the last try of the storage found.
type StorageState struct {
	Checked time.Time `json:"checked"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
}

var storageMu sync.Mutex

// NoteStorage keeps what a try of the storage found: err nil, it answered.
func NoteStorage(dir string, err error) {
	if dir == "" {
		return
	}
	st := StorageState{Checked: time.Now(), OK: err == nil}
	if err != nil {
		st.Error = err.Error()
	}
	data, _ := json.Marshal(st)
	storageMu.Lock()
	defer storageMu.Unlock()
	tmp := filepath.Join(dir, storageFile+".tmp")
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, filepath.Join(dir, storageFile))
	}
}

// Storage is what the last try of the storage found; the zero state if none was made yet.
func Storage(dir string) StorageState {
	var st StorageState
	storageMu.Lock()
	defer storageMu.Unlock()
	if data, err := os.ReadFile(filepath.Join(dir, storageFile)); err == nil {
		json.Unmarshal(data, &st)
	}
	return st
}

// CheckStorage tries the storage once — its top folder listed, nothing more — and keeps what it
// found. Nothing without a storage set up.
func CheckStorage(cfg *config.Config) error {
	ac := cfg.Archive
	if !ac.Enabled || ac.Remote == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rclone", "lsf", "--dirs-only", "--max-depth", "1", ac.Remote+":").CombinedOutput()
	if err != nil {
		err = storageError(ac.Remote, err, string(out))
		ArchiveLog.Printf("WARNING: storage check: %v", err)
	}
	NoteStorage(cfg.Dir, err)
	return err
}

func storageError(remote string, err error, out string) error {
	msg := err.Error()
	if last := LastLine(out); last != "" {
		msg += ": " + last
	}
	return errors.New(msg + " (rclone config reconnect " + remote + ":)")
}
