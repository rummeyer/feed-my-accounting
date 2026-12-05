package email

import (
	"errors"
	"testing"
)

// recorded is a ledger that only notes what was recorded, nothing sent before.
type recorded struct{ names []string }

func (r *recorded) Sent(string, Attachment) (string, bool, error) { return "", false, nil }
func (r *recorded) Done(string, Attachment) (string, bool)        { return "", false }
func (r *recorded) Record(_ string, files []Attachment) error {
	for _, f := range files {
		r.names = append(r.names, f.Filename)
	}
	return nil
}

// With DATEV chosen, the receipts are uploaded one by one and no mail goes out (no SMTP server
// is set — a mail would fail). One failing leaves the others recorded; it alone goes again.
func TestDeliverInsteadOfMail(t *testing.T) {
	led := &recorded{}
	var archived []string
	var got []string
	cfg := MailConfig{
		Ledger: led,
		Deliver: func(vendor string, a Attachment) error {
			if a.Filename == "b.pdf" {
				return errors.New("DATEV: 503")
			}
			got = append(got, vendor+"/"+a.Filename)
			return nil
		},
		Archive: func(vendor string, files []Attachment) error {
			for _, f := range files {
				archived = append(archived, f.Filename)
			}
			return nil
		},
	}
	err := SendPDFs(cfg, "Amazon", []Attachment{{Filename: "a.pdf", Data: []byte("a")}, {Filename: "b.pdf", Data: []byte("b")}, {Filename: "c.pdf", Data: []byte("c")}})
	if err == nil {
		t.Fatal("b failing: no error")
	}
	if len(got) != 2 || got[0] != "Amazon/a.pdf" || got[1] != "Amazon/c.pdf" {
		t.Fatalf("uploaded: %v", got)
	}
	if len(led.names) != 2 || led.names[0] != "a.pdf" || led.names[1] != "c.pdf" {
		t.Fatalf("recorded: %v", led.names)
	}
	if len(archived) != 2 {
		t.Fatalf("archived: %v", archived)
	}
}
