package travelexpense

import (
	"testing"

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
