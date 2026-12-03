package mailreceipts

import (
	"sort"
	"strings"
	"time"

	"feed-my-accounting/internal/email"
)

// Proposals: senders not known yet who send PDFs month by month — an invoice, likely — offered as
// rules to be confirmed. A sender is known by a rule of its own (on or off), as one the plugin
// fetches otherwise (Amazon, Apple, Vodafone, sevDesk), as one ignored, or as one's own domain.

// Proposal is a sender offered as a rule: its domain, its name, a subject and a PDF of its, the
// months it sent in, and the rule it would be.
type Proposal struct {
	Domain  string    `json:"domain"`
	Name    string    `json:"name"`
	Subject string    `json:"subject"`
	PDF     string    `json:"pdf"`
	Months  []string  `json:"months"` // "2026-11", the newest first
	Count   int       `json:"count"`
	Last    time.Time `json:"last"`
	Rule    Rule      `json:"rule"`
}

// Logf says something in this package's log: a run's output, on the page.
func Logf(format string, args ...any) { logger.Printf(format, args...) }

// minMonths is in how many months a sender must have sent a PDF to be proposed: once is no rhythm.
const minMonths = 2

// builtIn are the senders fetched otherwise: not proposed.
var builtIn = []string{"apple.com", "amazon.", "vodafone", "sevdesk", "harvestapp.com", "getharvest.com"}

// baseDomain is a host's registrable domain, near enough: its last two labels — the last three
// under a two-letter second level like co.uk.
func baseDomain(host string) string {
	parts := strings.Split(strings.Trim(strings.ToLower(host), "."), ".")
	if len(parts) <= 2 {
		return strings.Join(parts, ".")
	}
	if n := len(parts); len(parts[n-2]) <= 3 && len(parts[n-1]) == 2 && (parts[n-2] == "co" || parts[n-2] == "com" || parts[n-2] == "org") {
		return strings.Join(parts[n-3:], ".")
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

// Known says whether a sender's domain is covered now — by a rule, one fetched otherwise, one
// ignored, or one's own: a proposal of before not offered any more.
func Known(domain string, rules []Rule, ignored, own []string) bool {
	return known(strings.ToLower(domain), rules, ignored, own)
}

// known says whether a sender's host is covered: by a rule, one fetched otherwise, one ignored, or
// one's own.
func known(host string, rules []Rule, ignored, own []string) bool {
	for _, r := range rules {
		for _, d := range strings.Split(strings.ToLower(r.From), ",") {
			if d = strings.TrimSpace(d); d != "" && (strings.Contains(host, d) || strings.Contains(d, baseDomain(host))) {
				return true
			}
		}
	}
	for _, d := range builtIn {
		if strings.Contains(host, d) {
			return true
		}
	}
	for _, list := range [][]string{ignored, own} {
		for _, d := range list {
			if d = strings.ToLower(strings.TrimSpace(d)); d != "" && baseDomain(host) == baseDomain(d) {
				return true
			}
		}
	}
	return false
}

// Propose groups the mails with PDFs by their sender's domain and offers those not known yet that
// sent in minMonths months or more, the newest first.
func Propose(mails []email.SenderMail, rules []Rule, ignored, own []string) []Proposal {
	byDomain := map[string][]email.SenderMail{}
	for _, m := range mails {
		if m.Host == "" || known(m.Host, rules, ignored, own) {
			continue
		}
		d := baseDomain(m.Host)
		byDomain[d] = append(byDomain[d], m)
	}
	var out []Proposal
	for domain, ms := range byDomain {
		sort.Slice(ms, func(i, j int) bool { return ms[i].Date.After(ms[j].Date) })
		months := map[string]bool{}
		var order []string
		names := map[string]int{}
		for _, m := range ms {
			k := m.Date.Local().Format("2006-01")
			if !months[k] {
				months[k] = true
				order = append(order, k)
			}
			if n := strings.TrimSpace(m.Name); n != "" {
				names[n]++
			}
		}
		if len(order) < minMonths {
			continue
		}
		p := Proposal{Domain: domain, Subject: ms[0].Subject, PDF: ms[0].PDF, Months: order, Count: len(ms), Last: ms[0].Date}
		p.Name = mostOf(names)
		if p.Name == "" {
			p.Name = domain
		}
		p.Rule = Rule{Name: ruleName(p.Name), From: domain, Subject: sharedWord(ms)}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out
}

// mostOf is the name said most often.
func mostOf(names map[string]int) string {
	best, n := "", 0
	for name, c := range names {
		if c > n || (c == n && name < best) {
			best, n = name, c
		}
	}
	return best
}

// ruleName is a sender's name fit for file names and a mail's subject: without its company form.
func ruleName(name string) string {
	fields := strings.Fields(name)
	var keep []string
	for _, f := range fields {
		switch strings.ToLower(strings.Trim(f, ".,")) {
		case "gmbh", "ag", "inc", "ltd", "llc", "se", "kg", "co", "&", "ug", "e.v", "ev", "mbh", "team", "billing", "noreply", "no-reply":
			continue
		}
		keep = append(keep, f)
	}
	if len(keep) == 0 {
		return name
	}
	return strings.Join(keep, " ")
}

// invoiceWords are what a sender's subjects may all share: the rule's subject then.
var invoiceWords = []string{"Rechnung", "Invoice", "Receipt", "Beleg", "Quittung"}

// sharedWord is the invoice word every subject of the sender's contains, if one does.
func sharedWord(ms []email.SenderMail) string {
	for _, w := range invoiceWords {
		all := true
		for _, m := range ms {
			if !strings.Contains(strings.ToLower(m.Subject), strings.ToLower(w)) {
				all = false
				break
			}
		}
		if all {
			return w
		}
	}
	return ""
}
