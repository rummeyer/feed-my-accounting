package paperless

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/ledger"
)

// Marked private: out of the Paperless queue, and deleted there once it answers.
func TestPrivateLeavesPaperless(t *testing.T) {
	var mu sync.Mutex
	var deleted []string
	up := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !up {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/documents/":
			if r.URL.Query().Get("original_filename__iexact") == "11_2026_Rechnung_Anthropic_27112026.pdf" {
				_, _ = w.Write([]byte(`{"results":[{"id":42}]}`))
			} else {
				_, _ = w.Write([]byte(`{"results":[]}`))
			}
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/documents/"):
			deleted = append(deleted, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	cfg := &config.Config{Dir: dir, Paperless: config.PaperlessConfig{Enabled: true, URL: srv.URL, Token: "secret"}}

	// Still waiting in the queue: taken out.
	data := []byte("%PDF private")
	if err := QueueForPaperless(dir, "Anthropic", []email.Attachment{{Filename: "11_2026_Rechnung_Anthropic_27112026.pdf", Data: data}}); err != nil {
		t.Fatal(err)
	}
	if !DropFromPaperless(dir, ledger.HashOf(data)) {
		t.Fatal("not taken out of the queue")
	}
	if n := waiting(t, dir); n != 0 {
		t.Fatalf("%d still waiting", n)
	}

	// Uploaded before: deleted once Paperless answers, the list kept until then.
	if err := QueuePaperlessDelete(dir, "11_2026_Rechnung_Anthropic_27112026.pdf"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	up = false
	mu.Unlock()
	FlushPaperless(cfg)
	queue := filepath.Join(dir, PaperlessQueue)
	if got := paperlessDeletions(queue); len(got) != 1 {
		t.Fatalf("deletion lost while Paperless was off: %v", got)
	}
	mu.Lock()
	up = true
	mu.Unlock()
	FlushPaperless(cfg)
	if len(deleted) != 1 || deleted[0] != "/api/documents/42/" {
		t.Errorf("deleted %v", deleted)
	}
	if _, err := os.Stat(filepath.Join(queue, paperlessDelete)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the list should be gone once done: %v", err)
	}
}
