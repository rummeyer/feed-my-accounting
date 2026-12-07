package ledger

import (
	"testing"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
)

func TestFiledByHandIsNotSent(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	l := LedgerOf(cfg)
	f := &FiledLedger{Ledger: l, months: map[string][]email.Attachment{"2026-11": {
		{Filename: "11_2026_Rechnung_Amazon_22112026.pdf", Data: []byte("amazon pdf")},
		{Filename: "11_2026_Rechnung_Apple_MX1 (1).pdf", Data: []byte("apple, as Mail printed it")},
		{Filename: "11_2026_Rechnung_Vodafone_Kabel.pdf", Data: []byte("vodafone")},
	}}}
	sent := func(source, name, data string) bool {
		_, ok, err := f.Sent(source, email.Attachment{Filename: name, Data: []byte(data)})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	// The same file, under any name: filed.
	if !sent("Amazon", "11_2026_Rechnung_Amazon_22112026_2.pdf", "amazon pdf") {
		t.Error("Amazon's invoice, downloaded by hand: filed")
	}
	// Amazon by name only: another order of the day.
	if sent("Amazon", "11_2026_Rechnung_Amazon_22112026.pdf", "another order") {
		t.Error("Amazon by name is not enough")
	}
	// Apple and Vodafone by name, their files made anew.
	if !sent("Apple", "11_2026_Rechnung_Apple_MX1.pdf", "apple, rendered here") || !sent("Vodafone", "11_2026_Rechnung_Vodafone_Kabel.pdf", "downloaded anew") {
		t.Error("Apple and Vodafone go by name")
	}
	// Noted in the ledger as filed: the closing shows it.
	d, _ := l.Data()
	if len(d.Docs) != 3 || d.Docs[0].Filed != "11_2026_Rechnung_Amazon_22112026.pdf" {
		t.Errorf("noted as filed: %+v", d.Docs)
	}
	// Taken out to go again: past the storage.
	if _, err := l.Forget("Amazon", d.Docs[0].Hash); err != nil {
		t.Fatal(err)
	}
	if sent("Amazon", "11_2026_Rechnung_Amazon_22112026_2.pdf", "amazon pdf") {
		t.Error("taken out, it goes again, filed or not")
	}
	// Sent again: no longer waiting to.
	_ = l.Record("Amazon", []email.Attachment{{Filename: "11_2026_Rechnung_Amazon_22112026_2.pdf", Data: []byte("amazon pdf")}})
	if d, _ := l.Data(); len(d.Again) != 0 {
		t.Errorf("sent, out of Again: %+v", d.Again)
	}
}

func TestSameName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"11_2026_Rechnung_Apple_MX1.pdf", "11_2026_Rechnung_Apple_MX1.pdf", true},
		{"11_2026_Rechnung_Apple_MX1 (1).pdf", "11_2026_Rechnung_Apple_MX1.pdf", true},
		{"11_2026_Rechnung_Amazon_17112026-2.pdf", "11_2026_Rechnung_Amazon_17112026_2.pdf", true},
		{"11_2026_Rechnung_Apple_MX2.pdf", "11_2026_Rechnung_Apple_MX1.pdf", false},
	} {
		if got := sameName(c.a, c.b); got != c.same {
			t.Errorf("%s ~ %s: %v", c.a, c.b, got)
		}
	}
}

// The travel expenses, made anew each run, filed by hand under their name: done with — what a run
// on its own leaves alone; another month's not.
func TestTravelFiledByHandIsDone(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	f := &FiledLedger{Ledger: LedgerOf(cfg), months: map[string][]email.Attachment{"2026-12": {
		{Filename: "12_2026_Reisekosten_Verpflegungsmehraufwand.pdf", Data: []byte("uploaded by hand")},
	}, "2027-01": nil}}
	if how, done := f.Done("Reisekosten", email.Attachment{Filename: "12_2026_Reisekosten_Verpflegungsmehraufwand.pdf", Key: "12_2026_Reisekosten_Verpflegungsmehraufwand.pdf", Data: []byte("made anew")}); !done || how == "" {
		t.Error("filed by hand: not done")
	}
	if _, done := f.Done("Reisekosten", email.Attachment{Filename: "01_2027_Reisekosten_Verpflegungsmehraufwand.pdf", Data: []byte("january, made anew")}); done {
		t.Error("another month: done")
	}
}

// A storage not to be read stops nothing: the ledger alone keeps what went from going twice.
func TestStorageDownStillSends(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	f := &FiledLedger{Ledger: LedgerOf(cfg), Archive: config.ArchiveConfig{}} // no remote: not to be read
	a := email.Attachment{Filename: "12_2026_Rechnung_Apple_MX9.pdf", Data: []byte("apple")}
	if _, sent, err := f.Sent("Apple", a); err != nil || sent {
		t.Fatalf("storage down: sent %v, err %v — want on, not sent before", sent, err)
	}
	if err := f.Record("Apple", []email.Attachment{a}); err != nil {
		t.Fatal(err)
	}
	if _, sent, err := f.Sent("Apple", a); err != nil || !sent {
		t.Errorf("mailed once: not again, storage down or not (sent %v, err %v)", sent, err)
	}
}
