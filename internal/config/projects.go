package config

import (
	"slices"
	"strings"
)

// Project is a client's order that time is booked on, in Zeiterfassung: its number and name as the work
// log shows them, "[0043] Name", its tasks, and what its invoice says — the position, its text,
// its price per hour, the order number.
type Project struct {
	ID        string   `yaml:"id"`             // fixed: the bookings point at it
	Code      string   `yaml:"code,omitempty"` // "0043"
	Name      string   `yaml:"name"`
	Client    string   `yaml:"client"` // the client's number on Kunden
	Tasks     []string `yaml:"tasks,omitempty"`
	OrderRef  string   `yaml:"orderRef,omitempty"` // the client's order number (BT-13)
	ArticleNo string   `yaml:"articleNo,omitempty"`
	Item      string   `yaml:"item,omitempty"`     // the position's name: "Beratung"
	ItemText  string   `yaml:"itemText,omitempty"` // beneath it, more lines
	Rate      float64  `yaml:"rate,omitempty"`     // net EUR per hour
	Budget    float64  `yaml:"budget,omitempty"`   // hours, over the project's time
	From      string   `yaml:"from,omitempty"`     // its time: 2026-01-01
	To        string   `yaml:"to,omitempty"`       // to 2026-12-31
	Archived  bool     `yaml:"archived,omitempty"` // no more bookings; kept for those there are
}

// taskList keeps every task a project has in the list of all: one list to pick from, as
// Harvest's tasks.
func taskList(cfg *Config) {
	for _, p := range cfg.Projects {
		for _, t := range p.Tasks {
			if t = strings.TrimSpace(t); t != "" && !slices.Contains(cfg.Tasks, t) {
				cfg.Tasks = append(cfg.Tasks, t)
			}
		}
	}
}

// Title is the project as the work log names it: "[0043] Name".
func (p Project) Title() string {
	if p.Code == "" {
		return p.Name
	}
	return "[" + p.Code + "] " + p.Name
}

// SourceTimesheet takes the invoice's hours from Zeiten rather than Harvest.
const SourceTimesheet = "timesheet"

// FromTimesheet says whether the customer invoice's hours come from Zeiterfassung.
func (c *Config) FromTimesheet() bool { return c.HarvestInvoice.Source == SourceTimesheet }

// ProjectByID is the project of that id; ok false if there is none.
func (c *Config) ProjectByID(id string) (Project, bool) {
	for _, p := range c.Projects {
		if p.ID == id {
			return p, true
		}
	}
	return Project{}, false
}

// ClientByID is the client of that number on Kunden; ok false if there is none.
func (c *Config) ClientByID(id string) (Client, bool) {
	id = strings.TrimSpace(id)
	for _, cl := range c.TravelExpense.Clients {
		if id != "" && strings.TrimSpace(cl.ID) == id {
			return cl, true
		}
	}
	return Client{}, false
}

// invoiceProject is the project a client's invoice takes its position from: the first not
// archived with an invoice's fields, else the first not archived.
func (c *Config) invoiceProject(client string) (Project, bool) {
	var first *Project
	for i := range c.Projects {
		p := &c.Projects[i]
		if p.Archived || strings.TrimSpace(p.Client) != strings.TrimSpace(client) {
			continue
		}
		if p.Item != "" || p.Rate != 0 || p.ArticleNo != "" {
			return *p, true
		}
		if first == nil {
			first = p
		}
	}
	if first != nil {
		return *first, true
	}
	return Project{}, false
}

// ClientByHarvestName is the client on Kunden of the hours in Harvest: by the name it has there —
// "Kunde in Harvest" for the invoice client —, else by its name.
func (c *Config) ClientByHarvestName(harvestName string) (Client, bool) {
	want := strings.ToLower(strings.TrimSpace(harvestName))
	for _, cl := range c.TravelExpense.Clients {
		h := ""
		if strings.TrimSpace(cl.ID) == strings.TrimSpace(c.HarvestInvoice.ClientID) {
			h = c.HarvestInvoice.Harvest.Client // the name in Harvest, if another
		}
		if h == "" {
			h = cl.Name
		}
		if want != "" && (strings.ToLower(strings.TrimSpace(h)) == want || strings.ToLower(strings.TrimSpace(cl.Name)) == want) {
			return cl, true
		}
	}
	return Client{}, false
}

// ProjectLike is the project on Kunden that a Harvest project is — of the client, by its code,
// else its name: what its invoice says, its order number.
func (c *Config) ProjectLike(client, code, name string) (Project, bool) {
	for _, p := range c.Projects {
		if strings.TrimSpace(p.Client) != strings.TrimSpace(client) {
			continue
		}
		if code != "" && strings.TrimSpace(p.Code) == strings.TrimSpace(code) || strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(name)) {
			return p, true
		}
	}
	return Project{}, false
}

// ProjectFor is the project a client's invoice takes its fields from when none is chosen: the
// first not archived with them, else the first.
func (c *Config) ProjectFor(clientID string) (Project, bool) { return c.invoiceProject(clientID) }

// WithProject is the client with the project's invoice fields, where it has them: what an invoice
// of the project's hours says.
func WithProject(cl Client, p Project) Client { return withProject(cl, p) }

// withProject is the client with its project's invoice fields, where the project has them.
func withProject(cl Client, p Project) Client {
	set := func(dst *string, v string) {
		if strings.TrimSpace(v) != "" {
			*dst = v
		}
	}
	set(&cl.OrderRef, p.OrderRef)
	set(&cl.ArticleNo, p.ArticleNo)
	set(&cl.Item, p.Item)
	set(&cl.ItemText, p.ItemText)
	if p.Rate != 0 {
		cl.Rate = p.Rate
	}
	return cl
}

// fields is what the invoice from Harvest says of the work, as a project would.
func (h HarvestInvoiceConfig) fields() Project {
	return Project{OrderRef: h.OrderRef, ArticleNo: h.ArticleNo, Item: h.Item, ItemText: h.ItemText, Rate: h.Rate}
}

// harvestFields gives the invoice from Harvest what it says of the work, once: the invoice
// project's, where they had gone from Kunden — from Harvest, Zeiterfassung's are not used.
func harvestFields(cfg *Config) {
	h := &cfg.HarvestInvoice
	if h.OrderRef != "" || h.ArticleNo != "" || h.Item != "" || h.ItemText != "" || h.Rate != 0 {
		return
	}
	if p, ok := cfg.invoiceProject(h.ClientID); ok {
		h.OrderRef, h.ArticleNo, h.Item, h.ItemText, h.Rate = p.OrderRef, p.ArticleNo, p.Item, p.ItemText, p.Rate
	}
}

// harvestName moves the invoice client's name in Harvest to the Harvest settings, where it is
// used; on the other clients it said nothing.
func harvestName(cfg *Config) {
	for i := range cfg.TravelExpense.Clients {
		c := &cfg.TravelExpense.Clients[i]
		if h := &cfg.HarvestInvoice.Harvest; strings.TrimSpace(c.ID) == strings.TrimSpace(cfg.HarvestInvoice.ClientID) && h.Client == "" {
			h.Client = strings.TrimSpace(c.Harvest)
		}
		c.Harvest = ""
	}
}

// buyerRefToOrder moves a client's buyer reference (Leitweg-ID) to the order number, where that is
// empty — of the invoice details and of the client's projects: one number, given per order.
func buyerRefToOrder(cfg *Config) {
	for i := range cfg.TravelExpense.Clients {
		c := &cfg.TravelExpense.Clients[i]
		ref := strings.TrimSpace(c.BuyerRef)
		if ref == "" {
			continue
		}
		if h := &cfg.HarvestInvoice; strings.TrimSpace(h.ClientID) == strings.TrimSpace(c.ID) && h.OrderRef == "" {
			h.OrderRef = ref
		}
		for j := range cfg.Projects {
			if p := &cfg.Projects[j]; strings.TrimSpace(p.Client) == strings.TrimSpace(c.ID) && p.OrderRef == "" {
				p.OrderRef = ref
			}
		}
		c.BuyerRef = ""
	}
}

// clientsToProjects moves what a client's invoice said of the work — the position, its text and
// number, the rate, the order number — to a project of its own: what is invoiced belongs to the
// order, the client keeps its address. Done once, for a client with none of its projects yet.
func clientsToProjects(cfg *Config) {
	for i := range cfg.TravelExpense.Clients {
		c := &cfg.TravelExpense.Clients[i]
		if strings.TrimSpace(c.ID) == "" || c.OrderRef == "" && c.ArticleNo == "" && c.Item == "" && c.ItemText == "" && c.Rate == 0 {
			continue
		}
		has := false
		for _, p := range cfg.Projects {
			has = has || strings.TrimSpace(p.Client) == strings.TrimSpace(c.ID)
		}
		if !has {
			name := c.Item
			if name == "" {
				name = c.Name
			}
			cfg.Projects = append(cfg.Projects, Project{ID: "p" + strings.TrimSpace(c.ID), Name: name, Client: strings.TrimSpace(c.ID),
				OrderRef: c.OrderRef, ArticleNo: c.ArticleNo, Item: c.Item, ItemText: c.ItemText, Rate: c.Rate})
		}
		c.OrderRef, c.ArticleNo, c.Item, c.ItemText, c.Rate = "", "", "", "", 0
	}
}
