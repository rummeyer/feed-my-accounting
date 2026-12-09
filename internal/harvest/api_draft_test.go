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

func (f *fakeDrafter) Find(string, time.Time, time.Time) (*APIInvoice, error) { return f.there, nil }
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
