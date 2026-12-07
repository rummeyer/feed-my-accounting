package jobs

import (
	"testing"

	"feed-my-accounting/internal/config"
)

// With DATEV, sevDesk's invoice copies from the mailbox are of no use; with sevDesk, all as it was.
func TestJobsByProvider(t *testing.T) {
	cfg := &config.Config{}
	if Hidden(cfg, "invoice-mails") {
		t.Error("sevDesk: changed")
	}
	cfg.Accounting.Provider = config.ProviderDatevMail
	if !Hidden(cfg, "invoice-mails") || Hidden(cfg, "harvest-invoice") || Hidden(cfg, "apple-invoice") {
		t.Error("DATEV: hidden wrong")
	}
}
