package archive

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/paperless"
)

// fakePaperless is Paperless's API as far as the upload uses it.
type fakePaperless struct {
	mu        sync.Mutex
	tags      map[string]int
	corrs     map[string]int
	documents []map[string][]string
	auth      []string
}

func (f *fakePaperless) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	kinds := map[string]map[string]int{"/api/tags/": f.tags, "/api/correspondents/": f.corrs}
	if have, ok := kinds[r.URL.Path]; ok {
		if r.Method == http.MethodGet {
			results := []map[string]any{}
			for name, id := range have {
				if strings.EqualFold(name, r.URL.Query().Get("name__iexact")) {
					results = append(results, map[string]any{"id": id, "name": name})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"results": results})
			return
		}
		var in struct{ Name string }
		json.NewDecoder(r.Body).Decode(&in)
		have[in.Name] = 100 + len(have)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"id": have[in.Name]})
		return
	}
	if r.URL.Path == "/api/documents/post_document/" && r.Method == http.MethodPost {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		doc := map[string][]string{}
		for k, v := range r.MultipartForm.Value {
			doc[k] = v
		}
		doc["file"] = []string{r.MultipartForm.File["document"][0].Filename}
		f.documents = append(f.documents, doc)
		json.NewEncoder(w).Encode("task-id")
		return
	}
	http.NotFound(w, r)
}

func waiting(t *testing.T, dir string) int {
	t.Helper()
	metas, _ := filepath.Glob(filepath.Join(dir, paperless.PaperlessQueue, "*.json"))
	pdfs, _ := filepath.Glob(filepath.Join(dir, paperless.PaperlessQueue, "*.pdf"))
	if len(metas) != len(pdfs) {
		t.Fatalf("%d meta files beside %d PDFs", len(metas), len(pdfs))
	}
	return len(metas)
}

func TestPaperlessWaitsWhileOff(t *testing.T) {
	// An address nothing listens on: the NAS off.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	off := "http://" + l.Addr().String()
	l.Close()
	dir := t.TempDir()
	cfg := &config.Config{Dir: dir, Paperless: config.PaperlessConfig{Enabled: true, URL: off, Token: "secret", Tags: []string{"Firma"}}}
	mail := BelegeMail(cfg)
	if mail.Archive == nil {
		t.Fatal("no hook for Paperless")
	}
	if err := mail.Archive("Amazon", []email.Attachment{{Filename: "11_2026_Rechnung_Amazon_17112026.pdf", Data: []byte("%PDF a")}}); err != nil {
		t.Fatalf("Paperless off failed the run: %v", err)
	}
	if n := waiting(t, dir); n != 1 {
		t.Fatalf("%d waiting, want 1", n)
	}

	// Back on: it goes up.
	fake := &fakePaperless{tags: map[string]int{"Firma": 1}, corrs: map[string]int{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg.Paperless.URL = srv.URL
	paperless.FlushPaperless(cfg)
	if n := waiting(t, dir); n != 0 || len(fake.documents) != 1 {
		t.Fatalf("%d waiting, %d uploaded", n, len(fake.documents))
	}
}

func TestPaperlessOffNoQueue(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{Dir: dir}
	if mail := BelegeMail(cfg); mail.Archive != nil {
		t.Fatal("a hook with neither rclone nor Paperless on")
	}
	if _, err := os.Stat(filepath.Join(dir, paperless.PaperlessQueue)); !os.IsNotExist(err) {
		t.Fatal("queue made")
	}
}
