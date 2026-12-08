package modules

import (
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	harvest "feed-my-accounting/internal/harvest"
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
		return out, nil
	}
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
	ids := make([]string, 0, len(own))
	for _, e := range own {
		ids = append(ids, e.ID)
	}
	return timesheet.Of(cfg.Dir).MarkBilled(ids, what)
}
