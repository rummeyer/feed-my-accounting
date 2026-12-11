package vodafone

import (
	"fmt"
	"testing"
	"time"

	"feed-my-accounting/internal/email"
)

// books is a ledger of the names sent.
type books map[string]bool

func (b books) Sent(_ string, a email.Attachment) (string, bool, error) {
	if b[a.Key] {
		return "sent on 10.12.2026 07:31 already", true, nil
	}
	return "", false, nil
}
func (b books) Done(v string, a email.Attachment) (string, bool) {
	how, ok, _ := b.Sent(v, a)
	return how, ok
}
func (books) Record(string, []email.Attachment) error { return nil }

// What of a month is in the books, by contract; both, and a run would not log in.
func TestInBooks(t *testing.T) {
	dec := time.Date(2026, 12, 11, 9, 0, 0, 0, time.Local)
	b := books{"12_2026_Rechnung_Vodafone_Kabel.pdf": true, "11_2026_Rechnung_Vodafone_Mobilfunk.pdf": true}
	got := InBooks(b, dec)
	if len(got) != 1 || got["Kabel"] == "" {
		t.Errorf("InBooks = %v, want Kabel only", got)
	}
	if AllInBooks(b, dec) {
		t.Error("AllInBooks with Mobilfunk missing")
	}
	b["12_2026_Rechnung_Vodafone_Mobilfunk.pdf"] = true
	if !AllInBooks(b, dec) {
		t.Error("not AllInBooks with both in")
	}
	if InBooks(nil, dec)["Kabel"] != "" {
		t.Error("no ledger: something in the books")
	}
}

// Both of this month's in the books: Collect is done before a browser is started — nothing to
// fetch, no login.
func TestCollectNothingMissingNoLogin(t *testing.T) {
	now := time.Now()
	b := books{}
	for _, c := range []string{"Mobilfunk", "Kabel"} {
		b[fmt.Sprintf("%02d_%d_Rechnung_Vodafone_%s.pdf", now.Month(), now.Year(), c)] = true
	}
	got, err := Collect(Config{Mail: email.MailConfig{Ledger: b}})
	if err != nil || got != nil {
		t.Errorf("Collect = %v, %v; want nothing, no error", got, err)
	}
}
