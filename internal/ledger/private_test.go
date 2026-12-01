package ledger

import (
	"errors"
	"testing"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
)

// A receipt paid privately stays in the ledger: never sent again, not taken out to go again.
func TestPrivateReceiptNeverGoesAgain(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	l := LedgerOf(cfg)
	receipt := email.Attachment{Filename: "11_2026_Rechnung_Anthropic_27112026.pdf", Data: []byte("%PDF private"), Key: "<mail@example>/Receipt-1.pdf"}
	if err := l.Record("Anthropic", []email.Attachment{receipt}); err != nil {
		t.Fatal(err)
	}
	id := HashOf(receipt.Data)
	doc, ok, err := l.SetPrivate("Anthropic", id, true)
	if err != nil || !ok || !doc.Private {
		t.Fatalf("marked: %v %v %v", doc, ok, err)
	}
	// Fetched from the mail anew, by its key or its file: still kept out.
	if why, sent, _ := l.Sent("Anthropic", email.Attachment{Filename: "other.pdf", Data: []byte("%PDF rendered anew"), Key: receipt.Key}); !sent || why != "marked private — not booked" {
		t.Errorf("by key: %q %v", why, sent)
	}
	if _, sent, _ := l.Sent("Anthropic", receipt); !sent {
		t.Error("by file: it would go again")
	}
	// The (×) is refused while marked.
	if found, err := l.Forget("Anthropic", id); found || !errors.Is(err, ErrPrivate) {
		t.Errorf("forget a private receipt: %v %v", found, err)
	}
	// Filed by hand in the storage as well: noted once, as private still.
	if err := l.RecordFiled("Anthropic", receipt, receipt.Filename); err != nil {
		t.Fatal(err)
	}
	d, _ := l.Data()
	if len(d.Docs) != 1 || !d.Docs[0].Private {
		t.Errorf("ledger: %+v", d.Docs)
	}
	// The mark taken off: the company's again, and the (×) works.
	if _, ok, _ := l.SetPrivate("Anthropic", id, false); !ok {
		t.Fatal("unmark")
	}
	if found, err := l.Forget("Anthropic", id); !found || err != nil {
		t.Errorf("forget after unmarking: %v %v", found, err)
	}
	if _, ok, _ := l.SetPrivate("Anthropic", "nope", true); ok {
		t.Error("an unknown receipt marked")
	}
}
