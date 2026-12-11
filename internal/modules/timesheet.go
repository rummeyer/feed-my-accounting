package modules

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/harvest"
	"feed-my-accounting/internal/timesheet"
)

// timesheetEntries are the bookings in Zeiterfassung for the invoice's client and the current employee
// from from to to, as Harvest's API would give them: the work log and the invoice made alike.
func timesheetEntries(cfg *config.Config) func(from, to time.Time) ([]harvest.Entry, error) {
	return func(from, to time.Time) ([]harvest.Entry, error) {
		own, err := invoiceBookings(cfg, from, to)
		if err != nil {
			return nil, err
		}
		return asHarvest(cfg, own), nil
	}
}

// asHarvest are bookings as Harvest's API would give them.
func asHarvest(cfg *config.Config, own []timesheet.Entry) []harvest.Entry {
	out := make([]harvest.Entry, 0, len(own))
	for _, e := range own {
		p, _ := cfg.ProjectByID(e.Project)
		client, _ := cfg.ClientByID(p.Client)
		out = append(out, harvest.Entry{
			Date: e.Day(), Started: strings.TrimPrefix(e.Start, "0"), Ended: strings.TrimPrefix(e.End, "0"),
			Client: client.Name, Project: p.Name, Code: p.Code, ProjectID: projectNumber(cfg, p.ID), Task: e.Task,
			Person: e.Person, Notes: e.Notes, Hours: e.Hours(), Billable: true, Billed: e.Billed != "",
		})
	}
	return out
}

// invoiceGroup is what one customer invoice of a month takes: a client's bookings of the projects
// under the same order number, a line per project.
type invoiceGroup struct {
	Client   config.Client // as on Kunden
	Ref      string        // the order number: the project's, else the client's
	Projects []config.Project
	Hours    map[string]float64 // by project
	Entries  []timesheet.Entry
	Shared   bool // the client has more than one invoice this month
}

// key is the group's in the ledger: its client and order number.
func (g invoiceGroup) key() string { return strings.Trim(g.Client.ID+"-"+g.Ref, "-") }

// invoiceGroups are the month's customer invoices from Zeiterfassung: the current employee's
// bookings, an invoice per client and order number. In the clients' order on Kunden, then by
// order number.
func invoiceGroups(cfg *config.Config, from, to time.Time) ([]invoiceGroup, error) {
	d, err := timesheet.Of(cfg.Dir).Data()
	if err != nil {
		return nil, err
	}
	all := d.Between(from, to, func(e timesheet.Entry) bool {
		_, ok := cfg.ProjectByID(e.Project)
		return ok && e.Person == cfg.Staff.Current
	})
	index := map[string]int{}
	var groups []invoiceGroup
	for _, e := range all {
		p, _ := cfg.ProjectByID(e.Project)
		cl, ok := cfg.ClientByID(p.Client)
		if !ok {
			harvest.Logf("Project %s has no client on Kunden: its bookings are on no invoice", p.Name)
			continue
		}
		ref := strings.TrimSpace(p.OrderRef)
		if ref == "" {
			ref = strings.TrimSpace(cl.OrderRef)
		}
		key := cl.ID + "|" + ref
		i, seen := index[key]
		if !seen {
			groups = append(groups, invoiceGroup{Client: cl, Ref: ref, Hours: map[string]float64{}})
			i = len(groups) - 1
			index[key] = i
		}
		g := &groups[i]
		if _, has := g.Hours[p.ID]; !has {
			g.Projects = append(g.Projects, p)
		}
		g.Hours[p.ID] += e.Hours()
		g.Entries = append(g.Entries, e)
	}
	place := map[string]int{}
	for i, c := range cfg.TravelExpense.Clients {
		place[strings.TrimSpace(c.ID)] = i
	}
	sort.SliceStable(groups, func(i, j int) bool {
		a, b := place[strings.TrimSpace(groups[i].Client.ID)], place[strings.TrimSpace(groups[j].Client.ID)]
		if a != b {
			return a < b
		}
		return groups[i].Ref < groups[j].Ref
	})
	count := map[string]int{}
	for _, g := range groups {
		count[g.Client.ID]++
	}
	for i := range groups {
		groups[i].Shared = count[groups[i].Client.ID] > 1
	}
	return groups, nil
}

// harvestGroup is what one customer invoice of a month takes from Harvest: a client's projects
// under the same order number.
type harvestGroup struct {
	Client   config.Client // as on Kunden, with the invoice details for the invoice client
	Harvest  string        // its name in Harvest
	Ref      string
	Projects map[int]config.Project // by Harvest's project ID; a project not on Kunden: empty
	Order    []int                  // the projects' IDs, in the order first booked
	Shared   bool
	// Settings says the client is not on Kunden but the invoice's of the settings — a config of
	// before, sevdesk.clientName only: its invoice as ever, of all its hours.
	Settings bool
}

// clientFields is the client with what its invoice says where not its projects': for the invoice
// client with the hours from Harvest the invoice details; else the client as on Kunden.
func clientFields(cfg *config.Config, cl config.Client) config.Client {
	if !cfg.FromTimesheet() && strings.TrimSpace(cl.ID) != "" && strings.TrimSpace(cl.ID) == strings.TrimSpace(cfg.HarvestInvoice.ClientID) {
		return cfg.WithInvoiceFields(cl)
	}
	return cl
}

// harvestGroups are the month's customer invoices from Harvest's API: the person's entries, an
// invoice per client and order number. A client in Harvest not on Kunden has none, logged — but
// the invoice client of the settings, which has its one.
func harvestGroups(cfg *config.Config, hc harvest.Config, from, to time.Time) ([]harvestGroup, error) {
	entries, err := harvest.APIEntries(hc.Harvest, "", hc.Harvest.Person, from, to)
	if err != nil {
		return nil, err
	}
	settingsClient := strings.TrimSpace(hc.Harvest.Client)
	if settingsClient == "" {
		settingsClient = strings.TrimSpace(hc.SevDesk.ClientName)
	}
	index := map[string]int{}
	var groups []harvestGroup
	skipped := map[string]bool{}
	for _, e := range entries {
		cl, ok := cfg.ClientByHarvestName(e.Client)
		if !ok {
			if settingsClient != "" && strings.EqualFold(strings.TrimSpace(e.Client), settingsClient) {
				if _, seen := index["settings"]; !seen {
					groups = append(groups, harvestGroup{Client: config.Client{Name: hc.SevDesk.ClientName}, Harvest: e.Client, Settings: true})
					index["settings"] = len(groups) - 1
				}
				continue
			}
			if !skipped[e.Client] {
				harvest.Logf("WARNING: %s in Harvest is not on Kunden: no invoice for its hours", e.Client)
				skipped[e.Client] = true
			}
			continue
		}
		base := clientFields(cfg, cl)
		p, _ := cfg.ProjectLike(cl.ID, e.Code, e.Project)
		ref := strings.TrimSpace(p.OrderRef)
		if ref == "" {
			ref = strings.TrimSpace(base.OrderRef)
		}
		key := cl.ID + "|" + ref
		i, seen := index[key]
		if !seen {
			groups = append(groups, harvestGroup{Client: base, Harvest: e.Client, Ref: ref, Projects: map[int]config.Project{}})
			i = len(groups) - 1
			index[key] = i
		}
		if _, has := groups[i].Projects[e.ProjectID]; !has {
			groups[i].Order = append(groups[i].Order, e.ProjectID)
		}
		groups[i].Projects[e.ProjectID] = p
	}
	count := map[string]int{}
	for _, g := range groups {
		count[g.Client.ID]++
	}
	for i := range groups {
		groups[i].Shared = !groups[i].Settings && count[groups[i].Client.ID] > 1
	}
	return groups, nil
}

// harvestConfigOfGroup is the invoice's configuration for a group from Harvest: its client, order
// number, its projects' entries only, a line per project.
func harvestConfigOfGroup(cfg *config.Config, g harvestGroup, month time.Time) harvest.Config {
	hc := HarvestConfig(cfg)
	hc.Month = month
	if g.Settings {
		hc.Harvest.Client = g.Harvest
		return hc
	}
	fields := g.Client
	for _, id := range g.Order {
		if p := g.Projects[id]; p.Item != "" || p.ArticleNo != "" || p.Rate != 0 {
			fields = config.WithProject(g.Client, p)
			break
		}
	}
	hc.Harvest.Client = g.Harvest
	hc.SevDesk.ClientName = g.Client.Name
	hc.SevDesk.ProductName = fields.Item
	hc.SevDesk.ProductNum = fields.ArticleNo
	hc.SevDesk.ReferenceNum = g.Ref
	hc.Shared = g.Shared
	hc.Filter = func(e harvest.Entry) bool { _, ok := g.Projects[e.ProjectID]; return ok }
	hc.PerProject = len(g.Projects) > 1
	hc.Article = func(e harvest.Entry) string {
		if p := g.Projects[e.ProjectID]; p.ID != "" {
			return config.WithProject(g.Client, p).ArticleNo
		}
		return ""
	}
	return hc
}

// harvestConfigOf is the invoice's configuration for a group: its client, order number and lines,
// the fields of its first project with them; its bookings only.
func harvestConfigOf(cfg *config.Config, g invoiceGroup, month time.Time) harvest.Config {
	hc := HarvestConfig(cfg)
	hc.Month = month
	fields := g.Client
	for _, p := range g.Projects {
		if p.Item != "" || p.ArticleNo != "" || p.Rate != 0 {
			fields = config.WithProject(g.Client, p)
			break
		}
	}
	hc.SevDesk.ClientName = g.Client.Name
	hc.SevDesk.ProductName = fields.Item
	hc.SevDesk.ProductNum = fields.ArticleNo
	hc.SevDesk.ReferenceNum = g.Ref
	hc.Shared = g.Shared
	if len(g.Projects) > 1 {
		for _, p := range g.Projects {
			hc.Positions = append(hc.Positions, harvest.Position{Project: p.Name, ArticleNo: config.WithProject(g.Client, p).ArticleNo, Hours: g.Hours[p.ID]})
		}
	}
	entries := asHarvest(cfg, g.Entries)
	hc.Entries = func(time.Time, time.Time) ([]harvest.Entry, error) { return entries, nil }
	return hc
}

// invoiceBookings are the bookings in Zeiterfassung of the invoice's client by the current employee,
// from from to to.
func invoiceBookings(cfg *config.Config, from, to time.Time) ([]timesheet.Entry, error) {
	d, err := timesheet.Of(cfg.Dir).Data()
	if err != nil {
		return nil, err
	}
	client := strings.TrimSpace(cfg.HarvestInvoice.ClientID)
	return d.Between(from, to, func(e timesheet.Entry) bool {
		p, ok := cfg.ProjectByID(e.Project)
		return ok && strings.TrimSpace(p.Client) == client && e.Person == cfg.Staff.Current
	}), nil
}

// projectNumber is a project's place in the list, from 1: Harvest's projects have a number.
func projectNumber(cfg *config.Config, id string) int {
	for i, p := range cfg.Projects {
		if p.ID == id {
			return i + 1
		}
	}
	return 0
}

// MarkInvoiced locks the month's bookings in Zeiterfassung that an invoice took, by what made it — the
// invoice's number, or the sevDesk draft. Nothing without Zeiten as the hours' source.
func MarkInvoiced(cfg *config.Config, month time.Time, what string) error {
	if !cfg.FromTimesheet() || cfg.Dir == "" {
		return nil
	}
	from := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.Local)
	own, err := invoiceBookings(cfg, from, from.AddDate(0, 1, -1))
	if err != nil {
		return err
	}
	ids := make(map[string]bool, len(own))
	for _, e := range own {
		ids[e.ID] = true
	}
	return timesheet.Of(cfg.Dir).MarkBilled(ids, what)
}

// ManualConfig is the invoice's configuration for Manuelle Eingabe: for the client by its ID on
// Kunden — empty: the invoice client — and a project of it, if one is chosen, whose article and
// order number it takes. The month's invoice found there already only by its order number when the
// client's projects have more than one.
func ManualConfig(cfg *config.Config, clientID, projectID string) (harvest.Config, error) {
	hc := HarvestConfig(cfg)
	if strings.TrimSpace(clientID) == "" {
		return hc, nil
	}
	cl, ok := cfg.ClientByID(clientID)
	if !ok {
		return hc, fmt.Errorf("kein Kunde %q unter Kunden", clientID)
	}
	base := clientFields(cfg, cl)
	fields := base
	if cfg.FromTimesheet() {
		// No project chosen: the first of the client's not archived, as the month's run.
		if p, ok := cfg.ProjectFor(cl.ID); ok {
			fields = config.WithProject(cl, p)
		}
	}
	refs := map[string]bool{}
	for _, p := range cfg.Projects {
		if strings.TrimSpace(p.Client) == strings.TrimSpace(cl.ID) && !p.Archived {
			ref := strings.TrimSpace(p.OrderRef)
			if ref == "" {
				ref = strings.TrimSpace(base.OrderRef)
			}
			refs[ref] = true
		}
	}
	if projectID != "" {
		p, ok := cfg.ProjectByID(projectID)
		if !ok || strings.TrimSpace(p.Client) != strings.TrimSpace(cl.ID) {
			return hc, fmt.Errorf("kein Projekt %q von %s", projectID, cl.Name)
		}
		fields = config.WithProject(base, p)
	}
	hc.SevDesk.ClientName = cl.Name
	hc.SevDesk.ProductName = fields.Item
	hc.SevDesk.ProductNum = fields.ArticleNo
	hc.SevDesk.ReferenceNum = strings.TrimSpace(fields.OrderRef)
	hc.Shared = len(refs) > 1
	return hc, nil
}
