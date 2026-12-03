package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/modules"
)

// The senders proposed as found last — those taken on as a rule or ignored since left out.
func TestProposals(t *testing.T) {
	s := testServer(t, false, true)
	if w := call(s, "GET", "/api/proposals", home, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"proposals":[]`) {
		t.Errorf("none found yet: %d %s", w.Code, w.Body)
	}
	found := modules.Proposed{At: time.Now(), Proposals: []mailreceipts.Proposal{
		{Domain: "hetzner.example", Name: "Hetzner"}, {Domain: "taken.example", Name: "Taken"}, {Domain: "ignored.example", Name: "Ignored"},
	}}
	data, _ := json.Marshal(found)
	os.WriteFile(filepath.Join(filepath.Dir(s.configPath), modules.ProposalsFile), data, 0o600)
	cfg, _ := os.ReadFile(s.configPath)
	cfg = append(cfg, []byte("mail-receipts:\n    rules:\n        - name: Taken\n          from: taken.example\n    ignored:\n        - ignored.example\n")...)
	os.WriteFile(s.configPath, cfg, 0o600)
	w := call(s, "GET", "/api/proposals", home, "")
	var out struct {
		Proposals []mailreceipts.Proposal `json:"proposals"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Proposals) != 1 || out.Proposals[0].Domain != "hetzner.example" {
		t.Errorf("open: %s", w.Body)
	}
}
