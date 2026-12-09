package invoices

import (
	"bytes"
	"context"
	"testing"
	"time"

	"feed-my-accounting/internal/email"
	mailreceipts "feed-my-accounting/internal/mailreceipts"

	"github.com/go-pdf/fpdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// combinedPDF is an invoice as sevDesk sends it since 0203: the invoice's page, its work log's
// pages behind it, and the e-invoice's xrechnung.xml attached.
func combinedPDF(t *testing.T, pages ...string) []byte {
	t.Helper()
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetFont("Helvetica", "", 14)
	pdf.SetAttachments([]fpdf.Attachment{{Content: []byte("<Invoice/>"), Filename: "xrechnung.xml"}})
	for _, text := range pages {
		pdf.AddPage()
		pdf.Cell(0, 10, text)
	}
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// pdfFacts are a PDF's page count and its attachments' names.
func pdfFacts(t *testing.T, data []byte) (int, []string) {
	t.Helper()
	n, err := api.PageCount(context.Background(), bytes.NewReader(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	aa, err := api.Attachments(context.Background(), bytes.NewReader(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range aa {
		names = append(names, a.FileName)
	}
	return n, names
}

func TestSplitWorkLog(t *testing.T) {
	data := combinedPDF(t, "Rechnung Nr. 0205", "Zeitnachweis 12/2026", "Kunde Projekt Stunden")
	invoice, workLog, month, ok := splitWorkLog(data)
	if !ok || month != "12_2026" {
		t.Fatalf("ok %v, month %q", ok, month)
	}
	if n, att := pdfFacts(t, invoice); n != 1 || len(att) != 1 || att[0] != "xrechnung.xml" {
		t.Errorf("invoice: %d pages, attachments %v; want 1 and xrechnung.xml", n, att)
	}
	if n, _ := pdfFacts(t, workLog); n != 2 {
		t.Errorf("work log: %d pages, want 2", n)
	}
	// An invoice alone, or one of two pages without a work log: as it is.
	for _, pages := range [][]string{{"Rechnung Nr. 0202"}, {"Rechnung Nr. 0206", "Seite 2: Zahlungsbedingungen"}} {
		if _, _, _, ok := splitWorkLog(combinedPDF(t, pages...)); ok {
			t.Errorf("%v taken apart", pages)
		}
	}
	if _, _, _, ok := splitWorkLog([]byte("%PDF not one")); ok {
		t.Error("no PDF taken apart")
	}
}

// The copy with one PDF, invoice and work log in it: stored as two, as they came before, named by
// the work log's month — sent on 2 January for December.
func TestInvoicesInTakesTheWorkLogApart(t *testing.T) {
	rule := mailreceipts.Rule{Name: "Acme GmbH", From: "sevdesk.de", Subject: "Kopie von Rechnung"}
	msg := email.Message{MessageID: "c", Subject: "Kopie von Rechnung Nr. 0205", Date: time.Date(2027, 1, 2, 9, 0, 0, 0, time.Local),
		Attachments: []email.Attachment{{Filename: "0205.pdf", Data: combinedPDF(t, "Rechnung Nr. 0205", "Zeitnachweis 12/2026", "Kunde")}}}
	got := invoicesIn(rule, []email.Message{msg})
	if len(got) != 2 || got[0].File.Filename != "12_2026_Rechnung_0205_Zeitnachweis.pdf" || !got[0].WorkLog ||
		got[1].File.Filename != "12_2026_Rechnung_0205.pdf" || got[1].WorkLog {
		t.Fatalf("got %+v", got)
	}
	if n, _ := pdfFacts(t, got[1].File.Data); n != 1 {
		t.Errorf("the invoice stored has %d pages, want 1", n)
	}
	// Taken apart anew on the next run, other bytes: Paperless knows them by the PDF they came from.
	again := invoicesIn(rule, []email.Message{msg})
	if got[1].Key == "" || again[1].Key != got[1].Key || again[0].Key != got[0].Key || got[0].Key == got[1].Key {
		t.Errorf("keys %q %q, then %q %q", got[0].Key, got[1].Key, again[0].Key, again[1].Key)
	}
	// The work log attached as well, as by hand: that one, once.
	msg.Attachments = append(msg.Attachments, email.Attachment{Filename: "12_2026_Rechnung_0205_WorkLog.pdf", Data: []byte("%PDF log")})
	got = invoicesIn(rule, []email.Message{msg})
	if len(got) != 2 || string(got[1].File.Data) != "%PDF log" {
		t.Errorf("with the work log attached: %d files", len(got))
	}
}

// Invoice and work log as two files, the work log under a name of any kind — attached by hand on
// sending: known by its first page, numbered by the mail's one invoice, its month its own.
func TestInvoicesInWorkLogOfItsOwn(t *testing.T) {
	rule := mailreceipts.Rule{Name: "Acme GmbH", From: "sevdesk.de", Subject: "Kopie von Rechnung"}
	msg := email.Message{MessageID: "d", Subject: "Kopie von Rechnung Nr. 0206", Date: time.Date(2027, 2, 1, 9, 0, 0, 0, time.Local),
		Attachments: []email.Attachment{
			{Filename: "Leistungsnachweis Januar.pdf", Data: combinedPDF(t, "Zeitnachweis 01/2027", "Seite 2")},
			{Filename: "0206.pdf", Data: combinedPDF(t, "Rechnung Nr. 0206")},
		}}
	got := invoicesIn(rule, []email.Message{msg})
	if len(got) != 2 || got[0].File.Filename != "01_2027_Rechnung_0206_Zeitnachweis.pdf" || !got[0].WorkLog ||
		got[1].File.Filename != "01_2027_Rechnung_0206.pdf" || got[1].WorkLog {
		t.Fatalf("got %+v", got)
	}
	// Two invoices in the mail: which the work log goes with is not known — it is left out.
	msg.Attachments = append(msg.Attachments, email.Attachment{Filename: "0207.pdf", Data: combinedPDF(t, "Rechnung Nr. 0207")})
	for _, inv := range invoicesIn(rule, []email.Message{msg}) {
		if inv.WorkLog {
			t.Errorf("a work log taken with two invoices: %s", inv.File.Filename)
		}
	}
}
