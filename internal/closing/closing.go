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
	"feed-my-accounting/internal/notify"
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

// closing is a month's books, source by source; last are the latest runs by job.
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
		r.Open = r.Expected && len(r.Docs) == 0 && r.Checked.IsZero()
		if j, ok := last[job]; ok && j.Status == "failed" {
			r.Failed, r.FailedAt = j.Error, j.Ended
		}
		rows = append(rows, r)
	}
	for _, s := range closingSources(cfg) {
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

// closingState is a month's state at a glance: "done" when nothing is open and the invoice is
// drafted in sevDesk; "none" while nothing has happened for it yet — nothing sent, nothing looked
// at; else "progress".
func ClosingState(rows []closingRow) string {
	open, drafted, begun := false, true, false // without an invoice's row — DATEV — none to wait for
	for _, r := range rows {
		open = open || r.Open
		did := len(r.Docs) > 0 || !r.Checked.IsZero()
		begun = begun || did
		if r.Job == "harvest-invoice" {
			drafted = len(r.Docs) > 0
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

// remindClosing tells of the sources a month is still waiting for, if any.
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
