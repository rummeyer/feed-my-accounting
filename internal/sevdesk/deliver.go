package sevdesk

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/einvoice"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/pdfdoc"
)

var logger = log.New(os.Stderr, "[sevdesk] ", log.LstdFlags)

// SetLogOutput redirects this package's log output to the given writer.
func SetLogOutput(w io.Writer) { logger.SetOutput(w) }

// accounts are the booking accounts set: by kind of receipt for Vodafone's, by vendor for the
// others — Apple, Amazon, a further sender's rule by its name.
func accounts(cfg *config.Config) map[string]string {
	api := cfg.Accounting.Sevdesk
	all := map[string]string{
		KindVodafoneMobile: api.VodafoneMobile,
		KindVodafoneCable:  api.VodafoneCable,
		"Apple":            api.Apple,
		"Amazon":           api.Amazon,
		email.KindMileage:  api.Mileage,
		email.KindMeals:    api.Meals,
		email.KindLodging:  api.Lodging,
	}
	for _, rule := range cfg.MailReceipts.Rules {
		if rule.On() {
			all[rule.Name] = rule.Account
		}
	}
	for key, number := range all {
		if all[key] = strings.TrimSpace(number); all[key] == "" {
			delete(all, key)
		}
	}
	return all
}

// Read is what a receipt says: an e-invoice's XML inside the PDF first — ZUGFeRD, Factur-X —,
// exact whatever the page looks like; else its text, if its layout is one this package reads:
// see readers. The text as the built-in reader finds it first, then as pdftotext lays it out —
// the Bundesanzeiger's figures come apart in the first.
func Read(a email.Attachment) (Receipt, bool) {
	if f, ok := einvoice.FactsFromPDF(a.Data); ok {
		if r, ok := fromFacts(f); ok {
			return r, true
		}
	}
	if text, err := pdfdoc.Text(a.Data, 4); err == nil {
		if r, ok := ReadText(text); ok {
			return r, true
		}
	}
	if text := pdfdoc.LayoutText(a.Data, 4); text != "" {
		return ReadText(text)
	}
	return Receipt{}, false
}

// Deliverer files the receipts it can read — or knows, as the travel expenses made here — as
// open vouchers, by the API, each on its account; the others go on by mail: mailed by send. Nil unless sevDesk is reached by its API, with a
// token and an account set.
func Deliverer(cfg *config.Config, send func(vendor string, a email.Attachment) error) func(vendor string, a email.Attachment) error {
	api := cfg.Accounting.Sevdesk
	if cfg.Accounting.Provider != config.ProviderSevdeskAPI || api.Token == "" || len(accounts(cfg)) == 0 {
		return nil
	}
	client := New(api.Token)
	return func(vendor string, a email.Attachment) error {
		// Only what is read is filed, on its sender's account — Vodafone's by its kind.
		r, ok := Known(a)
		if !ok {
			r, ok = Read(a)
		}
		key := r.Kind
		if key == "" {
			key = vendor
		}
		number := accounts(cfg)[key]
		if !ok || number == "" {
			// Meant to be booked, but not read: mailed all the same, and said so on Receipts.
			if !ok && hasAccount(cfg, vendor) {
				email.BooksLog.Printf("⚠ %s: not read, its layout not known or its sums not adding up — mailed to the Autobox instead; check it in sevDesk", a.Filename)
				noteUnread(cfg, vendor, a.Filename, time.Now())
			}
			return send(vendor, a)
		}
		return deliverRead(cfg, client, r, number, vendor, a, send)
	}
}

// deliverRead files a receipt read — but a credit note on sevDesk's bookkeeping 2.0, which is
// mailed: income on an expense account is known to work on 1.0 only.
func deliverRead(cfg *config.Config, client *Client, r Receipt, number, vendor string, a email.Attachment, send func(string, email.Attachment) error) error {
	if r.Credit {
		if version, err := client.Version(); err != nil {
			return err
		} else if version != legacyVersion {
			email.BooksLog.Printf("⚠ %s: a credit note, not booked by the API on sevDesk's bookkeeping %s — mailed to the Autobox instead; check it in sevDesk", a.Filename, version)
			noteUnread(cfg, vendor, a.Filename, time.Now())
			return send(vendor, a)
		}
	}
	if err := File(client, r, number, a); err != nil {
		return err
	}
	DismissUnread(cfg, a.Filename)
	return nil
}

// Known is the receipt its maker knows, at 0 % without VAT: a flat rate's.
func Known(a email.Attachment) (Receipt, bool) {
	k := a.Known
	if k == nil || k.Gross <= 0 {
		return Receipt{}, false
	}
	return Receipt{Kind: k.Kind, Supplier: k.Supplier, Number: k.Number, Date: k.Date,
		Net: k.Gross, Gross: k.Gross, Rule: RuleTaxFree}, true
}

// File books a receipt read as an open voucher on the account with that number: not again if
// sevDesk has one with its number already.
func File(client *Client, r Receipt, number string, a email.Attachment) error {
	if filed, err := client.Filed(r.Number); err != nil {
		return err
	} else if filed {
		email.BooksLog.Printf("%s: in sevDesk already, as %s", a.Filename, r.Number)
		return nil
	}
	account, err := client.Account(number, r.Rate, r.Rule, r.Credit)
	if err != nil {
		return err
	}
	file, err := client.Upload(a.Filename, a.Data)
	if err != nil {
		return err
	}
	comment, as := fmt.Sprintf("%s %s", r.Supplier, r.Date.Format("01/2006")), "a voucher"
	if r.Credit {
		comment, as = "Gutschrift "+comment, "income, a credit note"
	}
	if err := client.Voucher(r, account, file, comment); err != nil {
		return err
	}
	email.BooksLog.Printf("%s: booked as %s, %s %s, %.2f € on %s %s", a.Filename, as, r.Supplier, r.Number, r.Gross, number, account.Name)
	return nil
}

// Drafts says by source on Receipts whose receipts become drafts by the API: "all", "some" —
// the further senders, some with an account — or "" for none, mailed.
func Drafts(cfg *config.Config) map[string]string {
	drafts := map[string]string{}
	if cfg.Accounting.Provider != config.ProviderSevdeskAPI || cfg.Accounting.Sevdesk.Token == "" {
		return drafts
	}
	set := accounts(cfg)
	if set[KindVodafoneMobile] != "" || set[KindVodafoneCable] != "" {
		drafts["vodafone"] = "all"
	}
	switch travel := []string{set[email.KindMileage], set[email.KindMeals], set[email.KindLodging]}; {
	case travel[0] != "" && travel[1] != "" && travel[2] != "":
		drafts["travel"] = "all"
	case travel[0] != "" || travel[1] != "" || travel[2] != "":
		drafts["travel"] = "some"
	}
	for _, source := range []string{"Apple", "Amazon"} {
		if set[source] != "" {
			drafts[strings.ToLower(source)] = "all"
		}
	}
	on, with := 0, 0
	for _, rule := range cfg.MailReceipts.Rules {
		if rule.On() {
			on++
			if set[rule.Name] != "" {
				with++
			}
		}
	}
	switch {
	case with > 0 && with == on:
		drafts["mail-receipts"] = "all"
	case with > 0:
		drafts["mail-receipts"] = "some"
	}
	return drafts
}
