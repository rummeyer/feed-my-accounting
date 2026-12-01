package closing

import (
	"testing"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
)

// The tax adviser's zip leaves out what was marked private, by its file or its name.
func TestZipLeavesOutPrivate(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	l := ledger.LedgerOf(cfg)
	private := email.Attachment{Filename: "11_2026_Rechnung_Anthropic_27112026.pdf", Data: []byte("%PDF private")}
	company := email.Attachment{Filename: "11_2026_Rechnung_Anthropic_12112026.pdf", Data: []byte("%PDF company")}
	if err := l.Record("Anthropic", []email.Attachment{private, company}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.SetPrivate("Anthropic", ledger.HashOf(private.Data), true); err != nil {
		t.Fatal(err)
	}
	inStorage := []email.Attachment{
		{Filename: "renamed.pdf", Data: private.Data},                      // the same file, another name
		{Filename: private.Filename, Data: []byte("%PDF downloaded anew")}, // the same name, another file
		company,
	}
	kept := leaveOutPrivate(cfg, inStorage)
	if len(kept) != 1 || kept[0].Filename != company.Filename {
		t.Errorf("kept %v", kept)
	}
}
