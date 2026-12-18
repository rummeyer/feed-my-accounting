package ledger

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/datev"
	"feed-my-accounting/internal/einvoice"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/jsonfile"
	"feed-my-accounting/internal/naming"
	"feed-my-accounting/internal/sevdesk"
)

// The ledger keeps what went to the books: every receipt mailed, and for each source and month
// when it was last looked at — found nothing is something too. It keeps a receipt from going to
// sevDesk's Autobox twice, which would book it twice, and it is what the month's closing shows.
// One file beside the configuration, read and written on each use: the command line and the
// web interface share it.

// ledgerFile is the ledger's name beside the configuration.
const ledgerFile = "feed-my-accounting-sent.json"

// SentDoc is one receipt mailed, or one invoice drafted in sevDesk.
type SentDoc struct {
	Source string `json:"source"` // Amazon, Apple, Reisekosten, Kundenrechnung, a mail rule's name…
	Name   string `json:"name"`
	Key    string `json:"key,omitempty"`
	Hash   string `json:"hash,omitempty"` // SHA-256 of the file
	// Invoice is the e-invoice's seller and number, from the XML inside the PDF: the same invoice
	// from another source — mailed, and downloaded — is not sent twice.
	Invoice string `json:"invoice,omitempty"`
	// Number is the invoice's number: from the XML, or as its source read it — Amazon's.
	Number string `json:"number,omitempty"`
	// Order is the order it is for: from the XML, or as its source knows it — Amazon's.
	Order string    `json:"order,omitempty"`
	Size  int       `json:"size,omitempty"`
	Month string    `json:"month"` // 2026-11: the receipt's, as its name begins, else when it was sent
	At    time.Time `json:"at"`
	// Filed is a receipt not sent but found in the storage, put there by hand — booked by hand.
	Filed string `json:"filed,omitempty"` // its name there
	// Private is a receipt paid privately: not the company's to book. It stays in the ledger, so
	// it is never sent again, cannot be taken out to go again, and is left out of the tax
	// adviser's zip.
	Private bool `json:"private,omitempty"`
}

// LedgerData is the ledger's file: what was sent, when each source last looked at a month, and
// when the tax adviser was told of one.
type LedgerData struct {
	Docs []SentDoc `json:"docs"`
	// Checked is when each source last looked at a month, by source and month: 2026-11.
	Checked map[string]map[string]time.Time `json:"checked"`
	// Again are the receipts taken out to go again: past what the storage has filed by hand.
	Again []SentDoc `json:"again,omitempty"`
	// Informed is when the tax adviser was told a month is booked, by month: 2026-11.
	Informed map[string]time.Time `json:"informed,omitempty"`
	// None is when a month was said to have nothing from a source — no customer invoice this
	// month — by source and month.
	None map[string]map[string]time.Time `json:"none,omitempty"`
}

// Ledger is the ledger in its file.
type Ledger struct {
	path string
	mu   sync.Mutex
}

// ledgers are the ledgers by file, one each: a run and the page share its lock.
var ledgers sync.Map

// LedgerOf is the ledger beside the configuration.
func LedgerOf(cfg *config.Config) *Ledger {
	path := filepath.Join(cfg.Dir, ledgerFile)
	l, _ := ledgers.LoadOrStore(path, &Ledger{path: path})
	return l.(*Ledger)
}

// read is the ledger as saved; empty if there is none yet.
func (l *Ledger) read() (LedgerData, error) {
	var d LedgerData
	return d, jsonfile.Read(l.path, &d)
}

// write saves the ledger: never half written.
func (l *Ledger) write(d LedgerData) error { return jsonfile.Write(l.path, d) }

// change reads the ledger, changes it and writes it back.
func (l *Ledger) change(f func(*LedgerData)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	d, err := l.read()
	if err != nil {
		return err
	}
	f(&d)
	return l.write(d)
}

// Data is the ledger as it is.
func (l *Ledger) Data() (LedgerData, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.read()
}

// HashOf is a file's SHA-256; none of no file — a draft in sevDesk has none.
func HashOf(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// sentBefore is the receipt as the ledger has it, if it does: the same file, the same e-invoice
// from any source, or the same receipt by its key. Entries from before keys, without one, go by
// their name. An invoice without XML — Amazon's downloads — is matched with the same mailed as an
// e-invoice by its order and number; by its order alone if one of the two has no number known.
func sentBefore(docs []SentDoc, source string, a email.Attachment) (SentDoc, bool) {
	hash := HashOf(a.Data)
	id := identify(a)
	for _, d := range docs {
		if hash != "" && d.Hash == hash {
			return d, true
		}
		if id.invoice != "" && d.Invoice == id.invoice {
			return d, true
		}
		if id.order != "" && d.Order == id.order && (id.invoice == "") != (d.Invoice == "") &&
			(id.number == "" || d.Number == "" || id.number == d.Number) {
			return d, true
		}
		if d.Source != source {
			continue
		}
		if (a.Key != "" && d.Key == a.Key) || (d.Key == "" && d.Name == a.Filename) {
			return d, true
		}
	}
	return SentDoc{}, false
}

// identity is what a receipt is, whatever its file: its e-invoice — seller and number —, its
// number and its order.
type identity struct{ invoice, number, order string }

// identify reads a receipt's identity: from the XML inside the PDF, else as its source knows it.
func identify(a email.Attachment) identity {
	if f, ok := einvoice.FactsFromPDF(a.Data); ok {
		id := identity{invoice: f.ID(), number: f.Number, order: f.Order}
		if id.order == "" {
			id.order = a.Order
		}
		return id
	}
	return identity{number: a.Number, order: a.Order}
}

// newDoc is the ledger's entry for a receipt of source, now.
func newDoc(source string, a email.Attachment, now time.Time) SentDoc {
	id := identify(a)
	return SentDoc{Source: source, Name: a.Filename, Key: a.Key, Hash: HashOf(a.Data), Size: len(a.Data),
		Invoice: id.invoice, Number: id.number, Order: id.order, Month: docMonth(a.Filename, now), At: now}
}

// Sent says whether a receipt was mailed before, or found filed by hand, and when.
func (l *Ledger) Sent(source string, a email.Attachment) (string, bool, error) {
	d, err := l.Data()
	if err != nil {
		return "", false, fmt.Errorf("ledger: %w", err)
	}
	doc, ok := sentBefore(d.Docs, source, a)
	if !ok {
		return "", false, nil
	}
	if doc.Private {
		return "marked private — not booked", true, nil
	}
	if doc.Filed != "" {
		return "filed by hand as " + doc.Filed, true, nil
	}
	return "sent on " + doc.At.Local().Format("02.01.2006 15:04") + " already", true, nil
}

// Done says whether a receipt is done with — mailed before, filed by hand or marked private, and
// not taken out to go again — and how: what a run on its own leaves alone.
func (l *Ledger) Done(source string, a email.Attachment) (string, bool) {
	how, sent, err := l.Sent(source, a)
	if err != nil || !sent || l.again(source, a) {
		return "", false
	}
	return how, true
}

// again says whether a receipt was taken out to go again.
func (l *Ledger) again(source string, a email.Attachment) bool {
	d, err := l.Data()
	if err != nil {
		return false
	}
	_, ok := sentBefore(d.Again, source, a)
	return ok
}

// RecordFiled notes a receipt found in the storage, filed by hand, as booked.
func (l *Ledger) RecordFiled(source string, a email.Attachment, filed string) error {
	now := time.Now()
	return l.change(func(d *LedgerData) {
		if _, ok := sentBefore(d.Docs, source, a); ok {
			return
		}
		doc := newDoc(source, a, now)
		doc.Filed = filed
		d.Docs = append(d.Docs, doc)
		markChecked(d, source, doc.Month, now)
	})
}

// Record notes receipts as mailed now, and their months as looked at.
func (l *Ledger) Record(source string, files []email.Attachment) error {
	now := time.Now()
	return l.change(func(d *LedgerData) {
		for _, f := range files {
			if _, ok := sentBefore(d.Docs, source, f); ok {
				continue
			}
			doc := newDoc(source, f, now)
			d.Docs = append(d.Docs, doc)
			markChecked(d, source, doc.Month, now)
			// Sent again as asked: no longer waiting to.
			d.Again = slices.DeleteFunc(d.Again, func(a SentDoc) bool {
				_, same := sentBefore([]SentDoc{a}, source, f)
				return same
			})
		}
	})
}

// Checked notes that a source looked at a month now, whatever it found.
func (l *Ledger) Checked(source string, month time.Time) error {
	return l.change(func(d *LedgerData) { markChecked(d, source, month.Format("2006-01"), time.Now()) })
}

// markChecked notes that source looked at month at at.
func markChecked(d *LedgerData, source, month string, at time.Time) {
	mark(&d.Checked, source, month, at)
}

// mark sets m[source][month], making the maps as wanted.
func mark(m *map[string]map[string]time.Time, source, month string, at time.Time) {
	if *m == nil {
		*m = map[string]map[string]time.Time{}
	}
	if (*m)[source] == nil {
		(*m)[source] = map[string]time.Time{}
	}
	(*m)[source][month] = at
}

// SetNone says a month has nothing from source, or takes that back.
func (l *Ledger) SetNone(source string, month time.Time, none bool) error {
	key := month.Format("2006-01")
	return l.change(func(d *LedgerData) {
		if !none {
			delete(d.None[source], key)
			if len(d.None[source]) == 0 {
				delete(d.None, source)
			}
			return
		}
		mark(&d.None, source, key, time.Now())
	})
}

// Inform notes that the tax adviser was told the month is booked, now.
func (l *Ledger) Inform(month time.Time) error {
	return l.change(func(d *LedgerData) {
		if d.Informed == nil {
			d.Informed = map[string]time.Time{}
		}
		d.Informed[month.Format("2006-01")] = time.Now()
	})
}

// ErrPrivate is a receipt marked private asked to go again: the mark must go first.
var ErrPrivate = errors.New("marked private")

// isDoc says whether doc is the receipt of source by id: its hash, or its name for one without.
func isDoc(doc SentDoc, source, id string) bool {
	return doc.Source == source && (doc.Hash == id || doc.Hash == "" && doc.Name == id)
}

// SetPrivate marks a receipt as paid privately, or takes the mark off; the receipt as it is then.
func (l *Ledger) SetPrivate(source, id string, private bool) (SentDoc, bool, error) {
	var found SentDoc
	ok := false
	err := l.change(func(d *LedgerData) {
		for i := range d.Docs {
			if isDoc(d.Docs[i], source, id) {
				d.Docs[i].Private = private
				found, ok = d.Docs[i], true
			}
		}
	})
	return found, ok, err
}

// PrivateDocs are the receipts marked private, by hash and by name: the zip leaves them out.
func PrivateDocs(d LedgerData) (hashes, names map[string]bool) {
	hashes, names = map[string]bool{}, map[string]bool{}
	for _, doc := range d.Docs {
		if doc.Private {
			if doc.Hash != "" {
				hashes[doc.Hash] = true
			}
			names[doc.Name] = true
		}
	}
	return hashes, names
}

// Forget takes a receipt out of the ledger, by its hash, or by name for one without: it may be
// mailed again. Not one marked private: errPrivate.
func (l *Ledger) Forget(source, id string) (bool, error) {
	found, private := false, false
	err := l.change(func(d *LedgerData) {
		d.Docs = slices.DeleteFunc(d.Docs, func(doc SentDoc) bool {
			if doc.Private && isDoc(doc, source, id) {
				private = true
				return false
			}
			gone := isDoc(doc, source, id)
			if gone {
				found = true
				// Past the storage too: what is filed by hand there goes all the same.
				d.Again = append(d.Again, doc)
			}
			return gone
		})
	})
	if err == nil && private {
		return false, ErrPrivate
	}
	return found, err
}

// docMonth is a receipt's month as its name begins, 11_2026_…: 2026-11; else at's.
func docMonth(name string, at time.Time) string {
	if mm, yyyy, ok := naming.Month(filepath.Base(name)); ok {
		return yyyy + "-" + mm
	}
	return at.Format("2006-01")
}

// NoteChecked notes in the ledger that a source looked at a month, saying so in the log should
// the ledger fail: the run went well all the same.
func NoteChecked(cfg *config.Config, source string, month time.Time) {
	if cfg.Dir == "" {
		return
	}
	if err := LedgerOf(cfg).Checked(source, month); err != nil {
		ArchiveLog.Printf("WARNING: ledger: %v", err)
	}
}

// LedgerMail is the mail configuration with the ledger: receipts not mailed twice. None without a
// configuration's folder, as in tests.
func LedgerMail(cfg *config.Config) email.MailConfig {
	mail := cfg.Mail
	if cfg.Dir != "" {
		mail.Ledger = LedgerOf(cfg)
	}
	// DATEV by its APIs: the receipts are uploaded to Belege online, not mailed. By mail: mailed
	// to the client's address for invoices received, instead of sevDesk's Autobox.
	mail.Deliver = datev.Deliverer(cfg)
	mail.To, mail.CC = cfg.ReceiptsTo(), cfg.ReceiptsCopyTo()
	// sevDesk by its API: the receipts it can read booked as vouchers on their accounts,
	// the others mailed to the Autobox as before.
	if mail.Deliver == nil {
		autobox := mail
		mail.Deliver = sevdesk.Deliverer(cfg, func(vendor string, a email.Attachment) error {
			return email.Send(autobox, "Deine PDF-Rechnungen von "+vendor, a)
		})
	}
	return mail
}

// RecordDraft notes a draft invoice made in sevDesk for a month: the month's Kundenrechnung, with
// its work log's name if there is one.
func RecordDraft(cfg *config.Config, month time.Time, name string) {
	RecordDraftFor(cfg, month, name, "")
}

// RecordDraftFor is RecordDraft for one of a month's several invoices: id tells it from the
// others — its client and order number.
func RecordDraftFor(cfg *config.Config, month time.Time, name, id string) {
	if cfg.Dir == "" {
		return
	}
	if name == "" {
		name = month.Format("01_2006") + "_Rechnung_Entwurf"
	}
	key := "draft-" + month.Format("2006-01")
	if id != "" {
		key += "-" + id
	}
	draft := email.Attachment{Filename: name, Key: key}
	if err := LedgerOf(cfg).Record(JobSources["harvest-invoice"], []email.Attachment{draft}); err != nil {
		ArchiveLog.Printf("WARNING: ledger: %v", err)
	}
}

// SourceName is the ledger's name for a job's source: Apple for apple-invoice.
func SourceName(job string) string {
	if name, ok := JobSources[job]; ok {
		return name
	}
	return strings.TrimSuffix(job, "-invoice")
}

// JobSources are the sources by the jobs that fetch them.
var JobSources = map[string]string{
	"travel-expense":   "Reisekosten",
	"harvest-invoice":  "Kundenrechnung",
	"amazon-invoice":   "Amazon",
	"apple-invoice":    "Apple",
	"vodafone-invoice": "Vodafone",
}
