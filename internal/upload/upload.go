// Package upload sends a receipt brought by hand — a hotel's invoice, a shop's slip — the ways the
// fetched ones go: mailed to the books (sevDesk's Autobox, DATEV's address for invoices received)
// or uploaded by DATEV's API, copied to the storage, queued for Paperless, noted in the ledger.
package upload

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // a photo's size read
	_ "image/png"
	"strings"
	"sync"
	"time"

	"github.com/go-pdf/fpdf"

	"feed-my-accounting/internal/archive"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/pdfdoc"
)

// MaxSize is the largest file taken.
const MaxSize = 20 << 20

// ErrKind is a file neither a PDF nor a photo.
var ErrKind = errors.New("nur PDF, JPEG oder PNG")

// fixedDate is the photo's PDF's date of making: any fixed one.
var fixedDate = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// ToPDF is the file as a PDF: a PDF as it is, a photo (JPEG, PNG) on an A4 page of its own,
// as large as fits.
func ToPDF(data []byte) ([]byte, error) {
	if bytes.HasPrefix(data, []byte("%PDF")) {
		return data, nil
	}
	data = upright(data) // a phone's photo the way it was held
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (kind != "jpeg" && kind != "png") || cfg.Width == 0 || cfg.Height == 0 {
		return nil, ErrKind
	}
	tp := map[string]string{"jpeg": "JPG", "png": "PNG"}[kind]
	// The same photo always the same PDF, byte for byte — no time of making in it — so that one
	// uploaded twice is known as sent.
	doc := pdfdoc.New(func(p *fpdf.Fpdf) {
		p.SetMargins(10, 10, 10)
		p.SetAutoPageBreak(false, 10)
		p.SetCatalogSort(true)
		p.SetCreationDate(fixedDate)
		p.SetModificationDate(fixedDate)
	})
	opts := fpdf.ImageOptions{ImageType: tp, ReadDpi: false}
	doc.RegisterImageOptionsReader("receipt", opts, bytes.NewReader(data))
	if err := doc.Error(); err != nil {
		return nil, fmt.Errorf("Foto: %w", err)
	}
	// Fitted into the page within its margins, the proportions kept.
	maxW, maxH := 190.0, 277.0
	w, h := maxW, maxW*float64(cfg.Height)/float64(cfg.Width)
	if h > maxH {
		w, h = maxH*float64(cfg.Width)/float64(cfg.Height), maxH
	}
	doc.ImageOptions("receipt", 10+(maxW-w)/2, 10, w, h, false, opts, 0, "")
	return doc.Bytes()
}

// Name is the receipt's file name by who issued it and its date:
// 12_2026_Rechnung_Hotel-Adler_14122026.pdf.
func Name(issuer string, date time.Time) string { return mailreceipts.FileName(issuer, date) }

// mu lets one upload through at a time: the check for one sent before and the note after it one
// step — the same file uploaded twice at once goes once.
var mu sync.Mutex

// freeName is name, or with _2, _3… before .pdf while the ledger has another file of it: two
// receipts of one issuer on one day — two taxi rides — both kept in the storage.
func freeName(cfg *config.Config, name, hash string) string {
	d, err := ledger.LedgerOf(cfg).Data()
	if err != nil {
		return name
	}
	taken := map[string]bool{}
	for _, doc := range d.Docs {
		if doc.Hash != hash {
			taken[doc.Name] = true
		}
	}
	base := strings.TrimSuffix(name, ".pdf")
	for n := 2; taken[name]; n++ {
		name = fmt.Sprintf("%s_%d.pdf", base, n)
	}
	return name
}

// Send sends the receipt from issuer of date: none twice — the same file, by its content, said so
// and left. The answer says what was done.
func Send(cfg *config.Config, issuer string, date time.Time, data []byte) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	issuer = strings.TrimSpace(issuer)
	if issuer == "" {
		return "", errors.New("von wem? (z. B. der Name des Hotels)")
	}
	pdf, err := ToPDF(data)
	if err != nil {
		return "", err
	}
	hash := ledger.HashOf(pdf)
	name := Name(issuer, date)
	if cfg.Dir != "" {
		name = freeName(cfg, name, hash)
	}
	a := email.Attachment{Filename: name, Data: pdf, Key: "upload-" + hash}
	mail := archive.BelegeMail(cfg)
	if l, ok := mail.Ledger.(interface {
		Done(string, email.Attachment) (string, bool)
	}); ok {
		if how, done := l.Done(issuer, a); done {
			return "", fmt.Errorf("%s: schon gesendet – nicht noch einmal (%s)", a.Filename, how)
		}
	}
	if err := email.SendPDFs(mail, issuer, []email.Attachment{a}); err != nil {
		return a.Filename, err
	}
	return a.Filename, nil
}
