package closing

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/jobs"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/modules"
	"feed-my-accounting/internal/notify"
	"feed-my-accounting/internal/travelexpense"
)

// closingRow is one source of a month's books, as the closing shows it: the receipts sent, when
// it last looked, and whether the month still waits for it — a source the schedule runs that
// has neither sent nor looked.
type closingRow struct {
	Source   string           `json:"source"`
	Job      string           `json:"job"`
	Rule     bool             `json:"rule,omitempty"`   // one of the further senders
	Expected bool             `json:"expected"`         // the schedule runs it
	Docs     []ledger.SentDoc `json:"docs"`             // what it sent for the month
	Checked  time.Time        `json:"checked,omitzero"` // when it last looked at the month
	None     time.Time        `json:"none,omitzero"`    // when the month was said to have nothing from it
	Open     bool             `json:"open"`             // expected, and nothing yet
	Next     time.Time        `json:"next,omitzero"`    // the schedule's next run of it
	Failed   string           `json:"failed,omitempty"` // its last run's error, if that failed
	FailedAt time.Time        `json:"failedAt,omitzero"`
}

// closingSources are the sources in the order the closing lists them, with their jobs: the fixed
// ones, then a further sender per rule switched on.
func closingSources(cfg *config.Config) [][2]string {
	out := [][2]string{}
	for _, job := range []string{"travel-expense", "harvest-invoice", "amazon-invoice", "apple-invoice", "vodafone-invoice"} {
		if cfg.ModuleOff(job) || job == "harvest-invoice" && cfg.InvoicesOff() {
			continue // not used, or with DATEV not drafted in sevDesk: not listed, not waited for
		}
		out = append(out, [2]string{ledger.JobSources[job], job})
	}
	for _, r := range cfg.MailReceipts.Rules {
		if !r.Off && r.Name != "" && !cfg.ModuleOff("mail-receipts") {
			out = append(out, [2]string{r.Name, "mail-receipts"})
		}
	}
	return out
}

// Closing is a month's books, source by source; last are the latest runs by job.
func Closing(cfg *config.Config, d ledger.LedgerData, month time.Time, last map[string]jobs.Job, now time.Time) []closingRow {
	key := month.Format("2006-01")
	scheduled := map[string]bool{}
	next := map[string]time.Time{}
	for _, e := range cfg.Schedule {
		if !e.Enabled {
			continue
		}
		scheduled[e.Job] = true
		if spec, err := jobs.ScheduleSpec(cfg, e.Cron); err == nil {
			if times := jobs.RunTimes(cfg, e.Job, spec, now, 1); len(times) > 0 && (next[e.Job].IsZero() || times[0].Before(next[e.Job])) {
				next[e.Job] = times[0]
			}
		}
	}
	var rows []closingRow
	listed := map[string]bool{}
	add := func(source, job string, rule bool) {
		listed[source] = true
		r := closingRow{Source: source, Job: job, Rule: rule, Expected: scheduled[job], Docs: []ledger.SentDoc{}, Next: next[job]}
		for _, doc := range d.Docs {
			if doc.Source == source && doc.Month == key {
				r.Docs = append(r.Docs, doc)
			}
		}
		r.Checked = d.Checked[source][key]
		r.None = d.None[source][key]
		r.Open = r.Expected && len(r.Docs) == 0 && r.Checked.IsZero() && r.None.IsZero()
		// Not run by the schedule and nothing for the month: a source not used — not listed.
		if !r.Expected && len(r.Docs) == 0 && r.Checked.IsZero() && r.None.IsZero() {
			return
		}
		if j, ok := last[job]; ok && j.Status == "failed" {
			r.Failed, r.FailedAt = j.Error, j.Ended
		}
		rows = append(rows, r)
	}
	for _, s := range closingSources(cfg) {
		// No days away in the month: no travel expenses to wait for — unless sent all the same.
		if s[1] == "travel-expense" && !travels(cfg, month) && !sentFor(d, s[0], key) {
			continue
		}
		add(s[0], s[1], s[1] == "mail-receipts")
	}
	// What was sent by a rule since removed: shown all the same.
	var others []string
	for _, doc := range d.Docs {
		if doc.Month == key && !listed[doc.Source] && !slices.Contains(others, doc.Source) {
			others = append(others, doc.Source)
		}
	}
	for _, source := range others {
		add(source, "", true)
	}
	return rows
}

// travels says whether the travel calendar has days away in the month. A calendar not to be
// worked out — no employee — counts as yes: waited for, as before.
func travels(cfg *config.Config, month time.Time) bool {
	tc, err := modules.TravelConfig(cfg)
	if err != nil {
		return true
	}
	for _, day := range travelexpense.Plan(tc, month.Year(), month.Month()) {
		if day.Kind == travelexpense.DayTravel || day.Kind == travelexpense.DayAway {
			return true
		}
	}
	return false
}

// sentFor says whether source sent anything for the month.
func sentFor(d ledger.LedgerData, source, key string) bool {
	return slices.ContainsFunc(d.Docs, func(doc ledger.SentDoc) bool { return doc.Source == source && doc.Month == key })
}

// ClosingState is a month's state at a glance: "done" when nothing is open and the invoice is
// drafted in sevDesk; "none" while nothing has happened for it yet — nothing sent, nothing looked
// at; else "progress".
func ClosingState(rows []closingRow) string {
	open, drafted, begun := false, true, false // without an invoice's row — DATEV — none to wait for
	for _, r := range rows {
		open = open || r.Open
		did := len(r.Docs) > 0 || !r.Checked.IsZero() || !r.None.IsZero()
		begun = begun || did
		if r.Job == "harvest-invoice" {
			drafted = len(r.Docs) > 0 || !r.None.IsZero() || !r.Checked.IsZero() // checked: no hours

		}
	}
	switch {
	case !begun:
		return "none"
	case !open && drafted:
		return "done"
	}
	return "progress"
}

// RemindClosing tells of the sources a month is still waiting for, if any.
func RemindClosing(cfg *config.Config, rows []closingRow, month time.Time) {
	var open []string
	for _, r := range rows {
		if r.Open {
			open = append(open, r.Source)
		}
	}
	name := fmt.Sprintf("%s %d", notify.MonthNames[month.Month()-1], month.Year())
	if len(open) == 0 {
		log.Printf("closing: %s complete", name)
		return
	}
	log.Printf("closing: %s still open: %s", name, strings.Join(open, ", "))
	notify.PushLogged(cfg, "Monatsabschluss "+name, "Noch offen: "+strings.Join(open, ", ")+". Siehe Abschluss in feed-my-accounting.")
}
