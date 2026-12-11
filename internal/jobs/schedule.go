package jobs

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"feed-my-accounting/internal/billing"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/harvest"
	"feed-my-accounting/internal/invoices"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/modules"
	"feed-my-accounting/internal/naming"
	"feed-my-accounting/internal/notify"
	"feed-my-accounting/internal/pdfdoc"
	"feed-my-accounting/internal/sevdesk"
	"feed-my-accounting/internal/vodafone"
)

// cronSpec is a parsed five-field cron expression: minute, hour, day of month, month, day of
// week. As in cron, a day matches if day of month or day of week does, when both are
// restricted — "0 12 25-31 * 1-5" runs on the 25th to 31st and on every weekday.
//
// Beyond standard cron, what Quartz has for days, in the same five fields: in day of month L
// (the last day), L-3 (three days before it), 15W (the workday nearest the 15th, within the
// month) and LW (the last workday); in day of week 5L (the last Friday) and 1#2 (the second
// Monday). Names for months and weekdays, JAN-DEC and SUN-SAT; ? for *; and the shorthands
// @yearly, @monthly, @weekly, @daily and @hourly.
type cronSpec struct {
	minute, hour, dom, month, dow [64]bool
	domAny, dowAny                bool

	lastDays    []int // L-n: n days before the month's last day; L itself is 0
	nearest     []int // 15W: the workday nearest the day
	lastWorkday bool  // LW
	nthDays     []nthDay
	lastOfDays  []int // 5L: the weekday's last in the month

	// workday says which days W and LW count, a date at midnight UTC: Monday to Friday if nil.
	workday func(time.Time) bool

	// or are the expressions after a ";": the job runs when any matches.
	or []*cronSpec
}

// nthDay is a weekday's nth time in the month: 1#2, the second Monday.
type nthDay struct{ weekday, n int }

var cronFields = []struct {
	name     string
	min, max int
	names    []string // the values' names from min on, for months and weekdays
}{
	{"minute", 0, 59, nil}, {"hour", 0, 23, nil}, {"day of month", 1, 31, nil},
	{"month", 1, 12, strings.Fields("JAN FEB MAR APR MAY JUN JUL AUG SEP OCT NOV DEC")},
	{"day of week", 0, 7, strings.Fields("SUN MON TUE WED THU FRI SAT")},
}

// cronShorthands are what the @ forms stand for.
var cronShorthands = map[string]string{
	"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *",
	"@weekly": "0 0 * * 0", "@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
}

// ParseCron reads "m h dom mon dow" with *, numbers, ranges a-b, lists a,b and steps */n or a-b/n,
// and the Quartz forms above; several, split by ";", run when any matches.
func ParseCron(expr string) (*cronSpec, error) {
	parts := strings.Split(expr, ";")
	var specs []*cronSpec
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		spec, err := parseOneCron(part)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("cron %q: want 5 fields: minute hour day month weekday", expr)
	}
	specs[0].or = specs[1:]
	return specs[0], nil
}

// parseOneCron reads one expression of ParseCron's.
func parseOneCron(expr string) (*cronSpec, error) {
	if long, ok := cronShorthands[strings.ToLower(strings.TrimSpace(expr))]; ok {
		expr = long
	}
	fields := strings.Fields(strings.ToUpper(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron %q: want 5 fields: minute hour day month weekday", expr)
	}
	for i, f := range fields {
		if f == "?" {
			fields[i] = "*"
		}
	}
	spec := &cronSpec{domAny: fields[2] == "*", dowAny: fields[4] == "*"}
	sets := []*[64]bool{&spec.minute, &spec.hour, &spec.dom, &spec.month, &spec.dow}
	for i, field := range fields {
		var err error
		switch i {
		case 2:
			field, err = spec.domSpecials(field)
		case 4:
			field, err = spec.dowSpecials(field)
		}
		if err == nil && field != "" {
			err = parseCronField(field, cronFields[i].min, cronFields[i].max, cronFields[i].names, sets[i])
		}
		if err != nil {
			return nil, fmt.Errorf("cron %q, %s: %w", expr, cronFields[i].name, err)
		}
	}
	spec.dow[0] = spec.dow[0] || spec.dow[7] // Sunday is 0 or 7
	return spec, nil
}

// domSpecials takes L, L-n, nW and LW out of a day of month field; what is left is plain cron.
func (c *cronSpec) domSpecials(field string) (string, error) {
	var rest []string
	for _, part := range strings.Split(field, ",") {
		switch {
		case part == "L":
			c.lastDays = append(c.lastDays, 0)
		case part == "LW":
			c.lastWorkday = true
		case strings.HasPrefix(part, "L-"):
			n, err := strconv.Atoi(part[2:])
			if err != nil || n < 0 || n > 30 {
				return "", fmt.Errorf("bad %q: L-0 to L-30", part)
			}
			c.lastDays = append(c.lastDays, n)
		case strings.HasSuffix(part, "W"):
			n, err := strconv.Atoi(strings.TrimSuffix(part, "W"))
			if err != nil || n < 1 || n > 31 {
				return "", fmt.Errorf("bad %q: 1W to 31W", part)
			}
			c.nearest = append(c.nearest, n)
		default:
			rest = append(rest, part)
		}
	}
	return strings.Join(rest, ","), nil
}

// dowSpecials takes nL and n#k out of a day of week field; what is left is plain cron.
func (c *cronSpec) dowSpecials(field string) (string, error) {
	var rest []string
	for _, part := range strings.Split(field, ",") {
		switch {
		case strings.Contains(part, "#"):
			day, nth, _ := strings.Cut(part, "#")
			wd, err1 := cronValue(day, 0, 7, cronFields[4].names)
			n, err2 := strconv.Atoi(nth)
			if err1 != nil || err2 != nil || wd < 0 || wd > 7 || n < 1 || n > 5 {
				return "", fmt.Errorf("bad %q: weekday#1 to #5", part)
			}
			c.nthDays = append(c.nthDays, nthDay{wd % 7, n})
		case len(part) > 1 && strings.HasSuffix(part, "L"):
			wd, err := cronValue(strings.TrimSuffix(part, "L"), 0, 7, cronFields[4].names)
			if err != nil || wd < 0 || wd > 7 {
				return "", fmt.Errorf("bad %q: weekday L", part)
			}
			c.lastOfDays = append(c.lastOfDays, wd%7)
		default:
			rest = append(rest, part)
		}
	}
	return strings.Join(rest, ","), nil
}

// cronValue is a number, or a name of the field's: JAN, MON.
func cronValue(s string, min, max int, names []string) (int, error) {
	for i, name := range names {
		if s == name {
			return min + i, nil
		}
	}
	return strconv.Atoi(s)
}

// parseCronField marks in set the values a cron field takes — lists, ranges, steps and names —
// between min and max.
func parseCronField(field string, min, max int, names []string, set *[64]bool) error {
	for _, part := range strings.Split(field, ",") {
		rng, step := part, 1
		if i := strings.Index(part, "/"); i >= 0 {
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n < 1 {
				return fmt.Errorf("bad step in %q", part)
			}
			rng, step = part[:i], n
		}
		from, to := min, max
		if rng != "*" {
			a, b, isRange := strings.Cut(rng, "-")
			var err error
			if from, err = cronValue(a, min, max, names); err != nil {
				return fmt.Errorf("bad value %q", part)
			}
			to = from
			if isRange {
				if to, err = cronValue(b, min, max, names); err != nil {
					return fmt.Errorf("bad range %q", part)
				}
			} else if step > 1 {
				to = max // "5/15": from 5 on, every 15
			}
		}
		if from < min || to > max || from > to {
			return fmt.Errorf("%q out of %d-%d", part, min, max)
		}
		for v := from; v <= to; v += step {
			set[v] = true
		}
	}
	return nil
}

// Matches says whether the spec fires in t's minute.
func (c *cronSpec) Matches(t time.Time) bool {
	for _, o := range c.or {
		if o.Matches(t) {
			return true
		}
	}
	return c.matchesOne(t)
}

// matchesOne is Matches for the first expression alone.
func (c *cronSpec) matchesOne(t time.Time) bool {
	if !c.minute[t.Minute()] || !c.hour[t.Hour()] || !c.month[int(t.Month())] {
		return false
	}
	dom, dow := c.domMatches(t), c.dowMatches(t)
	switch {
	case c.domAny && c.dowAny:
		return true
	case c.domAny:
		return dow
	case c.dowAny:
		return dom
	default:
		return dom || dow
	}
}

// domMatches says whether t's day is one of the day of month field's: a number, or L, L-n, nW, LW.
func (c *cronSpec) domMatches(t time.Time) bool {
	if c.dom[t.Day()] {
		return true
	}
	last := daysIn(t)
	for _, n := range c.lastDays {
		if t.Day() == last-n {
			return true
		}
	}
	for _, n := range c.nearest {
		if t.Day() == c.nearestWorkday(t, min(n, last)) {
			return true
		}
	}
	return c.lastWorkday && t.Day() == c.nearestWorkday(t, last)
}

// dowMatches says whether t's weekday is one of the day of week field's: a day, nL, or n#k.
func (c *cronSpec) dowMatches(t time.Time) bool {
	wd := int(t.Weekday())
	if c.dow[wd] {
		return true
	}
	for _, n := range c.nthDays {
		if wd == n.weekday && (t.Day()-1)/7+1 == n.n {
			return true
		}
	}
	for _, d := range c.lastOfDays {
		if wd == d && t.Day()+7 > daysIn(t) {
			return true
		}
	}
	return false
}

// daysIn is the number of days in t's month.
func daysIn(t time.Time) int {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
}

// nearestWorkday is the workday nearest the day of t's month, as Quartz has W: a Saturday's the
// Friday before, a Sunday's the Monday after — the day before first at the same distance — and
// never into the month before or after: the 1st a Saturday is Monday the 3rd, the last a Sunday
// is the Friday before. 0 if the month has none.
func (c *cronSpec) nearestWorkday(t time.Time, day int) int {
	last := daysIn(t)
	for d := 0; d < last; d++ {
		for _, n := range []int{day - d, day + d} {
			if n >= 1 && n <= last && c.isWorkday(time.Date(t.Year(), t.Month(), n, 0, 0, 0, 0, time.UTC)) {
				return n
			}
		}
	}
	return 0
}

// isWorkday says whether the date counts for W and LW.
func (c *cronSpec) isWorkday(date time.Time) bool {
	if c.workday != nil {
		return c.workday(date)
	}
	return date.Weekday() != time.Saturday && date.Weekday() != time.Sunday
}

// ScheduleSpec is the expression as the schedule runs it: its W and LW skipping public holidays,
// the blocked days and, when off, the Christmas week, as the Reisekosten have them.
func ScheduleSpec(cfg *config.Config, expr string) (*cronSpec, error) {
	spec, err := ParseCron(expr)
	if err != nil {
		return nil, err
	}
	// The holiday calendar only for the expressions that ask for it: it is built anew each time.
	var workdays func(time.Time) bool
	for _, s := range append([]*cronSpec{spec}, spec.or...) {
		if len(s.nearest) > 0 || s.lastWorkday {
			if workdays == nil {
				workdays = modules.Workdays(cfg)
			}
			s.workday = workdays
		}
	}
	return spec, nil
}

// inMonth says whether any of the expressions runs in the month.
func (c *cronSpec) inMonth(m time.Month) bool {
	for _, o := range c.or {
		if o.month[int(m)] {
			return true
		}
	}
	return c.month[int(m)]
}

// next is the first minute after t the spec fires in, within a year and a day; zero if none.
func (c *cronSpec) next(t time.Time) time.Time {
	t = t.Truncate(time.Minute).Add(time.Minute)
	for end := t.AddDate(1, 0, 1); t.Before(end); t = t.Add(time.Minute) {
		if !c.inMonth(t.Month()) {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location()).Add(-time.Minute)
			continue
		}
		if c.Matches(t) {
			return t
		}
	}
	return time.Time{}
}

// ---------------------------------------------------------------------------
// The jobs a schedule can run
// ---------------------------------------------------------------------------

// scheduledJob is a module as cron runs it: with the configuration as it is then, for the
// current month.
type scheduledJob struct {
	Title string
	Run   func(*config.Config) ([]File, error)
}

var ScheduledJobs = map[string]scheduledJob{
	"travel-expense": {"Reisekosten erstellen (laufender Monat)", noFiles(func(cfg *config.Config) error {
		now := time.Now()
		return modules.RunTravelExpense(cfg, now.Year(), now.Month())
	})},
	"amazon-invoice":   {"Belege abrufen – Amazon", noFiles(modules.RunAmazonInvoice)},
	"apple-invoice":    {"Belege abrufen – Apple", noFiles(modules.RunAppleInvoice)},
	"vodafone-invoice": {"Belege abrufen – Vodafone", noFiles(modules.RunVodafoneInvoice)},
	"mail-receipts":    {"Belege abrufen – Sonstige", noFiles(modules.RunMailReceipts)},
	"invoice-mails":    {"Kundenrechnungen ablegen", noFiles(invoices.RunInvoiceMails)},
	"bank-bookings":    {"Buchungen anlegen", noFiles(sevdesk.RunBank)},
	"harvest-invoice": {"Kundenrechnungen (laufender Monat)", func(cfg *config.Config) ([]File, error) {
		now := time.Now()
		// Said on the closing: no customer invoice this month — no draft made.
		if d, err := ledger.LedgerOf(cfg).Data(); err == nil && !d.None[ledger.JobSources["harvest-invoice"]][now.Format("2006-01")].IsZero() {
			log.Printf("harvest-invoice: %s marked as without a customer invoice: no draft", now.Format("01/2006"))
			return nil, nil
		}
		if cfg.InvoicesOff() {
			return noHours(cfg, now)(draftInvoice(cfg, now))
		}
		docs, created, err := modules.RunHarvestDraft(cfg, now.Year(), now.Month())
		if errors.Is(err, harvest.ErrNoHours) {
			return noHours(cfg, now)(nil, err)
		}
		// A new draft in sevDesk: a push, to look at it there and finish it.
		if created && cfg.DraftPush() && (err == nil || errors.Is(err, harvest.ErrNotAttached)) {
			notify.PushLogged(cfg, "Rechnungsentwurf "+now.Format("01/2006"),
				"Neuer Entwurf in sevDesk – dort prüfen und abschließen.")
		}
		return WithFiles(docs, err)
	}},
}

// noHours lets a month without hours in Harvest pass: no customer invoice for it, noted as looked
// at — done at the closing, no failure pushed.
func noHours(cfg *config.Config, now time.Time) func([]File, error) ([]File, error) {
	return func(files []File, err error) ([]File, error) {
		if !errors.Is(err, harvest.ErrNoHours) {
			return files, err
		}
		log.Printf("harvest-invoice: %s: no hours in Harvest — no customer invoice this month", now.Format("01/2006"))
		ledger.NoteChecked(cfg, ledger.JobSources["harvest-invoice"], now)
		return nil, nil
	}
}

// draftInvoice is the invoice's run with DATEV: the month's draft from Harvest, to be looked at
// and issued on the Invoice card — nothing issued, nothing sent. Its work log offered, and a push
// saying it is there.
func draftInvoice(cfg *config.Config, now time.Time) ([]File, error) {
	// The month invoiced already: no new draft, nothing to tell — a second invoice for it never
	// a press away. One by hand, a correction, is drafted on the page.
	if is, ok := billing.IssuedFor(cfg, now); ok {
		billing.Log.Printf("%s invoiced already (%s): no new draft", now.Format("01/2006"), is.Number)
		return nil, nil
	}
	d, err := billing.Prepare(cfg, now)
	if err != nil {
		return nil, err
	}
	if cfg.DraftPush() {
		notify.PushLogged(cfg, "Rechnungsentwurf "+now.Format("01/2006"), fmt.Sprintf("%s: %.2f h aus Harvest – unter Rechnung prüfen und ausstellen.", d.Client, d.Hours))
	}
	data, err := os.ReadFile(d.WorkLog)
	if err != nil {
		return nil, nil
	}
	return []File{{Name: naming.WorkLog(int(now.Month()), now.Year(), ""), Size: len(data), Data: data}}, nil
}

// WithFile is a run's document as the file it offers for download, if it made one.
func WithFile(doc *pdfdoc.Document, err error) ([]File, error) {
	if doc == nil {
		return nil, err
	}
	return []File{{Name: doc.Filename, Size: len(doc.Data), Data: doc.Data}}, err
}

// WithFiles is a run's documents as its files.
func WithFiles(docs []*pdfdoc.Document, err error) ([]File, error) {
	var out []File
	for _, doc := range docs {
		out = append(out, File{Name: doc.Filename, Size: len(doc.Data), Data: doc.Data})
	}
	return out, err
}

// noFiles is a module run that makes no files to download.
func noFiles(run func(*config.Config) error) func(*config.Config) ([]File, error) {
	return func(cfg *config.Config) ([]File, error) { return nil, run(cfg) }
}

// SevDeskOnly are the scheduled jobs of no use with DATEV — sevDesk's invoice copies taken from the
// mailbox: skipped, and left off the schedule's page, while DATEV is chosen.
var SevDeskOnly = map[string]bool{"invoice-mails": true}

// Hidden says whether a scheduled job is not shown nor run: its module switched off, or of no use
// with the provider chosen.
func Hidden(cfg *config.Config, job string) bool {
	return cfg.ModuleOff(job) || SevDeskOnly[job] && cfg.InvoicesOff() || APIOnly[job] && cfg.Accounting.Provider != config.ProviderSevdeskAPI
}

// APIOnly are the scheduled jobs that need sevDesk's API: bookings from the bank's transactions.
var APIOnly = map[string]bool{"bank-bookings": true}

// HiddenWhy is why a scheduled job is skipped, as the log says it.
func HiddenWhy(cfg *config.Config, job string) error {
	if cfg.ModuleOff(job) {
		return errModuleOff
	}
	if APIOnly[job] && cfg.Accounting.Provider != config.ProviderSevdeskAPI {
		return errAPIOnly
	}
	return config.ErrInvoicesOff
}

var errModuleOff = errors.New("switched off (Einstellungen › Funktionen)")

var errAPIOnly = errors.New("only with sevDesk (API) (Einstellungen › Buchhaltung)")

// RunTimes are the next n times after from that the job runs on spec.
func RunTimes(cfg *config.Config, job string, spec *cronSpec, from time.Time, n int) []time.Time {
	var out []time.Time
	for t, tries := from, 0; len(out) < n && tries < 1000; tries++ {
		if t = spec.next(t); t.IsZero() {
			break
		}
		if !skipped(cfg, job, t) {
			out = append(out, t)
		}
	}
	return out
}

// skipped says a run of job at t would do nothing, as known beforehand: Vodafone's while both
// invoices of t's month are in the books — it does not log in then. Not shown as a run to come.
func skipped(cfg *config.Config, job string, t time.Time) bool {
	return job == "vodafone-invoice" && cfg != nil && cfg.Dir != "" && vodafone.AllInBooks(ledger.LedgerOf(cfg), t)
}

// NextRun is the schedule's next run after now: its job and when; nil if nothing is scheduled.
func NextRun(cfg *config.Config, now time.Time) map[string]string {
	var job string
	var at time.Time
	for _, e := range cfg.Schedule {
		spec, err := ScheduleSpec(cfg, e.Cron)
		if !e.Enabled || err != nil {
			continue
		}
		if times := RunTimes(cfg, e.Job, spec, now, 1); len(times) > 0 && (at.IsZero() || times[0].Before(at)) {
			job, at = e.Job, times[0]
		}
	}
	if at.IsZero() {
		return nil
	}
	return map[string]string{"job": job, "at": at.Format(time.RFC3339)}
}
