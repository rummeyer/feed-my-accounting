// Package billing is the customer invoice written here, with DATEV: the month's hours from
// Harvest as a draft to look at, then — only at a press — issued under the next number and sent:
// to the client by mail, to DATEV as an invoice sent, to the storage and to Paperless. Each step
// noted as done, so that one failing is done again alone, never twice.
package billing

import (
	"encoding/json"
	"errors"
	"feed-my-accounting/internal/naming"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"feed-my-accounting/internal/archive"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/datev"
	"feed-my-accounting/internal/einvoice"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/harvest"
	"feed-my-accounting/internal/modules"
	"feed-my-accounting/internal/paperless"
)

// Log is where the invoices' steps are told.
var Log = log.New(os.Stderr, "", log.LstdFlags)

// StateFile keeps the draft and the invoices issued, beside the configuration.
const StateFile = "feed-my-accounting-invoices.json"

// Draft is the month's hours, fetched, waiting to be looked at and issued.
type Draft struct {
	Month   string    `json:"month"`  // 2026-11
	Client  string    `json:"client"` // the client's name, as on Kunden
	Hours   float64   `json:"hours"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	WorkLog string    `json:"workLog"` // its file beside the state
	Made    time.Time `json:"made"`
}

// Issued is an invoice issued: its number, and which of its ways it went.
type Issued struct {
	Number string    `json:"number"`
	Month  string    `json:"month"`
	Client string    `json:"client"`
	To     string    `json:"to"`
	Gross  int64     `json:"gross"` // cents
	At     time.Time `json:"at"`
	File   string    `json:"file"`           // the invoice, kept here
	Log    string    `json:"workLog"`        // its work log, kept here
	Mail   string    `json:"mail,omitempty"` // the customer's PDF, invoice and work log in one, kept here
	Mailed bool      `json:"mailed"`
	Datev  bool      `json:"datev"`
	Stored bool      `json:"stored"`
	Error  string    `json:"error,omitempty"` // the last step's failure, if one failed
}

// Done says all its ways are gone.
func (i Issued) Done(cfg *config.Config) bool {
	return i.Mailed && (i.Datev || !cfg.UsesDatev()) && i.Stored
}

type State struct {
	Draft  *Draft   `json:"draft,omitempty"`
	Issued []Issued `json:"issued"`
}

var mu sync.Mutex

func statePath(cfg *config.Config) string { return filepath.Join(cfg.Dir, StateFile) }

// Load is the state as kept; empty without one.
func Load(cfg *config.Config) (State, error) {
	var s State
	raw, err := os.ReadFile(statePath(cfg))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(raw, &s)
}

func save(cfg *config.Config, s State) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := statePath(cfg) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, statePath(cfg))
}

// folder is where the invoices issued are kept here, beside the configuration.
func folder(cfg *config.Config) string { return filepath.Join(cfg.Dir, "invoices") }

// Client is the client of the hours in Harvest: by its name in Harvest, else its name.
func Client(cfg *config.Config, harvestName string) (config.Client, error) {
	want := strings.ToLower(strings.TrimSpace(harvestName))
	for _, c := range cfg.TravelExpense.Clients {
		h := c.Harvest
		if h == "" {
			h = c.Name
		}
		if want != "" && (strings.ToLower(strings.TrimSpace(h)) == want || strings.ToLower(strings.TrimSpace(c.Name)) == want) {
			return c, nil
		}
	}
	return config.Client{}, fmt.Errorf("kein Kunde „%s“ unter Kunden – dort anlegen, oder bei ihm „Name in Harvest“ eintragen", harvestName)
}

// Prepare fetches the month's hours from Harvest and makes their work log: the draft.
func Prepare(cfg *config.Config, month time.Time) (*Draft, error) {
	mu.Lock()
	defer mu.Unlock()
	hc := modules.HarvestConfig(cfg)
	hc.Month = time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.Local)
	report, wl, err := harvest.MonthReport(hc)
	if err != nil {
		return nil, err
	}
	if report.TotalHours <= 0 {
		return nil, fmt.Errorf("keine Stunden in Harvest für %s", hc.Month.Format("01/2006"))
	}
	c, ok := cfg.InvoiceClient()
	if !ok {
		if c, err = Client(cfg, report.ClientName); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(folder(cfg), 0o700); err != nil {
		return nil, err
	}
	logFile := filepath.Join(folder(cfg), "draft_WorkLog.pdf")
	if err := os.WriteFile(logFile, wl.Data, 0o600); err != nil {
		return nil, err
	}
	d := &Draft{Month: hc.Month.Format("2006-01"), Client: c.Name, Hours: report.TotalHours, From: report.PeriodFrom, To: report.PeriodTo, WorkLog: logFile, Made: time.Now()}
	s, err := Load(cfg)
	if err != nil {
		return nil, err
	}
	s.Draft = d
	if err := save(cfg, s); err != nil {
		return nil, err
	}
	Log.Printf("Invoice draft for %s: %s, %.2f h", d.Month, d.Client, d.Hours)
	return d, nil
}

// Build is the invoice of a draft for a client, under a number — none for the preview.
func Build(cfg *config.Config, d *Draft, number string, issued time.Time) (einvoice.Invoice, error) {
	c, err := Client(cfg, d.Client)
	if err != nil {
		return einvoice.Invoice{}, err
	}
	co := cfg.Company
	days := c.PaymentDays
	if days <= 0 {
		days = 30
	}
	issued = time.Date(issued.Year(), issued.Month(), issued.Day(), 0, 0, 0, 0, time.Local)
	inv := einvoice.Invoice{
		Number:     number,
		Issued:     issued,
		PeriodFrom: d.From,
		PeriodTo:   d.To,
		Due:        issued.AddDate(0, 0, days),
		Seller: einvoice.Party{Name: co.Name, Street: co.Street, Zip: co.Zip, City: co.City, Country: co.Country, Contact: co.Contact,
			Phone: co.Phone, Email: co.Email, Web: co.Web, VATID: co.VATID, TaxNo: co.TaxNo, Register: co.Register, Managers: co.Managers},
		Buyer:      einvoice.Party{Name: c.Name, Contact: c.Name, Street: c.Street, Zip: c.Zip, City: c.City, Country: c.Country, Email: c.Email, VATID: c.VATID}, // the contact by its name, as sevDesk had it
		BuyerRef:   firstOf(c.BuyerRef, c.OrderRef),
		OrderRef:   c.OrderRef,
		VATPercent: 19,
		Bank:       einvoice.Bank{Name: co.BankName, IBAN: co.IBAN, BIC: co.BIC},
		Lines: []einvoice.Line{{ArticleNo: c.ArticleNo, Name: firstOf(c.Item, "Dienstleistung"), Description: c.ItemText,
			Quantity: int64(math.Round(d.Hours * 100)), Unit: "HUR", Price: int64(math.Round(c.Rate * 100))}},
	}
	shown := number
	if shown == "" {
		shown = "ENTWURF"
	}
	inv.Title = "Rechnungs Nr. " + shown
	inv.Texts = append(inv.Texts, fmt.Sprintf("Zahlungsbedingungen: Zahlung innerhalb von %d Tagen ab Rechnungseingang ohne Abzüge.", days))
	if c.OrderRef != "" {
		inv.Texts = append(inv.Texts, "Den Betrag erlauben wir uns für die erbrachte Dienstleistung im Rahmen Ihrer Bestellung Nr. "+c.OrderRef+" zu berechnen.")
	}
	if wl, err := os.ReadFile(d.WorkLog); err == nil && len(wl) > 0 {
		inv.Texts = append(inv.Texts, "Der Leistungsnachweis befindet sich im Anhang.")
		inv.Attachments = []einvoice.Attachment{{Name: firstOf(number, "Entwurf") + "_Zeitnachweis.pdf", Data: wl}}
	}
	inv.Texts = append(inv.Texts, "Vielen Dank.")
	if c.Rate <= 0 {
		return inv, fmt.Errorf("für %s fehlt der Stundensatz (Kunden)", c.Name)
	}
	return inv, nil
}

func firstOf(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// logo is the company's logo, as the invoice shows it; none without one.
func logo(cfg *config.Config) *einvoice.Logo {
	path := cfg.LogoPath()
	if path == "" {
		return nil
	}
	data, kind, err := harvest.LogoForPDF(path)
	if err != nil {
		return nil
	}
	return &einvoice.Logo{Data: data, Type: kind}
}

// Preview is the draft as its PDF — ENTWURF across it, no number — and the invoice it shows.
func Preview(cfg *config.Config) ([]byte, einvoice.Invoice, error) {
	s, err := Load(cfg)
	if err != nil {
		return nil, einvoice.Invoice{}, err
	}
	if s.Draft == nil {
		return nil, einvoice.Invoice{}, errors.New("noch kein Entwurf – erst „Vorschau“")
	}
	inv, err := Build(cfg, s.Draft, "", time.Now())
	if err != nil {
		return nil, inv, err
	}
	pdf, err := einvoice.PDF(inv, logo(cfg), time.Now())
	return pdf, inv, err
}

// Next is the number the next invoice gets: the one set on Kunden, unless taken; else the one
// after the highest in the storage and of those issued here.
func Next(cfg *config.Config, s State, now time.Time) (string, error) {
	highest := ""
	if storage(cfg) {
		iv, err := archive.ScanInvoices(cfg.Archive, now)
		if err != nil {
			return "", err // the storage not reached: no number, rather than one taken
		}
		highest = iv.Highest
	}
	for _, i := range s.Issued {
		if numberLess(highest, i.Number) {
			highest = i.Number
		}
	}
	next := archive.NextNumber(highest)
	if set := strings.TrimSpace(cfg.Company.NextInvoice); set != "" {
		if highest != "" && !numberLess(highest, set) {
			return "", fmt.Errorf("die eingetragene nächste Rechnungsnummer %s ist schon vergeben (höchste: %s) – unter Kunden ändern oder leeren", set, highest)
		}
		next = set
	}
	return next, nil
}

// storage says the storage keeps the invoices: its numbers count.
func storage(cfg *config.Config) bool {
	return cfg.Archive.Enabled && cfg.Archive.Remote != "" && strings.TrimSpace(cfg.Archive.InvoiceFolder) != ""
}

func numberLess(a, b string) bool {
	x, _ := strconv.Atoi(a)
	y, _ := strconv.Atoi(b)
	return x < y
}

// Issue issues the draft: the next number, the invoice made and kept here, then sent its ways.
// Only at a press on the page — never on its own.
func Issue(cfg *config.Config, configPath string) (Issued, error) {
	mu.Lock()
	s, err := Load(cfg)
	if err != nil {
		mu.Unlock()
		return Issued{}, err
	}
	if s.Draft == nil {
		mu.Unlock()
		return Issued{}, errors.New("kein Entwurf zum Ausstellen")
	}
	now := time.Now()
	number, err := Next(cfg, s, now)
	if err != nil {
		mu.Unlock()
		return Issued{}, err
	}
	if storage(cfg) {
		if taken, err := archive.InvoiceTaken(cfg.Archive, number, now); err != nil || taken {
			mu.Unlock()
			if err != nil {
				return Issued{}, err
			}
			return Issued{}, fmt.Errorf("Rechnung %s liegt schon in der Ablage", number)
		}
	}
	d := s.Draft
	inv, err := Build(cfg, d, number, now)
	if err != nil {
		mu.Unlock()
		return Issued{}, err
	}
	c, _ := Client(cfg, d.Client)
	if err := inv.Check(); err != nil {
		mu.Unlock()
		return Issued{}, err
	}
	pdf, err := einvoice.PDF(inv, logo(cfg), now)
	if err != nil {
		mu.Unlock()
		return Issued{}, err
	}
	month, _ := time.ParseInLocation("2006-01", d.Month, time.Local)
	name := naming.Invoice(int(month.Month()), month.Year(), number)
	file := filepath.Join(folder(cfg), name)
	logName := harvest.WorkLogName(month, number)
	logFile := filepath.Join(folder(cfg), logName)
	if err := os.WriteFile(file, pdf, 0o600); err != nil {
		mu.Unlock()
		return Issued{}, err
	}
	// The customer's PDF: the work log behind the invoice, in one, as sevDesk's came. Not to be
	// made: the two apart, as before.
	mailFile := ""
	if wl, err := os.ReadFile(d.WorkLog); err == nil {
		os.WriteFile(logFile, wl, 0o600)
		if both, err := einvoice.PDFWith(inv, logo(cfg), now, wl); err != nil {
			Log.Printf("WARNING: invoice %s and its work log not in one PDF, sent apart: %v", number, err)
		} else if p := filepath.Join(folder(cfg), "mail_"+name); os.WriteFile(p, both, 0o600) == nil {
			mailFile = p
		}
	}
	is := Issued{Number: number, Month: d.Month, Client: c.Name, To: c.Email, Gross: inv.Gross(), At: now, File: file, Log: logFile, Mail: mailFile}
	s.Issued = append(s.Issued, is)
	s.Draft = nil
	if err := save(cfg, s); err != nil {
		mu.Unlock()
		return is, err
	}
	// The number taken: the one set on Kunden used up.
	if strings.TrimSpace(cfg.Company.NextInvoice) != "" && configPath != "" {
		if fresh, err := config.ReadConfig(configPath); err == nil {
			fresh.Company.NextInvoice = ""
			if err := config.SaveConfig(configPath, fresh); err != nil {
				Log.Printf("WARNING: next invoice number not cleared: %v", err)
			}
		}
	}
	mu.Unlock()
	Log.Printf("Invoice %s issued: %s, %s", number, c.Name, einvoice.Euro(inv.Gross()))
	return Send(cfg, number)
}

// Send sends an invoice issued its ways not gone yet: to the client, to DATEV, to the storage
// and Paperless. Each noted as it is done.
func Send(cfg *config.Config, number string) (Issued, error) {
	mu.Lock()
	defer mu.Unlock()
	s, err := Load(cfg)
	if err != nil {
		return Issued{}, err
	}
	idx := -1
	for i := range s.Issued {
		if s.Issued[i].Number == number {
			idx = i
		}
	}
	if idx < 0 {
		return Issued{}, fmt.Errorf("Rechnung %s ist nicht hier ausgestellt", number)
	}
	is := &s.Issued[idx]
	pdf, err := os.ReadFile(is.File)
	if err != nil {
		return *is, err
	}
	wl, _ := os.ReadFile(is.Log)
	name, logName := filepath.Base(is.File), filepath.Base(is.Log)
	var errs []error
	note := func(step string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", step, err))
			Log.Printf("Invoice %s: %s failed: %v", number, step, err)
		} else {
			Log.Printf("Invoice %s: %s", number, step)
		}
		save(cfg, s)
	}
	c, cerr := Client(cfg, is.Client)
	if !is.Mailed {
		err := cerr
		if err == nil {
			// As sevDesk sent it: the invoice with its work log behind in one PDF, named by its
			// number, and the work log once more on its own. Without the one PDF: the two apart.
			files := []email.Attachment{{Filename: name, Data: pdf}}
			if both, err := os.ReadFile(is.Mail); is.Mail != "" && err == nil {
				files = []email.Attachment{{Filename: is.Number + ".pdf", Data: both}}
			}
			if len(wl) > 0 {
				files = append(files, email.Attachment{Filename: logName, Data: wl})
			}
			m := email.Mail{To: c.Email, Cc: joinList(c.CC, cfg.Company.Email), Subject: mailSubject(cfg, c, *is),
				Text: mailText(cfg, c, *is), Attachments: files}
			err = email.SendMail(cfg.Mail, m)
		}
		is.Mailed = err == nil
		note("mailed to "+is.To, err)
	}
	if !is.Datev && cfg.Accounting.Provider == config.ProviderDatev {
		dc := cfg.Datev
		err := datev.For(cfg.Dir).Upload(dc, dc.Client, name, pdf, datev.InvoiceSent, "Rechnung "+is.Number+" · "+is.Client)
		is.Datev = err == nil
		note("uploaded to DATEV", err)
	}
	if !is.Datev && cfg.DatevByMail() {
		// The invoice alone, without the work log's pages, to the client's address for invoices
		// sent.
		to := strings.TrimSpace(cfg.Accounting.DatevMail.Outgoing)
		err := errors.New("keine DATEV-Adresse für Rechnungsausgang (Einstellungen › Buchhaltung)")
		if to != "" {
			err = email.SendMail(cfg.Mail, email.Mail{To: to, Subject: fmt.Sprintf("Rechnung %s – %s", is.Number, is.Client),
				Text: "Rechnung " + is.Number + " an " + is.Client + ".", Attachments: []email.Attachment{{Filename: name, Data: pdf}}})
		}
		is.Datev = err == nil
		note("mailed to DATEV", err)
	}
	if !is.Stored {
		err := archive.ArchiveInvoice(cfg.Archive, name, pdf)
		if err == nil && len(wl) > 0 {
			err = archive.ArchiveInvoice(cfg.Archive, logName, wl)
		}
		if err == nil && cfg.Paperless.Enabled {
			w := paperless.PaperlessWaiting{Name: name, Source: is.Client, Title: "Rechnung " + is.Number + " " + is.Client,
				Created: is.At.Format("2006-01-02"), Invoice: true}
			if qerr := paperless.QueueKeyedForPaperless(cfg.Dir, w, pdf, "invoice-"+is.Number); qerr != nil {
				Log.Printf("WARNING: not queued for Paperless: %v", qerr)
			}
			paperless.FlushPaperless(cfg)
		}
		is.Stored = err == nil
		note("stored", err)
	}
	is.Error = ""
	if err := errors.Join(errs...); err != nil {
		is.Error = err.Error()
	}
	save(cfg, s)
	return *is, errors.Join(errs...)
}

func joinList(parts ...string) string {
	var out []string
	seen := map[string]bool{}
	for _, p := range parts {
		for _, a := range strings.Split(p, ",") {
			a = strings.TrimSpace(a)
			if a != "" && !seen[strings.ToLower(a)] {
				seen[strings.ToLower(a)] = true
				out = append(out, a)
			}
		}
	}
	return strings.Join(out, ", ")
}

// mailText is the mail the invoice goes with.
func mailText(cfg *config.Config, c config.Client, is Issued) string {
	return fillMail(cfg, c, is, firstOf(strings.TrimSpace(cfg.InvoiceMail.Text), config.DefaultInvoiceText))
}

// mailSubject is the invoice mail's subject, as set or by default.
func mailSubject(cfg *config.Config, c config.Client, is Issued) string {
	return fillMail(cfg, c, is, firstOf(strings.TrimSpace(cfg.InvoiceMail.Subject), config.DefaultInvoiceSubject))
}

// optional is a part of the invoice mail in brackets: left out if a placeholder in it is empty,
// "[ zur Bestellung Nr. {Bestellung}]" without an order number, say.
var optional = regexp.MustCompile(`\[([^\[\]]*)\]`)

// fillMail fills the invoice mail's placeholders: the number, the month, the gross sum, the
// customer, their order number, the company, the contact, the signature.
func fillMail(cfg *config.Config, c config.Client, is Issued, tpl string) string {
	month, _ := time.ParseInLocation("2006-01", is.Month, time.Local)
	values := strings.NewReplacer(
		"{Nr}", is.Number,
		"{Monat}", monthName(month),
		"{Betrag}", einvoice.Euro(is.Gross),
		"{Kunde}", firstOf(c.Name, is.Client),
		"{Bestellung}", strings.TrimSpace(c.OrderRef),
		"{Firma}", cfg.Company.Name,
		"{Ansprechpartner}", firstOf(cfg.Company.Contact, cfg.Company.Name),
		"{Signatur}", signature(cfg.Company),
	)
	tpl = optional.ReplaceAllStringFunc(tpl, func(part string) string {
		part = part[1 : len(part)-1]
		for _, p := range placeholder.FindAllString(part, -1) {
			if strings.TrimSpace(values.Replace(p)) == "" {
				return ""
			}
		}
		return part
	})
	return values.Replace(tpl)
}

// placeholder is one of the mail's placeholders.
var placeholder = regexp.MustCompile(`\{[A-Za-z]+\}`)

// signature is the mail's signature as sevDesk's was: the greeting, the contact, how to reach
// them, the address, the register; each line only if set.
func signature(co config.CompanyConfig) string {
	var b strings.Builder
	line := func(label, v string) {
		if v = strings.TrimSpace(v); v != "" {
			b.WriteString(label + v + "\n")
		}
	}
	b.WriteString("—\nGruß / Kind regards\n")
	line("", firstOf(co.Contact, co.Name))
	b.WriteString("\n")
	line("Telefon: ", firstOf(co.MailPhone, co.Phone))
	line("Mobil: ", co.Mobile)
	line("E-Mail: ", co.Email)
	if co.Name != "" || co.Street != "" {
		b.WriteString("\nAnschrift:\n")
		line("", co.Name)
		line("", strings.Trim(co.Street+", "+strings.TrimSpace(co.Zip+" "+co.City), ", "))
	}
	if co.Register != "" || co.VATID != "" || co.Managers != "" {
		b.WriteString("\n")
		line("Registergericht: ", co.Register)
		line("USt-IdNr.: ", co.VATID)
		line("Geschäftsführer: ", co.Managers)
	}
	return strings.TrimRight(b.String(), "\n")
}

var months = []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}

func monthName(t time.Time) string { return fmt.Sprintf("%s %d", months[t.Month()-1], t.Year()) }

// Recent are the invoices issued here, the newest first.
func Recent(s State) []Issued {
	out := append([]Issued(nil), s.Issued...)
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}
