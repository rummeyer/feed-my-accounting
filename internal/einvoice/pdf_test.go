package einvoice

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The invoice issued is a PDF with its XRechnung inside, read back as it was put in; a draft
// has none — it is no invoice.
func TestPDFCarriesItsXRechnung(t *testing.T) {
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local)
	inv := sample()
	pdf, err := PDF(inv, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("no PDF")
	}
	x, err := XMLFromPDF(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(x, CII(inv)) {
		t.Fatal("the XRechnung read back differs")
	}
	if !bytes.Contains(pdf, []byte("pdfaid:part>3<")) || !bytes.Contains(pdf, []byte("XRECHNUNG")) {
		t.Fatal("no PDF/A-3 / Factur-X metadata")
	}
	// For the validators in CI — KoSIT's for the XRechnung, veraPDF for PDF/A-3 — and to look at.
	if dir := os.Getenv("EINVOICE_SAMPLE"); dir != "" {
		os.WriteFile(filepath.Join(dir, "sample.pdf"), pdf, 0o644)
		os.WriteFile(filepath.Join(dir, XMLName), x, 0o644)
	}
	inv.Number = ""
	draft, err := PDF(inv, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := XMLFromPDF(draft); err == nil {
		t.Fatal("a draft carries an XRechnung")
	}
}
