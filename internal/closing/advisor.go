package closing

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/jobs"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/notify"
)

// Once a month is booked, the tax adviser is told by mail — the receipts of the month zipped
// beside it, if asked, from the storage they were copied to.

const defaultAdvisorSubject = "Belege {MM}/{YYYY}"

// DefaultAdvisorText is the tax adviser's mail when none is set: where the month's receipts are,
// by the provider — sevDesk's books, or DATEV's.
func DefaultAdvisorText(cfg *config.Config) string {
	where := "in sevDesk gebucht"
	if cfg.UsesDatev() {
		where = "an DATEV übermittelt"
	}
	return "Hallo,\n\nalle Rechnungen & Belege sind für {MM}/{YYYY} " + where + ".\n\nViele Grüße"
}

// AdvisorMail is the mail to the tax adviser for a month, as set, its placeholders filled in —
// {Signatur} the one of Settings › Company.
func AdvisorMail(cfg *config.Config, month time.Time) email.Mail {
	a := cfg.Advisor
	fill := strings.NewReplacer("{MM}", month.Format("01"), "{YYYY}", month.Format("2006"), "{MONAT}", notify.MonthNames[month.Month()-1], "{Signatur}", cfg.Company.Signature()).Replace
	subject, text := a.Subject, a.Text
	if strings.TrimSpace(subject) == "" {
		subject = defaultAdvisorSubject
	}
	if strings.TrimSpace(text) == "" {
		text = DefaultAdvisorText(cfg)
	}
	return email.Mail{To: strings.TrimSpace(a.To), Cc: strings.TrimSpace(a.Cc), ReplyTo: strings.TrimSpace(a.ReplyTo), Bcc: strings.TrimSpace(a.Bcc), Subject: fill(subject), Text: fill(text)}
}

// leaveOutPrivate is the receipts without those marked private on the closing page, by their
// file or their name: paid privately, they are not the books'.
func leaveOutPrivate(cfg *config.Config, files []email.Attachment) []email.Attachment {
	d, err := ledger.LedgerOf(cfg).Data()
	if err != nil {
		ledger.ArchiveLog.Printf("ledger: %v — the zip may hold receipts marked private", err)
		return files
	}
	hashes, names := ledger.PrivateDocs(d)
	kept := files[:0:0]
	for _, f := range files {
		if hashes[ledger.HashOf(f.Data)] || names[filepath.Base(f.Filename)] {
			ledger.ArchiveLog.Printf("%s: marked private, not in the zip", f.Filename)
			continue
		}
		kept = append(kept, f)
	}
	return kept
}

// zipped is the files in one zip: Belege_11_2026.zip.
func zipped(files []email.Attachment, month time.Time) (email.Attachment, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := z.CreateHeader(&zip.FileHeader{Name: f.Filename, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return email.Attachment{}, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return email.Attachment{}, err
		}
	}
	if err := z.Close(); err != nil {
		return email.Attachment{}, err
	}
	return email.Attachment{Filename: "Belege_" + month.Format("01_2006") + ".zip", Data: buf.Bytes()}, nil
}

// InformAdvisor tells the tax adviser the month is booked, the receipts zipped beside it if
// asked; the zip offered for download too.
func InformAdvisor(cfg *config.Config, month time.Time, withZip bool) ([]jobs.File, error) {
	m := AdvisorMail(cfg, month)
	if m.To == "" {
		return nil, errors.New("no address for the tax adviser: Einstellungen › Steuerberater")
	}
	var files []jobs.File
	if withZip {
		receipts, err := ledger.MonthReceipts(cfg.Archive, month)
		if err != nil {
			return nil, err
		}
		receipts = leaveOutPrivate(cfg, receipts)
		if len(receipts) == 0 {
			return nil, fmt.Errorf("no receipts of %s in the storage: nothing to zip", month.Format("01/2006"))
		}
		z, err := zipped(receipts, month)
		if err != nil {
			return nil, err
		}
		ledger.ArchiveLog.Printf("%s: %d receipt(s), %d KB", z.Filename, len(receipts), (len(z.Data)+1023)/1024)
		m.Attachments = []email.Attachment{z}
		files = append(files, jobs.FileOf(z.Filename, z.Data))
	}
	mc := cfg.Mail
	if from := strings.TrimSpace(cfg.Advisor.From); from != "" {
		mc.From = from
	}
	if err := email.SendMail(mc, m); err != nil {
		return files, err
	}
	if cfg.Dir != "" {
		if err := ledger.LedgerOf(cfg).Inform(month); err != nil {
			ledger.ArchiveLog.Printf("WARNING: sent, but not noted: %v", err)
		}
	}
	return files, nil
}
