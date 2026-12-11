package invoices

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"feed-my-accounting/internal/naming"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	"feed-my-accounting/internal/archive"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
	mailreceipts "feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/paperless"
)

// The customers' invoices come back from the mailboxes: sevDesk sends a copy of each one sent,
// "Kopie von Rechnung Nr. 0203 …", with the invoice, 0203.pdf, and the work log attached to the
// draft — as of 0203 in the invoice's PDF itself, behind it: taken apart, as two files again. Found by rules as the further senders' receipts are, a rule each — its name the customer
// — the invoice is stored in the storage's folder for invoices beside its work log, named as it
// is, 11_2026_Rechnung_0203.pdf, and given to Paperless with the customer as correspondent. The
// work log too goes to the folder, should it not be there yet, and to Paperless. Nothing is mailed: the books have
// them from sevDesk. Into the folder with rclone used, to Paperless with Paperless used.

// invoiceLog is the invoices' log, "[rechnungen] " first, as the modules' are.
var InvoiceLog = log.New(os.Stderr, "[rechnungen] ", log.LstdFlags)

// workLogName is a work log named after its invoice as before the file names' templates, in any
// case: its month, and its number.
var workLogName = regexp.MustCompile(`(?i)^(\d{2}_\d{4})_Rechnung_([A-Za-z0-9-]+)_WorkLog\.pdf$`)

// workLogOf is a work log's month, "11_2026", and its invoice's number by its name: as the
// template in use names it, or as before; ok false for a name that is no work log's.
func workLogOf(name string) (month, number string, ok bool) {
	if nr, ok := naming.WorkLogNumber(name); ok {
		if mm, yyyy, ok := naming.Month(name); ok {
			return mm + "_" + yyyy, nr, true
		}
	}
	if m := workLogName.FindStringSubmatch(name); m != nil {
		return m[1], m[2], true
	}
	return "", "", false
}

// named is a customer invoice's name, or its work log's, by its month as "11_2026" and its number.
func named(month, number string, workLog bool) string {
	var mm, yyyy int
	fmt.Sscanf(month, "%d_%d", &mm, &yyyy)
	if workLog {
		return naming.WorkLog(mm, yyyy, number)
	}
	return naming.Invoice(mm, yyyy, number)
}

// subjectNumber is an invoice's number as the copy's subject says it: "Rechnung Nr. 0203".
var subjectNumber = regexp.MustCompile(`(?i)\bNr\.?\s*([A-Za-z0-9-]*\d[A-Za-z0-9-]*)`)

// lastNumber is the last run of digits in a name: 0203 of "RE-0203.pdf".
var lastNumber = regexp.MustCompile(`\d+`)

// customerInvoice is an invoice of a mail, or its work log, as it is stored.
type customerInvoice struct {
	Customer string
	Number   string
	Date     time.Time // the mail's: the day it was sent
	WorkLog  bool
	File     email.Attachment
	// Key is what Paperless knows it by: for one taken from a PDF with both, the PDF's SHA-256
	// and which part — its own bytes differ from run to run. Empty: its SHA-256.
	Key string
}

// invoicesIn are the invoices of the mails a rule found, with their work logs, named after
// their numbers. The number is the PDF's — 0203.pdf — or else the subject's; one with neither
// is left out, said so. The month is the work log's, as the run made it, or else the mail's.
func invoicesIn(rule mailreceipts.Rule, messages []email.Message) []customerInvoice {
	var out []customerInvoice
	seen := map[string]bool{}
	for _, msg := range messages {
		months := map[string]string{} // work logs' months by number
		for _, a := range msg.Attachments {
			if month, nr, ok := workLogOf(a.Filename); ok {
				months[nr] = month
			}
		}
		// A work log as a file of its own, whatever its name — attached by hand on sending, say —
		// known by its first page; its number the one invoice's of the mail.
		byContent := contentWorkLogs(rule, msg)
		for _, wl := range byContent {
			if wl.number != "" {
				months[wl.number] = wl.month
			}
		}
		found := false
		for i, a := range msg.Attachments {
			if !strings.HasSuffix(strings.ToLower(a.Filename), ".pdf") {
				continue
			}
			inv := customerInvoice{Customer: rule.Name, Date: msg.Date}
			if wl, ok := byContent[i]; ok {
				if wl.number == "" {
					InvoiceLog.Printf("%s: %q, %s: a work log, but not one invoice in the mail to go with: left out", rule.Name, msg.Subject, a.Filename)
					continue
				}
				inv.Number, inv.WorkLog = wl.number, true
				inv.File = email.Attachment{Filename: named(wl.month, wl.number, true), Data: a.Data}
			} else if month, nr, ok := workLogOf(a.Filename); ok {
				inv.Number, inv.WorkLog = nr, true
				inv.File = email.Attachment{Filename: named(month, nr, true), Data: a.Data}
			} else {
				// A work log not named after its invoice is none.
				if lower := strings.ToLower(a.Filename); strings.Contains(lower, "worklog") || strings.Contains(lower, "zeitnachweis") || !rule.Takes(a.Filename) {
					continue
				}
				inv.Number = invoiceNumber(a.Filename, msg.Subject)
				if inv.Number == "" {
					InvoiceLog.Printf("%s: no invoice number in %s or %q: left out", rule.Name, a.Filename, msg.Subject)
					continue
				}
				month := months[inv.Number]
				data := a.Data
				// The work log behind the invoice, in the same PDF: the invoice alone, and the
				// work log on its own, as when it came as an attachment of its own.
				key := ""
				if invoice, workLog, logMonth, ok := splitWorkLog(a.Data); ok {
					data = invoice
					sum := sha256.Sum256(a.Data)
					key = hex.EncodeToString(sum[:])
					if month == "" {
						month = logMonth
					}
					wl := customerInvoice{Customer: rule.Name, Date: msg.Date, Number: inv.Number, WorkLog: true,
						File: email.Attachment{Filename: named(month, inv.Number, true), Data: workLog},
						Key:  key + "-worklog"}
					if months[inv.Number] == "" && !seen[wl.File.Filename] {
						seen[wl.File.Filename] = true
						InvoiceLog.Printf("%s: %q, %s: the work log behind the invoice → %s", rule.Name, msg.Subject, a.Filename, wl.File.Filename)
						out = append(out, wl)
					}
				}
				if month == "" {
					month = msg.Date.Local().Format("01_2006")
				}
				inv.File = email.Attachment{Filename: named(month, inv.Number, false), Data: data}
				if key != "" {
					inv.Key = key + "-invoice"
				}
			}
			found = true
			// The same mail in two folders, or two mailboxes: once.
			if seen[inv.File.Filename] {
				continue
			}
			seen[inv.File.Filename] = true
			InvoiceLog.Printf("%s: %q, %s → %s", rule.Name, msg.Subject, a.Filename, inv.File.Filename)
			out = append(out, inv)
		}
		if !found {
			InvoiceLog.Printf("%s: no invoice PDF in %q", rule.Name, msg.Subject)
		}
	}
	return out
}

// invoiceNumber is an invoice's number: its PDF's name's — 0203.pdf, RE-0203.pdf — if that
// has one, else the subject's, "Rechnung Nr. 0203".
func invoiceNumber(file, subject string) string {
	if all := lastNumber.FindAllString(strings.TrimSuffix(file, ".pdf"), -1); len(all) > 0 {
		return all[len(all)-1]
	}
	if m := subjectNumber.FindStringSubmatch(subject); m != nil {
		return m[1]
	}
	return ""
}

// invoiceMails collects the month's invoices by the rules, and stores them if asked: in the
// storage's folder for invoices, and to Paperless. found, if given, gets them all.
func InvoiceMails(cfg *config.Config, month time.Time, store bool, found *[]email.Attachment) error {
	im := cfg.InvoiceMails
	mail := ledger.LedgerMail(cfg)
	var errs []error
	for _, rule := range im.Rules {
		if !rule.On() {
			continue
		}
		messages, err := mailreceipts.Mails(mail, rule, im.Count, im.Folders, month)
		if err != nil {
			return fmt.Errorf("%s: fetching mails: %w", rule.Name, err)
		}
		invs := invoicesIn(rule, messages)
		InvoiceLog.Printf("%s: %d PDF(s) in %d mail(s) of %s", rule.Name, len(invs), len(messages), month.Format("01/2006"))
		for _, inv := range invs {
			if found != nil {
				*found = append(*found, inv.File)
			}
			if store {
				if err := storeInvoice(cfg, inv); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", inv.File.Filename, err))
				}
			}
		}
	}
	if store && cfg.Paperless.Enabled {
		paperless.FlushPaperless(cfg)
	}
	return errors.Join(errs...)
}

// storeInvoice puts an invoice, or its work log, in the storage's folder for invoices, and in
// Paperless's queue, as far as they are used. The invoice itself is noted in the ledger as the
// month's Kundenrechnung: the closing shows it beside the draft's work log.
func storeInvoice(cfg *config.Config, inv customerInvoice) error {
	if cfg.Paperless.Enabled && cfg.Dir != "" {
		title := "Rechnung " + inv.Number + " " + inv.Customer
		if inv.WorkLog {
			title = "Zeitnachweis zu Rechnung " + inv.Number + " " + inv.Customer
		}
		w := paperless.PaperlessWaiting{
			Name:    inv.File.Filename,
			Source:  inv.Customer,
			Title:   title,
			Created: inv.Date.Local().Format("2006-01-02"),
			Invoice: true,
		}
		key := inv.Key
		if key == "" {
			sum := sha256.Sum256(inv.File.Data)
			key = hex.EncodeToString(sum[:])
		}
		if err := paperless.QueueKeyedForPaperless(cfg.Dir, w, inv.File.Data, key); err != nil {
			paperless.PaperlessLog.Printf("WARNING: not queued for Paperless: %v", err)
		}
	}
	if err := archive.ArchiveInvoice(cfg.Archive, inv.File.Filename, inv.File.Data); err != nil {
		return err
	}
	if !inv.WorkLog && cfg.Dir != "" {
		if err := ledger.LedgerOf(cfg).Record(ledger.JobSources["harvest-invoice"], []email.Attachment{inv.File}); err != nil {
			InvoiceLog.Printf("WARNING: ledger: %v", err)
		}
	}
	return nil
}

// runInvoiceMails stores the current month's invoices, and the month before's: one sent on the
// first is seen still.
func RunInvoiceMails(cfg *config.Config) error {
	now := time.Now()
	this := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	return errors.Join(InvoiceMails(cfg, this.AddDate(0, -1, 0), true, nil), InvoiceMails(cfg, this, true, nil))
}

// contentWork is a work log known by its content: its month and its invoice's number.
type contentWork struct{ month, number string }

// contentWorkLogs are the mail's PDFs that are work logs by their first page and not by their
// name, by their place among the attachments: each with the number of the mail's one invoice —
// none if it has none, or several.
func contentWorkLogs(rule mailreceipts.Rule, msg email.Message) map[int]contentWork {
	logs := map[int]contentWork{}
	numbers := map[string]bool{}
	for i, a := range msg.Attachments {
		if !strings.HasSuffix(strings.ToLower(a.Filename), ".pdf") {
			continue
		}
		if _, _, ok := workLogOf(a.Filename); ok {
			continue
		}
		if month, ok := workLogMonth(a.Data); ok {
			logs[i] = contentWork{month: month}
			continue
		}
		lower := strings.ToLower(a.Filename)
		if strings.Contains(lower, "worklog") || strings.Contains(lower, "zeitnachweis") || !rule.Takes(a.Filename) {
			continue
		}
		if nr := invoiceNumber(a.Filename, msg.Subject); nr != "" {
			numbers[nr] = true
		}
	}
	if len(numbers) == 1 {
		for nr := range numbers {
			for i, wl := range logs {
				wl.number = nr
				logs[i] = wl
			}
		}
	}
	return logs
}
