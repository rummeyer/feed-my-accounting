package naming

import (
	"slices"
	"testing"
)

// The defaults name as always.
func TestDefaults(t *testing.T) {
	Use(Templates{})
	for got, want := range map[string]string{
		Receipt(11, 2026, "Amazon", "17112026"):     "11_2026_Rechnung_Amazon_17112026.pdf",
		Travel(11, 2026, "Verpflegungsmehraufwand"): "11_2026_Reisekosten_Verpflegungsmehraufwand.pdf",
		Invoice(11, 2026, "0203"):                   "11_2026_Rechnung_0203.pdf",
		WorkLog(11, 2026, "0203"):                   "11_2026_Rechnung_0203_Zeitnachweis.pdf",
		WorkLog(11, 2026, ""):                       "11_2026_Rechnung_Zeitnachweis.pdf",
	} {
		if got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	if n, ok := InvoiceNumber("11_2026_Rechnung_0203.pdf"); !ok || n != "0203" {
		t.Errorf("invoice number: %q %v", n, ok)
	}
	for _, name := range []string{"11_2026_Rechnung_0203_WorkLog.pdf", "11_2026_Rechnung_Apple_MX1.pdf", "11_2026_Rechnung_Amazon_17112026.pdf"} {
		if _, ok := InvoiceNumber(name); ok {
			t.Errorf("%s is no invoice", name)
		}
	}
	for _, name := range []string{"11_2026_Rechnung_0203_Zeitnachweis.pdf", "11_2026_Rechnung_0203_WorkLog.pdf"} {
		if n, ok := WorkLogNumber(name); !ok || n != "0203" {
			t.Errorf("%s: work log number %q %v", name, n, ok)
		}
	}
	if src, nr, ok := ReceiptParts("11_2026_Rechnung_Amazon_17112026_2.pdf"); !ok || src != "Amazon" || nr != "17112026" {
		t.Errorf("receipt parts: %q %q %v", src, nr, ok)
	}
	if !slices.Equal(MonthGlobs(11, 2026), []string{"11_2026_*", "11_2026_Rechnung_*", "11_2026_Reisekosten_*"}) {
		t.Errorf("globs: %v", MonthGlobs(11, 2026))
	}
}

// Templates of one's own: named by them, read by them — and the former names still read.
func TestOwnTemplates(t *testing.T) {
	own := Templates{
		Receipt: "{YYYY}-{MM} Beleg {Quelle} {Nr}",
		Travel:  "{YYYY}-{MM} Reisekosten {Art}",
		Invoice: "RE-{Nr} {YYYY}-{MM}",
		WorkLog: "RE-{Nr} {YYYY}-{MM} Zeitnachweis",
	}
	if err := own.Check(); err != nil {
		t.Fatal(err)
	}
	Use(own)
	defer Use(Templates{})
	if got := Receipt(11, 2026, "Apple", "MX1"); got != "2026-11 Beleg Apple MX1.pdf" {
		t.Errorf("receipt: %s", got)
	}
	if got := Invoice(12, 2026, "0204"); got != "RE-0204 2026-12.pdf" {
		t.Errorf("invoice: %s", got)
	}
	if n, ok := InvoiceNumber("RE-0204 2026-12.pdf"); !ok || n != "0204" {
		t.Errorf("own invoice's number: %q", n)
	}
	if n, ok := InvoiceNumber("11_2026_Rechnung_0203.pdf"); !ok || n != "0203" {
		t.Errorf("a former invoice's number: %q", n)
	}
	for name, want := range map[string]string{"2026-11 Beleg Apple MX1.pdf": "11/2026", "RE-0204 2026-12 Zeitnachweis.pdf": "12/2026", "10_2026_Rechnung_Strato_03102026.pdf": "10/2026"} {
		mm, yyyy, ok := Month(name)
		if !ok || mm+"/"+yyyy != want {
			t.Errorf("%s: month %s/%s", name, mm, yyyy)
		}
	}
	if !slices.Contains(MonthGlobs(11, 2026), "2026-11 Beleg *") {
		t.Errorf("globs: %v", MonthGlobs(11, 2026))
	}
}

// What a template must have, and must not.
func TestCheck(t *testing.T) {
	for _, bad := range []Templates{
		{Receipt: "{YYYY}_Rechnung_{Quelle}_{Nr}"},                 // no month
		{Invoice: "{MM}_{YYYY}_Rechnung"},                          // no number
		{Travel: "{MM}_{YYYY}_{Art}/x"},                            // a folder
		{Invoice: "{MM}_{YYYY}_{Nr}.pdf"},                          // .pdf
		{Travel: "{MM}_{YYYY}_{Art}_{Nr}"},                         // no number here
		{Invoice: "{MM}_{YYYY}_{Nr}", WorkLog: "{MM}_{YYYY}_{Nr}"}, // alike
	} {
		if bad.Check() == nil {
			t.Errorf("%+v: passed", bad)
		}
	}
	if err := (Templates{}).Check(); err != nil {
		t.Errorf("defaults: %v", err)
	}
	// One that does not pass: the defaults used instead.
	Use(Templates{Invoice: "{Nr}"})
	if got := Invoice(11, 2026, "0203"); got != "11_2026_Rechnung_0203.pdf" {
		t.Errorf("bad template used: %s", got)
	}
	Use(Templates{})
}
