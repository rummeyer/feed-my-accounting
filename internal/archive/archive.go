package archive

import (
	"context"
	"errors"
	"feed-my-accounting/internal/naming"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/paperless"
)

// belegeMail is the mail configuration the receipts go out with: none mailed twice, none filed by
// hand in the storage, and with the copy switched on, what is mailed is copied there too — and
// with Paperless switched on, uploaded there, or waiting to be.
func BelegeMail(cfg *config.Config) email.MailConfig {
	mail := ledger.LedgerMail(cfg)
	// Filed by hand in the storage: booked, not sent.
	if l, ok := mail.Ledger.(*ledger.Ledger); ok && cfg.Archive.Enabled && cfg.Archive.Remote != "" {
		mail.Ledger = &ledger.FiledLedger{Ledger: l, Archive: cfg.Archive}
	}
	paperlessOn := cfg.Paperless.Enabled && cfg.Dir != ""
	if cfg.Archive.Enabled || paperlessOn {
		ac := cfg.Archive
		mail.Archive = func(vendor string, files []email.Attachment) error {
			if paperlessOn {
				// Never failing the run: what Paperless does not take now waits for it.
				if err := paperless.QueueForPaperless(cfg.Dir, vendor, files); err != nil {
					paperless.PaperlessLog.Printf("WARNING: not queued for Paperless: %v", err)
				}
				paperless.FlushPaperless(cfg)
			}
			if !ac.Enabled {
				return nil
			}
			// Into the queue, and the queue to the storage: what waited from before goes along.
			// The storage not to be reached — a login it wants anew, as a rule — the copies wait
			// for the next run; the receipts went all the same.
			if cfg.Dir != "" {
				if err := queueForArchive(cfg.Dir, files); err == nil {
					if err := FlushArchive(cfg); err != nil {
						ledger.ArchiveLog.Printf("If it wants a new login, run on the Pi: rclone config reconnect %s:", ac.Remote)
					}
					return nil
				}
			}
			if err := copyToArchive(ac, files); err != nil {
				ledger.ArchiveLog.Printf("Copy failed: %v", err)
				ledger.ArchiveLog.Printf("If it wants a new login, run on the Pi: rclone config reconnect %s:", ac.Remote)
				return fmt.Errorf("%w (if it wants a new login: rclone config reconnect %s:)", err, ac.Remote)
			}
			return nil
		}
	}
	return mail
}

// numberedInvoice is an invoice or its work log named after a number with letters too, as
// before: 11_2026_Rechnung_RE-0203.pdf. The templates' own names: naming.IsNumbered.
var numberedInvoice = regexp.MustCompile(`^\d{2}_\d{4}_Rechnung_[A-Za-z-]*\d[A-Za-z0-9-]*(_WorkLog)?\.pdf$`)

// archiveInvoice copies an invoice, or its work log, named after its number to the storage's
// folder for the invoices, once: one of its name there already — the one put there by hand, or
// of a run before — is left as it is, as the one attached to the draft in sevDesk is. Without a
// number, or without that folder set, nothing.
func ArchiveInvoice(ac config.ArchiveConfig, name string, data []byte) error {
	if !ac.Enabled || strings.TrimSpace(ac.InvoiceFolder) == "" || !(numberedInvoice.MatchString(name) || naming.IsNumbered(name)) {
		return nil
	}
	if ac.Remote == "" {
		return errors.New("no rclone remote set")
	}
	folder := ledger.ArchiveFolder(ac.InvoiceFolder, name, time.Now())
	taken, err := remoteNames(ac.Remote + ":" + folder)
	if err != nil {
		return err
	}
	if taken[name] {
		ledger.ArchiveLog.Printf("%s is in \"%s\" already: left as it is", name, folder)
		return nil
	}
	// The same invoice, or its work log, there under another name — the former one, before the
	// file names' templates changed: left as it is too.
	if other := sameNumber(name, taken); other != "" {
		ledger.ArchiveLog.Printf("%s is in \"%s\" already as %s: left as it is", name, folder, other)
		return nil
	}
	if err := rcloneCopy(ac, folder, []email.Attachment{{Filename: name, Data: data}}); err != nil {
		return fmt.Errorf("%w (if it wants a new login: rclone config reconnect %s:)", err, ac.Remote)
	}
	ledger.ArchiveLog.Printf("%s copied to \"%s://%s\"", name, remoteType(ac.Remote), folder)
	return nil
}

// sameNumber is the name in taken of the same invoice as name — or of its work log, name being
// one — under another name; empty if there is none.
func sameNumber(name string, taken map[string]bool) string {
	byNumber := func(n string) (string, bool, bool) {
		if nr, ok := naming.WorkLogNumber(n); ok {
			return nr, true, true
		}
		nr, ok := naming.InvoiceNumber(n)
		return nr, false, ok
	}
	nr, log, ok := byNumber(name)
	if !ok {
		return ""
	}
	mm, yyyy, _ := naming.Month(name)
	for other := range taken {
		onr, olog, ok := byNumber(other)
		if !ok || onr != nr || olog != log {
			continue
		}
		if omm, oyyyy, _ := naming.Month(other); omm == mm && oyyyy == yyyy {
			return other
		}
	}
	return ""
}

// copyToArchive copies files to the storage, each into its month's folder, never over one there:
// a name taken gets " (1)", " (2)" before its extension, as the Finder does. One rclone copy per
// folder.
func copyToArchive(ac config.ArchiveConfig, files []email.Attachment) error {
	return copyFiles(ac, files, false)
}

// copyFiles is copyToArchive; with skipTaken, a file whose name the folder has already is left
// out instead — a copy that waited, filed by hand meanwhile or copied before.
func copyFiles(ac config.ArchiveConfig, files []email.Attachment, skipTaken bool) error {
	if ac.Remote == "" {
		return errors.New("no rclone remote set")
	}
	kind := remoteType(ac.Remote)
	byFolder := map[string][]email.Attachment{}
	for _, f := range files {
		folder := ledger.ArchiveFolder(ac.Folder, f.Filename, time.Now())
		byFolder[folder] = append(byFolder[folder], f)
	}
	folders := make([]string, 0, len(byFolder))
	for folder := range byFolder {
		folders = append(folders, folder)
	}
	sort.Strings(folders)
	for _, folder := range folders {
		taken, err := remoteNames(ac.Remote + ":" + folder)
		if err != nil {
			return err
		}
		// Under the names they get there: none over one there, nor over each other.
		var named []email.Attachment
		for _, f := range byFolder[folder] {
			if skipTaken && taken[filepath.Base(f.Filename)] {
				ledger.ArchiveLog.Printf("%s is in \"%s\" already: left as it is", filepath.Base(f.Filename), folder)
				continue
			}
			name := freeName(filepath.Base(f.Filename), taken)
			taken[name] = true
			named = append(named, email.Attachment{Filename: name, Data: f.Data})
		}
		if len(named) == 0 {
			continue
		}
		if err := rcloneCopy(ac, folder, named); err != nil {
			return err
		}
		ledger.ArchiveLog.Printf("%d file(s) copied to \"%s://%s\"", len(named), kind, folder)
	}
	return nil
}

// rcloneCopy copies files into a folder of the storage under their names: written to a folder of
// their own first, then one rclone copy of it — which makes the folder there if need be.
func rcloneCopy(ac config.ArchiveConfig, folder string, files []email.Attachment) error {
	dir, err := os.MkdirTemp("", "feed-my-accounting-archive-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.Filename), f.Data, 0o600); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "rclone", "copy", dir, ac.Remote+":"+folder).CombinedOutput(); err != nil {
		return fmt.Errorf("rclone copy to %s:%s: %v: %s", ac.Remote, folder, err, ledger.LastLine(string(out)))
	}
	return nil
}

// remoteNames are the names of the files in a folder of the storage; none if it is not there yet.
func remoteNames(remote string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rclone", "lsf", "--files-only", remote).Output()
	if err != nil {
		var exit *exec.ExitError
		// rclone's code for a folder not found: copy makes it.
		if errors.As(err, &exit) && exit.ExitCode() == 3 {
			return map[string]bool{}, nil
		}
		return nil, fmt.Errorf("rclone lsf %s: %v", remote, err)
	}
	names := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names[line] = true
		}
	}
	return names, nil
}

// freeName is name, or with " (1)", " (2)", … before its extension, the first not taken.
func freeName(name string, taken map[string]bool) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for n := 1; taken[name]; n++ {
		name = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	return name
}

// remoteType is the kind of storage a remote is — iclouddrive, drive, onedrive, webdav — as
// rclone has it set up, for the log to say where; the remote's name if rclone does not say.
func remoteType(remote string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rclone", "listremotes", "--long").Output()
	if err != nil {
		return remote
	}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimSuffix(f[0], ":") == remote {
			return f[1]
		}
	}
	return remote
}
