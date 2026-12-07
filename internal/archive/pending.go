package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
)

// The copy for the storage, when the storage cannot be reached — a login run out, as a rule —
// waits beside the configuration, and goes with the next run or the schedule's hourly try. The
// receipt itself went to the books all the same: the storage is the copy, not the way.

// ArchiveQueue is the folder the copies wait in, beside the configuration: each in a folder of
// its SHA-256, under its name.
const ArchiveQueue = "feed-my-accounting-archive-pending"

// archiveMu keeps one copy of the waiting files at a time: a run's and the schedule's.
var archiveMu sync.Mutex

// queueForArchive puts files in the queue: the same file twice is one.
func queueForArchive(dir string, files []email.Attachment) error {
	for _, f := range files {
		if len(f.Data) == 0 {
			continue
		}
		sum := sha256.Sum256(f.Data)
		folder := filepath.Join(dir, ArchiveQueue, hex.EncodeToString(sum[:]))
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(folder, filepath.Base(f.Filename)), f.Data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// queued are the files in the queue, oldest first, with where each lies.
func queued(dir string) (files []email.Attachment, paths []string) {
	found, _ := filepath.Glob(filepath.Join(dir, ArchiveQueue, "*", "*"))
	sort.Slice(found, func(i, j int) bool { return modTime(found[i]).Before(modTime(found[j])) })
	for _, p := range found {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		files = append(files, email.Attachment{Filename: filepath.Base(p), Data: data})
		paths = append(paths, p)
	}
	return files, paths
}

func modTime(p string) time.Time {
	if st, err := os.Stat(p); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}

// Waiting is how many copies wait for the storage.
func Waiting(dir string) int {
	if dir == "" {
		return 0
	}
	found, _ := filepath.Glob(filepath.Join(dir, ArchiveQueue, "*", "*"))
	return len(found)
}

// FlushArchive copies the waiting files to the storage, each out of the queue once there — or
// once the storage has one of its name, filed by hand meanwhile. The storage still not to be
// reached: they wait, and the error says so.
func FlushArchive(cfg *config.Config) error {
	ac := cfg.Archive
	if !ac.Enabled || ac.Remote == "" || cfg.Dir == "" {
		return nil
	}
	archiveMu.Lock()
	defer archiveMu.Unlock()
	files, paths := queued(cfg.Dir)
	if len(files) == 0 {
		return nil
	}
	err := copyFiles(ac, files, true)
	ledger.NoteStorage(cfg.Dir, err)
	if err != nil {
		ledger.ArchiveLog.Printf("WARNING: %d file(s) wait to be copied to the storage: %v", len(files), err)
		return fmt.Errorf("%w (if it wants a new login: rclone config reconnect %s:)", err, ac.Remote)
	}
	for _, p := range paths {
		os.Remove(p)
		os.Remove(filepath.Dir(p))
	}
	return nil
}
