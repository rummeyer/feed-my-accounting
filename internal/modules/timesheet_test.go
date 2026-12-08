package modules

import (
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/timesheet"
)

func TestTimesheetEntries(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{Dir: dir}
	cfg.Staff.Names, cfg.Staff.Current = []string{"Max"}, "Max"
	cfg.TravelExpense.Clients = []config.Client{{ID: "1", Name: "Acme GmbH"}, {ID: "2", Name: "Globex"}}
	cfg.Projects = []config.Project{{ID: "a", Code: "0042", Name: "Migration", Client: "1"}, {ID: "b", Name: "Other", Client: "2"}}
	cfg.HarvestInvoice.ClientID, cfg.HarvestInvoice.Source = "1", config.SourceTimesheet
	s := timesheet.Of(dir)
	for _, e := range []timesheet.Entry{
		{Date: "2026-11-02", Start: "8", End: "9:30", Project: "a", Task: "Analyse", Person: "Max"},
		{Date: "2026-11-02", Start: "10", End: "12", Project: "b", Person: "Max"},
		{Date: "2026-12-01", Start: "8", End: "9", Project: "a", Person: "Max"},
	} {
		if _, err := s.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	got, err := timesheetEntries(cfg)(from, from.AddDate(0, 1, -1))
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if e := got[0]; e.Client != "Acme GmbH" || e.Code != "0042" || e.Hours != 1.5 || e.Started != "8:00" || e.Ended != "9:30" || e.Billed {
		t.Errorf("%+v", e)
	}
	if err := MarkInvoiced(cfg, from, "0204"); err != nil {
		t.Fatal(err)
	}
	if got, _ := timesheetEntries(cfg)(from, from.AddDate(0, 1, -1)); !got[0].Billed {
		t.Error("not marked invoiced")
	}
}

// sevDesk's draft from Harvest: the client's name, and from the invoice details the item, the
// article and the order number as its reference; the client in Harvest if named otherwise.
// No bookings read from the time tracking.
func TestHarvestConfigFromInvoiceDetails(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir()}
	cfg.TravelExpense.Clients = []config.Client{{ID: "1", Name: "Acme GmbH"}}
	cfg.Projects = []config.Project{{ID: "p1", Client: "1", Item: "Projekt", ArticleNo: "9999", OrderRef: "111"}}
	h := &cfg.HarvestInvoice
	h.ClientID, h.Item, h.ArticleNo, h.OrderRef = "1", "Beratung", "0102", "4500012345"
	h.Harvest.Client = "ACME"
	skip := true
	h.SkipExisting = &skip // as ReadConfig defaults it
	hc := HarvestConfig(cfg)
	if hc.SevDesk.ClientName != "Acme GmbH" || hc.SevDesk.ProductName != "Beratung" || hc.SevDesk.ProductNum != "0102" ||
		hc.SevDesk.ReferenceNum != "4500012345" || hc.Harvest.Client != "ACME" || hc.Entries != nil {
		t.Errorf("%+v %+v entries %v", hc.SevDesk, hc.Harvest, hc.Entries != nil)
	}
	h.Source = "timesheet"
	if hc := HarvestConfig(cfg); hc.SevDesk.ProductNum != "9999" || hc.SevDesk.ReferenceNum != "111" || hc.Entries == nil {
		t.Errorf("from the time tracking: %+v", hc.SevDesk)
	}
}
