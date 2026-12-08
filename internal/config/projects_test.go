package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestClientFieldsMoveToProject(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	_ = os.WriteFile(p, []byte(`travel-expense:
  clients:
    - id: "1"
      name: Acme GmbH
      item: Beratung
      articleNo: "0102"
      itemText: Architektur
      orderRef: "4500012345"
      rate: 250
harvest-invoice:
  clientId: "1"
`), 0o600)
	cfg, err := ReadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Projects) != 1 || cfg.Projects[0].Client != "1" || cfg.Projects[0].Rate != 250 || cfg.TravelExpense.Clients[0].Item != "" {
		t.Fatalf("%+v %+v", cfg.Projects, cfg.TravelExpense.Clients[0])
	}
	c, ok := cfg.InvoiceClient()
	if !ok || c.Item != "Beratung" || c.ArticleNo != "0102" || c.ItemText != "Architektur" || c.OrderRef != "4500012345" || c.Rate != 250 {
		t.Errorf("invoice client %+v", c)
	}
	// From Harvest the invoice keeps them in its own settings, taken from the project once.
	if h := cfg.HarvestInvoice; h.Item != "Beratung" || h.Rate != 250 || h.OrderRef != "4500012345" {
		t.Errorf("harvest fields %+v", h)
	}
	// From Zeiterfassung, an archived project is passed over for the next.
	cfg.HarvestInvoice.Source = "timesheet"
	cfg.Projects[0].Archived = true
	cfg.Projects = append(cfg.Projects, Project{ID: "p2", Name: "Neu", Client: "1", Item: "Workshop", Rate: 180})
	if c, _ := cfg.InvoiceClient(); c.Item != "Workshop" || c.Rate != 180 {
		t.Errorf("after archiving %+v", c)
	}
}

func TestTaskList(t *testing.T) {
	cfg := &Config{Tasks: []string{"Analyse"}, Projects: []Project{{Tasks: []string{"Analyse", " Tests "}}, {Tasks: []string{"Workshop"}}}}
	taskList(cfg)
	if want := []string{"Analyse", "Tests", "Workshop"}; !slices.Equal(cfg.Tasks, want) {
		t.Errorf("%v", cfg.Tasks)
	}
}
