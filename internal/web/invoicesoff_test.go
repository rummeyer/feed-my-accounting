package web

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// With DATEV chosen the customer invoices are off: every call of theirs refused, whatever it
// asks; with sevDesk they go on as before (here failing further on, for want of a token — not
// refused at the door).
func TestInvoicesOffWithDatev(t *testing.T) {
	s := testServer(t, false, true)
	raw, _ := os.ReadFile(s.configPath)
	os.WriteFile(s.configPath, append(raw, []byte("accounting:\n    provider: datev\n")...), 0o600)
	for _, path := range []string{"/api/harvest/run", "/api/harvest/worklog", "/api/harvest/draft", "/api/rechnungen/view", "/api/rechnungen/store"} {
		w := call(s, "POST", path, home, `{"month":"11/2026"}`)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "DATEV") {
			t.Errorf("%s with DATEV: %d %s", path, w.Code, w.Body)
		}
	}
	os.WriteFile(s.configPath, append(raw, []byte("accounting:\n    provider: sevdesk\n")...), 0o600)
	if w := call(s, "POST", "/api/harvest/run", home, `{"month":"11/2026"}`); w.Code == http.StatusConflict {
		t.Errorf("with sevDesk refused: %s", w.Body)
	}
}
