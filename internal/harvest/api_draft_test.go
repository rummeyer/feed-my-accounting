package harvest

import (
	"testing"
	"time"

	"feed-my-accounting/internal/pdfdoc"
)

// fakeDrafter is sevDesk's API: an invoice there or not, the drafts made counted.
type fakeDrafter struct {
	there *APIInvoice
	made  int
}

func (f *fakeDrafter) Find(*ReportData) (*APIInvoice, error) { return f.there, nil }
func (f *fakeDrafter) Create(SevDeskConfig, *ReportData) (*APIInvoice, error) {
	f.made++
	return &APIInvoice{Number: "0205", Draft: true}, nil
}

func TestRunAPI(t *testing.T) {
	report := &ReportData{TotalHours: 80, PeriodFrom: time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local), PeriodTo: time.Date(2027, 1, 31, 0, 0, 0, 0, time.Local), ClientName: "Acme GmbH"}
	log := &pdfdoc.Document{Filename: WorkLogName(report.PeriodFrom, ""), Data: []byte("%PDF")}

	api := &fakeDrafter{}
	doc, created, err := runAPI(Config{SkipExisting: true, API: api}, report, log)
	if err != nil || !created || api.made != 1 || doc.Filename != WorkLogName(report.PeriodFrom, "0205") {
		t.Errorf("new: %v %v %d %s", err, created, api.made, doc.Filename)
	}
	// One there already, a draft or not: none made, the work log named after it.
	api = &fakeDrafter{there: &APIInvoice{Number: "0204"}}
	doc, created, err = runAPI(Config{SkipExisting: true, API: api}, report, log)
	if err != nil || created || api.made != 0 || doc.Filename != WorkLogName(report.PeriodFrom, "0204") {
		t.Errorf("there: %v %v %d %s", err, created, api.made, doc.Filename)
	}
}

// A line per project from Harvest, with what its budget has room for; one project: no lines.
func TestProjectPositions(t *testing.T) {
	entries := []Entry{{ProjectID: 7, Project: "Portal", Hours: 10}, {ProjectID: 8, Project: "App", Hours: 5}, {ProjectID: 7, Project: "Portal", Hours: 2}}
	budgets := []Budget{{ProjectID: 8, By: "project", Budget: 20, Spent: 18}} // spent with the month's 5 h: room for them all
	article := func(e Entry) string {
		if e.ProjectID == 8 {
			return "0103"
		}
		return ""
	}
	got := projectPositions(entries, budgets, article)
	if len(got) != 2 || got[0].Project != "Portal" || got[0].Hours != 12 || got[0].ArticleNo != "" ||
		got[1].Project != "App" || got[1].Hours != 5 || got[1].ArticleNo != "0103" {
		t.Errorf("%+v", got)
	}
	budgets[0].Spent = 23 // 3 h beyond: 2 of the 5 billable
	if got := projectPositions(entries, budgets, article); got[1].Hours != 2 {
		t.Errorf("beyond the budget billed: %+v", got)
	}
	if got := projectPositions(entries[:1], nil, nil); got != nil {
		t.Errorf("one project: %+v", got)
	}
}
