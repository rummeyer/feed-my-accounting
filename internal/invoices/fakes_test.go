package invoices

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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
