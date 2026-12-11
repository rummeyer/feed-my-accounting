package modules

import (
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/timesheet"
)

// A month with two clients, and two projects at the first: one invoice per client and order number,
// the projects under the same order number lines of one; each its own bookings.
func TestInvoiceGroups(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{Dir: dir}
	cfg.Staff.Names, cfg.Staff.Current = []string{"Max", "Erika"}, "Max"
	cfg.TravelExpense.Clients = []config.Client{{ID: "1", Name: "Acme GmbH", OrderRef: "4500000001"}, {ID: "2", Name: "Globex"}}
	cfg.Projects = []config.Project{
		{ID: "a", Name: "Portal", Client: "1", ArticleNo: "0102"},
		{ID: "b", Name: "App", Client: "1", ArticleNo: "0103"},
		{ID: "c", Name: "Audit", Client: "1", OrderRef: "4500000777"},
		{ID: "d", Name: "Beratung", Client: "2", ArticleNo: "0200"},
	}
	cfg.HarvestInvoice.ClientID, cfg.HarvestInvoice.Source = "1", config.SourceTimesheet
	skip := true
	cfg.HarvestInvoice.SkipExisting = &skip // as ReadConfig defaults it
	s := timesheet.Of(dir)
	for _, e := range []timesheet.Entry{
		{Date: "2026-11-02", Start: "8", End: "12", Project: "d", Person: "Max"},
		{Date: "2026-11-03", Start: "8", End: "10", Project: "a", Person: "Max"},
		{Date: "2026-11-03", Start: "10", End: "11:30", Project: "b", Person: "Max"},
		{Date: "2026-11-04", Start: "8", End: "9", Project: "a", Person: "Max"},
		{Date: "2026-11-05", Start: "8", End: "9", Project: "c", Person: "Max"},
		{Date: "2026-11-05", Start: "9", End: "17", Project: "a", Person: "Erika"}, // not hers to invoice
	} {
		if _, err := s.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	groups, err := invoiceGroups(cfg, from, from.AddDate(0, 1, -1), false)
	if err != nil || len(groups) != 3 {
		t.Fatalf("%d groups, %v", len(groups), err)
	}
	// Acme's first, as on Kunden, by order number; then Globex.
	acme, audit, globex := groups[0], groups[1], groups[2]
	if acme.Client.ID != "1" || acme.Ref != "4500000001" || len(acme.Projects) != 2 || acme.Hours["a"] != 3 || acme.Hours["b"] != 1.5 || len(acme.Entries) != 3 || !acme.Shared {
		t.Errorf("Acme: %+v", acme)
	}
	if audit.Ref != "4500000777" || len(audit.Projects) != 1 || !audit.Shared || audit.key() != "1-4500000777" {
		t.Errorf("Audit: %+v", audit)
	}
	if globex.Client.ID != "2" || globex.Ref != "" || globex.Shared || globex.key() != "2" {
		t.Errorf("Globex: %+v", globex)
	}

	hc := harvestConfigOf(cfg, acme, from)
	if hc.SevDesk.ClientName != "Acme GmbH" || hc.SevDesk.ReferenceNum != "4500000001" || !hc.Shared || hc.SevDesk.ProductNum != "0102" {
		t.Errorf("Acme's invoice: %+v", hc.SevDesk)
	}
	if len(hc.Positions) != 2 || hc.Positions[0].ArticleNo != "0102" || hc.Positions[0].Hours != 3 || hc.Positions[1].ArticleNo != "0103" || hc.Positions[1].Project != "App" {
		t.Errorf("lines %+v", hc.Positions)
	}
	if got, _ := hc.Entries(from, from); len(got) != 3 || got[0].Client != "Acme GmbH" {
		t.Errorf("entries %+v", got)
	}
	if hc := harvestConfigOf(cfg, globex, from); len(hc.Positions) != 0 || hc.SevDesk.ProductNum != "0200" || hc.Shared {
		t.Errorf("Globex's invoice: %+v %+v", hc.SevDesk, hc.Positions)
	}

	// sevDesk's pages: an invoice per project.
	if groups, _ := invoiceGroups(cfg, from, from.AddDate(0, 1, -1), true); len(groups) != 4 {
		t.Errorf("per project: %d", len(groups))
	}

	// Manuelle Eingabe: Acme's App project, its article and the client's order number; shared.
	m, err := ManualConfig(cfg, "1", "b")
	if err != nil || m.SevDesk.ClientName != "Acme GmbH" || m.SevDesk.ProductNum != "0103" || m.SevDesk.ReferenceNum != "4500000001" || !m.Shared {
		t.Errorf("manual: %+v %v %v", m.SevDesk, m.Shared, err)
	}
	if m, err := ManualConfig(cfg, "2", ""); err != nil || m.SevDesk.ClientName != "Globex" || m.SevDesk.ProductNum != "0200" || m.Shared {
		t.Errorf("manual Globex: %+v %v", m.SevDesk, err)
	}
	if _, err := ManualConfig(cfg, "2", "a"); err == nil {
		t.Error("another client's project taken")
	}
}
