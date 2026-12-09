package travelexpense

import (
	"strings"
	"testing"
	"time"

	"feed-my-accounting/internal/email"
)

// doneLedger has every receipt done with.
type doneLedger struct{ recorded int }

func (l *doneLedger) Sent(string, email.Attachment) (string, bool, error) {
	return "sent on 11.11.2026 15:17 already", true, nil
}
func (l *doneLedger) Done(string, email.Attachment) (string, bool) {
	return "sent on 11.11.2026 15:17 already", true
}
func (l *doneLedger) Record(string, []email.Attachment) error { l.recorded++; return nil }

// A month's travel expenses sent before: a run on its own leaves them alone; asked again — a
// correction from the page — they go.
func TestSendLeavesDoneAlone(t *testing.T) {
	r := &Result{Meals: &Document{Filename: "12_2026_Reisekosten_Verpflegungsmehraufwand.pdf", Data: []byte("%PDF")}}
	// Port 1: nothing listens — trying to send fails.
	cfg := Config{Mail: email.MailConfig{SMTPHost: "127.0.0.1", SMTPPort: 1, Ledger: &doneLedger{}}}
	if err := Send(cfg, 2026, 12, r, false); err != nil {
		t.Errorf("on its own: tried to send: %v", err)
	}
	if err := Send(cfg, 2026, 12, r, true); err == nil {
		t.Error("asked again: not sent")
	}
}

// Each PDF made goes with what it says: its kind, number, day and total — filed so with
// sevDesk's API, not read.
func TestGenerateKnown(t *testing.T) {
	cfg := Config{Employee: "Max Mustermann", Clients: []Client{{ID: "1", Name: "Muster GmbH", From: "Musterstadt", To: "Beispielstadt",
		Reason: "Projekt", Distance: 30, Country: "DE", Province: "BW"}}}
	r, err := Generate(cfg, 2026, 11)
	if err != nil {
		t.Fatal(err)
	}
	var got []email.Attachment
	cfg.Mail = email.MailConfig{Deliver: func(_ string, a email.Attachment) error { got = append(got, a); return nil }}
	if err := Send(cfg, 2026, 11, r, false); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d sent", len(got))
	}
	totals := map[string]float64{email.KindMileage: r.MileageEUR, email.KindMeals: r.MealsEUR}
	for _, a := range got {
		k := a.Known
		if k == nil || k.Supplier != "Max Mustermann" || k.Gross != totals[k.Kind] || k.Gross <= 0 || k.Date.Month() != time.November || k.Date.Year() != 2026 {
			t.Fatalf("%s: %+v", a.Filename, k)
		}
		if !strings.HasPrefix(k.Number, "RK-2026-11-") {
			t.Errorf("%s: number %s", a.Filename, k.Number)
		}
	}
}
