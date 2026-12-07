package jobs

import (
	"testing"

	"feed-my-accounting/internal/config"
)

// With DATEV, sevDesk's invoice copies from the mailbox are of no use, and the invoice's run makes
// the draft written here; with sevDesk, all as it was.
func TestJobsByProvider(t *testing.T) {
	cfg := &config.Config{}
	if Hidden(cfg, "invoice-mails") || Title(cfg, "harvest-invoice") != ScheduledJobs["harvest-invoice"].Title {
		t.Error("sevDesk: changed")
	}
	cfg.Accounting.Provider = config.ProviderDatevMail
	if !Hidden(cfg, "invoice-mails") || Hidden(cfg, "harvest-invoice") || Hidden(cfg, "apple-invoice") {
		t.Error("DATEV: hidden wrong")
	}
	if Title(cfg, "harvest-invoice") == ScheduledJobs["harvest-invoice"].Title {
		t.Error("DATEV: the invoice's run not named a draft")
	}
}
