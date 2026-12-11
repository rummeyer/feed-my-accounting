package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
)

// A closing's file is only one the ledger lists, and only from a storage set up: else 404, as
// plain text for the tab it opens in.
func TestClosingFile(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(conf, []byte("mail:\n  to: a@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ledger.LedgerOf(&config.Config{Dir: dir}).Record("Strato", []email.Attachment{{Filename: "11_2026_Rechnung_Strato.pdf", Data: []byte("%PDF")}}); err != nil {
		t.Fatal(err)
	}
	s := &server{configPath: conf}
	for name, url := range map[string]string{
		"not listed":   "/api/closing/file?source=Strato&name=..%2F..%2Fconfig.yaml",
		"other source": "/api/closing/file?source=Amazon&name=11_2026_Rechnung_Strato.pdf",
		"no storage":   "/api/closing/file?source=Strato&name=11_2026_Rechnung_Strato.pdf",
	} {
		w := httptest.NewRecorder()
		s.closingFile(w, httptest.NewRequest(http.MethodGet, url, nil))
		if w.Code != http.StatusNotFound || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("%s: %d %s", name, w.Code, w.Header().Get("Content-Type"))
		}
	}
}
