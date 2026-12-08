package ledger

import (
	"context"
	"errors"
	"feed-my-accounting/internal/naming"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
)

// monthReceipts are the receipts of a month in the storage: in the month's folder, or those
// whose name says the month — 11_2026_…, or as the templates have it — in a folder for all.
func MonthReceipts(ac config.ArchiveConfig, month time.Time) ([]email.Attachment, error) {
	if !ac.Enabled || ac.Remote == "" {
		return nil, errors.New("no storage set up to take the receipts from: Einstellungen › Ablage (rclone)")
	}
	prefix := month.Format("01_2006_")
	folder := ArchiveFolder(ac.Folder, prefix, month)
	// The month's by their names, as the templates make them and as before; in the month's
	// folder, all of it.
	var include []string
	for _, g := range naming.MonthGlobs(int(month.Month()), month.Year()) {
		include = append(include, "--include", g)
	}
	if strings.Contains(ac.Folder, "{MM}") {
		include = []string{"--include", "*.pdf"}
	}
	dir, err := os.MkdirTemp("", "feed-my-accounting-zip-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ArchiveLog.Printf("Fetching the receipts of %s from \"%s://%s\"...", month.Format("01/2006"), ac.Remote, folder)
	out, err := exec.CommandContext(ctx, "rclone", append(append([]string{"copy"}, include...), ac.Remote+":"+folder, dir)...).CombinedOutput()
	// The month's folder not made yet: nothing in it.
	if RcloneMissing(err) {
		ArchiveLog.Printf("No folder for %s in the storage yet", month.Format("01/2006"))
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("rclone copy from %s:%s: %v: %s (if it wants a new login: rclone config reconnect %s:)", ac.Remote, folder, err, LastLine(string(out)), ac.Remote)
	}
	names, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []email.Attachment
	for _, n := range names {
		if n.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, n.Name()))
		if err != nil {
			return nil, err
		}
		files = append(files, email.Attachment{Filename: n.Name(), Data: data})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Filename < files[j].Filename })
	ArchiveLog.Printf("%d receipt(s) of %s", len(files), month.Format("01/2006"))
	return files, nil
}

// The receipts mailed are copied to a storage of rclone's too, if switched on — iCloud Drive,
// Google Drive, OneDrive, Nextcloud, a NAS by SFTP: whatever remote is set up for it on the
// machine with `rclone config`. iCloud Drive's, iclouddrive, talks to icloud.com as its web page
// does, Apple having no API for the Drive; when Apple wants a new two-factor code, the copy
// fails saying so, the mail sent all the same.

// archiveLog is the copy's log, "[rclone] " first, as the modules' are.
var ArchiveLog = log.New(os.Stderr, "[rclone] ", log.LstdFlags)

// archiveFolder is where in the storage a receipt goes: folder with {YYYY} and {MM} its month's,
// by its name — or now's, if its name does not say.
func ArchiveFolder(folder, name string, now time.Time) string {
	year, month := fmt.Sprintf("%04d", now.Year()), fmt.Sprintf("%02d", int(now.Month()))
	if mm, yyyy, ok := naming.Month(filepath.Base(name)); ok {
		month, year = mm, yyyy
	}
	return strings.Trim(strings.NewReplacer("{YYYY}", year, "{MM}", month).Replace(folder), "/")
}

// lastLine is the last line rclone wrote that says something: its error, as a rule.
func LastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// RcloneMissing says rclone failed for a folder not found (its exit code 3): not there yet, which
// is no fault of the storage.
func RcloneMissing(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 3
}
