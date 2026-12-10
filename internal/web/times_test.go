package web

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

// timesServer has a client with a project, its bookings from the time tracking.
func timesServer(t *testing.T) *server {
	s := testServer(t, false, true)
	raw, _ := os.ReadFile(s.configPath)
	os.WriteFile(s.configPath, append(raw, []byte(`travel-expense:
    clients:
        - id: "1"
          name: Acme GmbH
projects:
    - id: p1
      code: "0042"
      name: Plattform
      client: "1"
      tasks: [Analyse]
      rate: 250
      budget: 100
harvest-invoice:
    clientId: "1"
    source: timesheet
`)...), 0o600)
	return s
}

// Booking, changing, deleting; a week locked takes nothing; the project's figures add up.
func TestTimesAPI(t *testing.T) {
	s := timesServer(t)
	w := call(s, "POST", "/api/times", home, `{"date":"2026-12-07","start":"8","end":"1230","project":"p1","task":"Analyse","notes":"Kick-off"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	var e struct {
		ID    string `json:"id"`
		Start string `json:"start"`
		End   string `json:"end"`
	}
	json.Unmarshal(w.Body.Bytes(), &e)
	if e.ID == "" || e.Start != "08:00" || e.End != "12:30" {
		t.Fatalf("added %s", w.Body)
	}
	if w := call(s, "POST", "/api/times", home, `{"date":"2026-12-07","start":"13:00","end":"12:00","project":"p1","task":"Analyse"}`); w.Code < 400 {
		t.Errorf("end before start taken: %s", w.Body)
	}
	if w := call(s, "POST", "/api/times", home, `{"date":"2026-12-07","start":"13:00","end":"14:00","project":"nope","task":"Analyse"}`); w.Code < 400 {
		t.Errorf("unknown project taken: %s", w.Body)
	}
	if w := call(s, "PUT", "/api/times/"+e.ID, home, `{"date":"2026-12-07","start":"08:00","end":"12:00","project":"p1","task":"Analyse"}`); w.Code != http.StatusOK {
		t.Errorf("edit: %d %s", w.Code, w.Body)
	}
	w = call(s, "GET", "/api/times?week=2026-W50", home, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"08:00"`) {
		t.Errorf("week: %s", w.Body)
	}
	if w := call(s, "POST", "/api/times/lock", home, `{"week":"2026-W50","locked":true}`); w.Code != http.StatusOK {
		t.Fatalf("lock: %s", w.Body)
	}
	if w := call(s, "POST", "/api/times", home, `{"date":"2026-12-08","start":"8","end":"9","project":"p1","task":"Analyse"}`); w.Code < 400 {
		t.Error("locked week took a booking")
	}
	if w := call(s, "DELETE", "/api/times/"+e.ID, home, ""); w.Code < 400 {
		t.Error("locked week let a booking go")
	}
	// Opening the page on a locked week shows the next one not locked.
	call(s, "POST", "/api/times/lock", home, `{"week":"2026-W51","locked":true}`)
	if w := call(s, "GET", "/api/times?day=2026-12-09&open=1", home, ""); !strings.Contains(w.Body.String(), `"week":"2026-W52"`) {
		t.Errorf("open on a locked week: %s", w.Body)
	}
	if w := call(s, "GET", "/api/times?day=2026-12-09", home, ""); !strings.Contains(w.Body.String(), `"week":"2026-W50"`) {
		t.Errorf("a locked week asked for: %s", w.Body)
	}
	call(s, "POST", "/api/times/lock", home, `{"week":"2026-W51","locked":false}`)
	call(s, "POST", "/api/times/lock", home, `{"week":"2026-W50","locked":false}`)

	w = call(s, "GET", "/api/projects/p1?range=all", home, "")
	var r struct {
		Hours      float64 `json:"hours"`
		Budget     float64 `json:"budget"`
		Uninvoiced float64 `json:"uninvoiced"`
		Weeks      []any   `json:"weeks"`
	}
	json.Unmarshal(w.Body.Bytes(), &r)
	if w.Code != http.StatusOK || r.Hours != 4 || r.Budget != 100 || r.Uninvoiced != 1000 || len(r.Weeks) == 0 {
		t.Errorf("project: %d %s", w.Code, w.Body)
	}
	// A project with bookings is not removed with the settings.
	w = call(s, "GET", "/api/settings", home, "")
	var st struct{ Config map[string]any }
	json.Unmarshal(w.Body.Bytes(), &st)
	st.Config["Projects"] = []any{}
	body, _ := json.Marshal(st.Config)
	if w := call(s, "PUT", "/api/settings", home, string(body)); w.Code < 400 {
		t.Error("project with bookings removed")
	}
	if w := call(s, "DELETE", "/api/times/"+e.ID, home, ""); w.Code != http.StatusOK {
		t.Errorf("delete: %d %s", w.Code, w.Body)
	}
}
