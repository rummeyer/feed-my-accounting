package sevdesk

import (
	"testing"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
)

// A receipt not read whose sender has an account is mailed and noted for the warning; one whose
// sender has none is only mailed.
func TestUnreadNoted(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	cfg.Accounting.Provider = config.ProviderSevdeskAPI
	cfg.Accounting.Sevdesk.Token = "made-up"
	cfg.Accounting.Sevdesk.VodafoneMobile = "6805"
	mailed := 0
	deliver := Deliverer(cfg, func(string, email.Attachment) error { mailed++; return nil })
	for _, c := range []struct{ vendor, name string }{
		{"Vodafone", "12_2026_Rechnung_Vodafone_Mobilfunk.pdf"},
		{"Hotel", "12_2026_Rechnung_Hotel.pdf"},
	} {
		if err := deliver(c.vendor, email.Attachment{Filename: c.name, Data: []byte("not a PDF")}); err != nil {
			t.Fatal(err)
		}
	}
	if mailed != 2 {
		t.Errorf("%d mailed, want 2", mailed)
	}
	list := Unreads(cfg)
	if len(list) != 1 || list[0].Source != "Vodafone" || list[0].Name != "12_2026_Rechnung_Vodafone_Mobilfunk.pdf" {
		t.Fatalf("unread %+v, want Vodafone's alone", list)
	}
	DismissUnread(cfg, "12_2026_Rechnung_Vodafone_mobilfunk.pdf")
	if list := Unreads(cfg); len(list) != 0 {
		t.Errorf("still there after dismissing: %+v", list)
	}
}
