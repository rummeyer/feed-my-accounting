package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"feed-my-accounting/email"
)

// A receipt paid privately stays in the ledger: never sent again, not taken out to go again.
func TestPrivateReceiptNeverGoesAgain(t *testing.T) {
	cfg := &Config{dir: t.TempDir()}
	l := ledgerOf(cfg)
	receipt := email.Attachment{Filename: "11_2026_Rechnung_Anthropic_27112026.pdf", Data: []byte("%PDF private"), Key: "<mail@example>/Receipt-1.pdf"}
	if err := l.Record("Anthropic", []email.Attachment{receipt}); err != nil {
		t.Fatal(err)
	}
	id := hashOf(receipt.Data)
	doc, ok, err := l.SetPrivate("Anthropic", id, true)
	if err != nil || !ok || !doc.Private {
		t.Fatalf("marked: %v %v %v", doc, ok, err)
	}
	// Fetched from the mail anew, by its key or its file: still kept out.
	if why, sent, _ := l.Sent("Anthropic", email.Attachment{Filename: "other.pdf", Data: []byte("%PDF rendered anew"), Key: receipt.Key}); !sent || why != "marked private — not booked" {
		t.Errorf("by key: %q %v", why, sent)
	}
	if _, sent, _ := l.Sent("Anthropic", receipt); !sent {
		t.Error("by file: it would go again")
	}
	// The (×) is refused while marked.
	if found, err := l.Forget("Anthropic", id); found || !errors.Is(err, errPrivate) {
		t.Errorf("forget a private receipt: %v %v", found, err)
	}
	// Filed by hand in the storage as well: noted once, as private still.
	if err := l.RecordFiled("Anthropic", receipt, receipt.Filename); err != nil {
		t.Fatal(err)
	}
	d, _ := l.Data()
	if len(d.Docs) != 1 || !d.Docs[0].Private {
		t.Errorf("ledger: %+v", d.Docs)
	}
	// The mark taken off: the company's again, and the (×) works.
	if _, ok, _ := l.SetPrivate("Anthropic", id, false); !ok {
		t.Fatal("unmark")
	}
	if found, err := l.Forget("Anthropic", id); !found || err != nil {
		t.Errorf("forget after unmarking: %v %v", found, err)
	}
	if _, ok, _ := l.SetPrivate("Anthropic", "nope", true); ok {
		t.Error("an unknown receipt marked")
	}
}

// The tax adviser's zip leaves out what was marked private, by its file or its name.
func TestZipLeavesOutPrivate(t *testing.T) {
	cfg := &Config{dir: t.TempDir()}
	l := ledgerOf(cfg)
	private := email.Attachment{Filename: "11_2026_Rechnung_Anthropic_27112026.pdf", Data: []byte("%PDF private")}
	company := email.Attachment{Filename: "11_2026_Rechnung_Anthropic_12112026.pdf", Data: []byte("%PDF company")}
	if err := l.Record("Anthropic", []email.Attachment{private, company}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.SetPrivate("Anthropic", hashOf(private.Data), true); err != nil {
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
	cfg := &Config{dir: dir, Paperless: PaperlessConfig{Enabled: true, URL: srv.URL, Token: "secret"}}

	// Still waiting in the queue: taken out.
	data := []byte("%PDF private")
	if err := queueForPaperless(dir, "Anthropic", []email.Attachment{{Filename: "11_2026_Rechnung_Anthropic_27112026.pdf", Data: data}}); err != nil {
		t.Fatal(err)
	}
	if !dropFromPaperless(dir, hashOf(data)) {
		t.Fatal("not taken out of the queue")
	}
	if n := waiting(t, dir); n != 0 {
		t.Fatalf("%d still waiting", n)
	}

	// Uploaded before: deleted once Paperless answers, the list kept until then.
	if err := queuePaperlessDelete(dir, "11_2026_Rechnung_Anthropic_27112026.pdf"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	up = false
	mu.Unlock()
	flushPaperless(cfg)
	queue := filepath.Join(dir, paperlessQueue)
	if got := paperlessDeletions(queue); len(got) != 1 {
		t.Fatalf("deletion lost while Paperless was off: %v", got)
	}
	mu.Lock()
	up = true
	mu.Unlock()
	flushPaperless(cfg)
	if len(deleted) != 1 || deleted[0] != "/api/documents/42/" {
		t.Errorf("deleted %v", deleted)
	}
	if _, err := os.Stat(filepath.Join(queue, paperlessDelete)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the list should be gone once done: %v", err)
	}
}
