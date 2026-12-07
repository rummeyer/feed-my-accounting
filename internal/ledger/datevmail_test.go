package ledger

import (
	"testing"

	"feed-my-accounting/internal/config"
)

// DATEV by mail: the receipts mailed to the client's address for invoices received, the copy to
// me if ticked; no upload.
func TestDatevByMail(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	cfg.Accounting.Autobox, cfg.Accounting.ReceiptsCopy = "autobox@sevdesk.email", true
	cfg.Company.Email = "max@example.com"
	cfg.Accounting.Provider = config.ProviderDatevMail
	cfg.Accounting.DatevMail.Incoming = "eingang@example.datev.de"
	m := LedgerMail(cfg)
	if m.To != "eingang@example.datev.de" || m.CC != "max@example.com" || m.Deliver != nil {
		t.Errorf("to %q, cc %q, deliver %v", m.To, m.CC, m.Deliver != nil)
	}
	if !cfg.UsesDatev() || !cfg.InvoicesOff() || !cfg.DatevByMail() {
		t.Error("DATEV by mail: DATEV, sevDesk's invoices off")
	}
	cfg.Accounting.Provider = ""
	if m := LedgerMail(cfg); m.To != "autobox@sevdesk.email" || cfg.UsesDatev() {
		t.Errorf("sevDesk: to %q", m.To)
	}
}
