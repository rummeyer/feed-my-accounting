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
	cfg.TravelExpense.Clients = []config.Client{{ID: "1", Name: "Acme GmbH", Harvest: "ACME", Street: "Hauptstraße 5", Zip: "54321", City: "Beispielstadt",
		Email: "rechnung@acme.example", VATID: "DE987654321", OrderRef: "4500012345", ArticleNo: "0102", Item: "Beratung",
		ItemText: "Software-Architektur\nAbrechnung in Stunden gemäß Zeitnachweis", Rate: 150, PaymentDays: 30}}
	return cfg
}

func draft(t *testing.T, cfg *config.Config) *Draft {
	os.MkdirAll(folder(cfg), 0o700)
	wl := filepath.Join(folder(cfg), "draft_WorkLog.pdf")
	os.WriteFile(wl, []byte("%PDF-1.4 work log"), 0o600)
	d := &Draft{Month: "2026-11", Client: "Acme GmbH", Hours: 154, From: time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local),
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
	if inv.Gross() != 2748900 || inv.Due.Format("02.01.2006") != "01.01.2027" || inv.BuyerRef != "4500012345" || len(inv.Attachments) != 1 ||
		inv.Attachments[0].Name != "0204_Zeitnachweis.pdf" || !strings.Contains(strings.Join(inv.Texts, "|"), "Bestellung Nr. 4500012345") {
		t.Fatalf("invoice: %+v", inv)
	}
	if einvoice.Euro(inv.Net()) != "23.100,00 EUR" {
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

// The mail to the customer: as set, its placeholders filled; empty, the default — the work log
// named in it.
func TestInvoiceMail(t *testing.T) {
	cfg := &config.Config{}
	cfg.Company.Name, cfg.Company.Contact = "Muster Consulting GmbH", "Max Mustermann"
	is := Issued{Number: "0204", Month: "2026-11", Client: "Acme GmbH", Gross: 2748900}
	c := config.Client{Name: "Acme GmbH"}
	if got := mailSubject(cfg, c, is); got != "Rechnung 0204 – Muster Consulting GmbH" {
		t.Errorf("subject: %q", got)
	}
	text := mailText(cfg, c, is)
	for _, want := range []string{"Rechnung 0204 für November 2026 über 27.489,00 EUR", "Zeitnachweis", "Max Mustermann\nMuster Consulting GmbH"} {
		if !strings.Contains(text, want) {
			t.Errorf("text without %q: %q", want, text)
		}
	}
	cfg.InvoiceMail.Subject, cfg.InvoiceMail.Text = "{Kunde}: Rechnung {Nr}", "Hallo {Kunde}, {Betrag} für {Monat}."
	if got := mailSubject(cfg, c, is); got != "Acme GmbH: Rechnung 0204" {
		t.Errorf("own subject: %q", got)
	}
	if got := mailText(cfg, c, is); got != "Hallo Acme GmbH, 27.489,00 EUR für November 2026." {
		t.Errorf("own text: %q", got)
	}
}
