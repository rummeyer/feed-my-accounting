package billing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/einvoice"
)

func testConfig(t *testing.T) *config.Config {
	dir := t.TempDir()
	cfg := &config.Config{Dir: dir}
	cfg.Accounting.Provider = "datev"
	cfg.Company = config.CompanyConfig{Name: "Muster Consulting GmbH", Street: "Musterweg 1", Zip: "12345", City: "Musterstadt",
		Contact: "Max Mustermann", Phone: "+49 30 1234567", Email: "max@example.com", VATID: "DE123456789", TaxNo: "12/345/67890",
		IBAN: "DE02120300000000202051", BIC: "BYLADEM1001", BankName: "Musterbank"}
	cfg.TravelExpense.Clients = []config.Client{{ID: "1", Name: "Acme GmbH", Street: "Hauptstraße 5", Zip: "54321", City: "Beispielstadt",
		Email: "rechnung@acme.example", VATID: "DE987654321", OrderRef: "4500012345", ArticleNo: "0102", Item: "Beratung",
		ItemText: "Software-Architektur\nAbrechnung in Stunden gemäß Zeitnachweis", Rate: 250, PaymentDays: 30}}
	cfg.HarvestInvoice.ClientID = "1"
	cfg.HarvestInvoice.Harvest.Client = "ACME"
	return cfg
}

func draft(t *testing.T, cfg *config.Config) *Draft {
	os.MkdirAll(folder(cfg), 0o700)
	wl := filepath.Join(folder(cfg), "draft_WorkLog.pdf")
	os.WriteFile(wl, []byte("%PDF-1.4 work log"), 0o600)
	d := &Draft{Month: "2026-11", Client: "Acme GmbH", Hours: 80, From: time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local),
		To: time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local), WorkLog: wl}
	if err := save(cfg, State{Draft: d}); err != nil {
		t.Fatal(err)
	}
	return d
}

// The client of the hours by its name in Harvest; the invoice as sevDesk's had it — the sums, the
// texts, the work log along.
func TestBuild(t *testing.T) {
	cfg := testConfig(t)
	if c, err := Client(cfg, "acme"); err != nil || c.Name != "Acme GmbH" {
		t.Fatalf("by Harvest's name: %v %v", c.Name, err)
	}
	if _, err := Client(cfg, "Initech"); err == nil {
		t.Fatal("a client not on Kunden found")
	}
	inv, err := Build(cfg, draft(t, cfg), "0204", time.Date(2026, 12, 2, 15, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Check(); err != nil {
		t.Fatal(err)
	}
	if inv.Gross() != 2380000 || inv.Due.Format("02.01.2006") != "01.01.2027" || inv.BuyerRef != "4500012345" || len(inv.Attachments) != 1 ||
		inv.Attachments[0].Name != "0204_Zeitnachweis.pdf" || !strings.Contains(strings.Join(inv.Texts, "|"), "Bestellung Nr. 4500012345") {
		t.Fatalf("invoice: %+v", inv)
	}
	if einvoice.Euro(inv.Net()) != "20.000,00 EUR" {
		t.Fatal(einvoice.Euro(inv.Net()))
	}
}

// The next number: after those issued here; the one set on Kunden, unless taken.
func TestNext(t *testing.T) {
	cfg := testConfig(t)
	now := time.Now()
	if n, err := Next(cfg, State{}, now); err != nil || n != "0001" {
		t.Fatalf("none yet: %q %v", n, err)
	}
	st := State{Issued: []Issued{{Number: "0204"}}}
	if n, _ := Next(cfg, st, now); n != "0205" {
		t.Fatalf("after 0204: %q", n)
	}
	cfg.Company.NextInvoice = "0300"
	if n, _ := Next(cfg, st, now); n != "0300" {
		t.Fatalf("set: %q", n)
	}
	cfg.Company.NextInvoice = "0204"
	if _, err := Next(cfg, st, now); err == nil {
		t.Fatal("a number taken accepted")
	}
}

// Issuing makes the invoice, kept here with its number, the draft gone; the ways not reached —
// no mail server, no DATEV login here — stay open to be sent again, nothing done twice.
func TestIssueKeepsWhatFailedForLater(t *testing.T) {
	cfg := testConfig(t)
	draft(t, cfg)
	is, err := Issue(cfg, "")
	if is.Number != "0001" || err == nil {
		t.Fatalf("issued: %+v %v", is, err)
	}
	if is.Mailed || is.Datev {
		t.Fatalf("sent without a server: %+v", is)
	}
	pdf, rerr := os.ReadFile(is.File)
	if rerr != nil || filepath.Base(is.File) != "11_2026_Rechnung_0001.pdf" {
		t.Fatalf("kept: %s %v", is.File, rerr)
	}
	if x, err := einvoice.XMLFromPDF(pdf); err != nil || !strings.Contains(string(x), "<ram:ID>0001</ram:ID>") {
		t.Fatalf("its XRechnung: %v", err)
	}
	st, _ := Load(cfg)
	if st.Draft != nil || len(st.Issued) != 1 || st.Issued[0].Error == "" {
		t.Fatalf("state: %+v", st)
	}
	if _, err := Issue(cfg, ""); err == nil {
		t.Fatal("issued again without a draft")
	}
}

// The mail to the customer: by default sevDesk's, word for word — the order number in the
// subject only with one, the signature from the company; as set, its placeholders filled.
func TestInvoiceMail(t *testing.T) {
	cfg := &config.Config{}
	cfg.Company = config.CompanyConfig{Name: "Muster Consulting GmbH", Contact: "Max Mustermann", Street: "Musterweg 1", Zip: "12345", City: "Musterstadt",
		Phone: "+49 30 1234567", Mobile: "+49 170 1234567", Email: "max@example.com", Register: "Amtsgericht Musterstadt, HRB 12345", VATID: "DE123456789", Managers: "Max Mustermann"}
	is := Issued{Number: "0204", Month: "2026-11", Client: "Acme GmbH", Gross: 2380000}
	c := config.Client{Name: "Acme GmbH", OrderRef: "4500012345"}
	if got := mailSubject(cfg, c, is); got != "Rechnung Nr. 0204 von Muster Consulting GmbH zur Bestellung Nr. 4500012345" {
		t.Errorf("subject: %q", got)
	}
	if got := mailSubject(cfg, config.Client{Name: "Acme GmbH"}, is); got != "Rechnung Nr. 0204 von Muster Consulting GmbH" {
		t.Errorf("subject without an order: %q", got)
	}
	want := "Sehr geehrte Damen und Herren,\n\nIm Anhang befindet sich eine PDF-Datei meiner Rechnung sowie des Zeitnachweises. Bei Überweisung geben Sie bitte die Rechnungsnummer an. Vielen Dank.\n\n" +
		"—\nGruß / Kind regards\nMax Mustermann\n\nTelefon: +49 30 1234567\nMobil: +49 170 1234567\nE-Mail: max@example.com\n\nAnschrift:\nMuster Consulting GmbH\nMusterweg 1, 12345 Musterstadt\n\n" +
		"Registergericht: Amtsgericht Musterstadt, HRB 12345\nUSt-IdNr.: DE123456789\nGeschäftsführer: Max Mustermann"
	if got := mailText(cfg, c, is); got != want {
		t.Errorf("text:\n%q\nwant:\n%q", got, want)
	}
	cfg.Company.MailPhone = "+49 30 7654321"
	if got := mailText(cfg, c, is); !strings.Contains(got, "Telefon: +49 30 7654321\nMobil:") {
		t.Errorf("the signature's own phone: %q", got)
	}
	cfg.InvoiceMail.Subject, cfg.InvoiceMail.Text = "{Kunde}: Rechnung {Nr}", "Hallo {Kunde}, {Betrag} für {Monat}."
	if got := mailSubject(cfg, c, is); got != "Acme GmbH: Rechnung 0204" {
		t.Errorf("own subject: %q", got)
	}
	if got := mailText(cfg, c, is); got != "Hallo Acme GmbH, 23.800,00 EUR für November 2026." {
		t.Errorf("own text: %q", got)
	}
	// A part in brackets: with its placeholder set, kept; empty, left out.
	cfg.InvoiceMail.Subject = "Rechnung {Nr}[, Bestellung {Bestellung}]"
	if got := mailSubject(cfg, c, is); got != "Rechnung 0204, Bestellung 4500012345" {
		t.Errorf("with the part: %q", got)
	}
	if got := mailSubject(cfg, config.Client{Name: "Acme GmbH"}, is); got != "Rechnung 0204" {
		t.Errorf("without the part: %q", got)
	}
}

// What the invoice says of the work comes from the Harvest settings with Harvest, from the
// client's project with Zeiterfassung — never the other's.
func TestClientInvoiceFields(t *testing.T) {
	cfg := &config.Config{
		TravelExpense: config.TravelExpenseConfig{Clients: []config.Client{{ID: "1", Name: "Acme GmbH"}}},
		Projects:      []config.Project{{ID: "p1", Client: "1", Item: "Beratung", ArticleNo: "0102", Rate: 250, OrderRef: "4500012345"}},
	}
	cfg.HarvestInvoice.ClientID = "1"
	cfg.HarvestInvoice.Item, cfg.HarvestInvoice.Rate = "Architektur", 180
	c, err := Client(cfg, "Acme GmbH")
	if err != nil {
		t.Fatal(err)
	}
	if c.Rate != 180 || c.Item != "Architektur" || c.ArticleNo != "" {
		t.Errorf("from Harvest: %+v", c)
	}
	cfg.HarvestInvoice.Source = "timesheet"
	if c, _ = Client(cfg, "Acme GmbH"); c.Rate != 250 || c.Item != "Beratung" || c.ArticleNo != "0102" || c.OrderRef != "4500012345" {
		t.Errorf("from Zeiterfassung: %+v", c)
	}
}
