package mailreceipts

import (
	"testing"
	"time"

	"feed-my-accounting/internal/email"
)

// Senders of PDFs over two months and more, not known yet, are proposed — as a rule with their
// name and domain, the invoice word all their subjects share; known ones never.
func TestPropose(t *testing.T) {
	month := func(m int) time.Time { return time.Date(2026, time.Month(m), 10, 9, 0, 0, 0, time.Local) }
	mails := []email.SenderMail{
		// Hetzner: three months, every subject "Rechnung" — proposed.
		{Host: "mail.hetzner.example", Name: "Hetzner Online GmbH", Subject: "Ihre Rechnung 1", Date: month(9), PDF: "R1.pdf"},
		{Host: "hetzner.example", Name: "Hetzner Online GmbH", Subject: "Ihre Rechnung 2", Date: month(10), PDF: "R2.pdf"},
		{Host: "hetzner.example", Name: "Hetzner Online GmbH", Subject: "Ihre Rechnung 3", Date: month(11), PDF: "R3.pdf"},
		// Once only: no rhythm.
		{Host: "once.example", Name: "Once", Subject: "Invoice", Date: month(11), PDF: "x.pdf"},
		// Two in one month: still once.
		{Host: "twice.example", Name: "Twice", Subject: "Invoice", Date: month(11), PDF: "a.pdf"},
		{Host: "twice.example", Name: "Twice", Subject: "Invoice", Date: month(11).Add(time.Hour), PDF: "b.pdf"},
		// Known: a rule, built in, ignored, one's own.
		{Host: "strato.example", Subject: "Rechnung", Date: month(9), PDF: "s.pdf"},
		{Host: "strato.example", Subject: "Rechnung", Date: month(10), PDF: "s.pdf"},
		{Host: "email.apple.com", Subject: "Receipt", Date: month(9), PDF: "a.pdf"},
		{Host: "email.apple.com", Subject: "Receipt", Date: month(10), PDF: "a.pdf"},
		{Host: "news.ignored.example", Subject: "Flyer", Date: month(9), PDF: "f.pdf"},
		{Host: "ignored.example", Subject: "Flyer", Date: month(10), PDF: "f.pdf"},
		{Host: "firma.example", Subject: "Scan", Date: month(9), PDF: "scan.pdf"},
		{Host: "firma.example", Subject: "Scan", Date: month(10), PDF: "scan.pdf"},
		// Mixed subjects: no shared word.
		{Host: "shop.example", Name: "Shop", Subject: "Ihre Bestellung", Date: month(8), PDF: "o.pdf"},
		{Host: "shop.example", Name: "Shop", Subject: "Ihre Rechnung", Date: month(11), PDF: "r.pdf"},
	}
	rules := []Rule{{Name: "Strato", From: "strato.example", Off: true}}
	got := Propose(mails, rules, []string{"ignored.example"}, []string{"firma.example"})
	if len(got) != 2 {
		t.Fatalf("proposed: %+v", got)
	}
	h := got[0] // the newest first: Hetzner's November, Shop's November too — Hetzner's later? both 10 Nov
	if h.Domain != "hetzner.example" {
		h = got[1]
	}
	if h.Name != "Hetzner Online GmbH" || h.Count != 3 || len(h.Months) != 3 || h.Months[0] != "2026-11" || h.Rule.Name != "Hetzner Online" || h.Rule.From != "hetzner.example" || h.Rule.Subject != "Rechnung" {
		t.Errorf("hetzner: %+v", h)
	}
	for _, p := range got {
		if p.Domain == "shop.example" && p.Rule.Subject != "" {
			t.Errorf("shop: a shared word %q", p.Rule.Subject)
		}
	}
	if !Known("hetzner.example", []Rule{{Name: "Hetzner", From: "hetzner.example"}}, nil, nil) {
		t.Error("taken on: still proposed")
	}
}

func TestBaseDomain(t *testing.T) {
	for host, want := range map[string]string{"mail.hetzner.example": "hetzner.example", "example.com": "example.com", "billing.shop.co.uk": "shop.co.uk"} {
		if got := baseDomain(host); got != want {
			t.Errorf("%s: %s", host, got)
		}
	}
}
