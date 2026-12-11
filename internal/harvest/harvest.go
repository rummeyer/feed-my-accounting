package harvest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"slices"
	"time"

	"github.com/chromedp/chromedp"

	"feed-my-accounting/internal/browser"
	"feed-my-accounting/internal/pdfdoc"
)

var logger = log.New(os.Stderr, "[harvest-invoice] ", log.LstdFlags)

// SetLogOutput redirects this package's log output to the given writer.
func SetLogOutput(w io.Writer) { logger.SetOutput(w) }

// Logf logs as the invoice's run does.
func Logf(format string, args ...any) { logger.Printf(format, args...) }

// Config holds all configuration for the harvest-invoice module.
type Config struct {
	SkipExisting bool
	Harvest      HarvestAPI    `yaml:"harvest"`
	SevDesk      SevDeskConfig `yaml:"sevdesk"`
	Month        time.Time     // the month to invoice; zero is the current one
	// Entries, if set, are the month's bookings from elsewhere — Zeiten — instead of the Harvest
	// API's: from and to the month's first and last day. No budgets then, nor Harvest's account.
	Entries func(from, to time.Time) ([]Entry, error)
	// API, if set, makes and finds the draft by sevDesk's API, no browser: the work log is then
	// attached by hand on sending, the API attaching nothing to an invoice.
	API Drafter
	// Positions, Shared: the report's — a line per project, the client's invoices this month
	// more than one. See ReportData.
	Positions []Position
	Shared    bool
	// Filter, if set, keeps of the Harvest API's entries those of this invoice: its projects.
	Filter func(Entry) bool
	// PerProject makes a line per project of the Harvest API's entries, what the budgets leave
	// billable, by Article's number for it ("": the invoice's) — with more than one project.
	PerProject bool
	Article    func(Entry) string
}

// Drafter is sevDesk's API as the invoice needs it.
type Drafter interface {
	// Find is the report's invoice there already — the client's for the period, with its order
	// number if the client has several —, nil if none: its number, and whether a draft.
	Find(report *ReportData) (*APIInvoice, error)
	// Create makes the draft for the report's hours.
	Create(cfg SevDeskConfig, report *ReportData) (*APIInvoice, error)
}

// APIInvoice is an invoice as the API has it.
type APIInvoice struct {
	Number string
	Draft  bool
}

// hoursPerWorkday are the hours a workday has at least.
const hoursPerWorkday = 8

// bookedDays counts the days with time entries: each of them a workday of 8 hours at least, so
// fewer hours in the month is a day booked short. Not the month's workdays — four days a week at
// a client counted as five warned every month (19.11.2026).
func bookedDays(entries []Entry) int {
	days := map[string]bool{}
	for _, e := range entries {
		if e.Hours > 0 {
			days[e.Date.Format(time.DateOnly)] = true
		}
	}
	return len(days)
}

// HarvestAPI is the access to the Harvest API v2: a personal access token from
// id.getharvest.com/developers — on every plan, the free one too.
type HarvestAPI struct {
	Token     string `yaml:"token"`
	AccountID string `yaml:"accountId"` // empty: the token's Harvest account
	Client    string `yaml:"client"`    // client in Harvest; empty: the sevDesk client's name
	Person    string `yaml:"-"`         // whose hours, as Harvest names them; empty: everyone's
	Logo      string `yaml:"-"`         // the company's logo, PNG or JPEG, for the work log; empty: its name
	Company   string `yaml:"-"`         // the company's name; empty: Harvest's account's
}

// Run reads the month's time entries of the client from the Harvest API, makes their work log,
// and creates a sevDesk draft invoice for their hours via browser automation — unless sevDesk has
// one for the month already. The work log is attached to the draft, the new one or the one there,
// as "0203_WorkLog.pdf"; an invoice no longer a draft is left as it is. The work log comes back
// either way, once made.
func Run(cfg Config) (*pdfdoc.Document, error) {
	doc, _, err := RunNew(cfg)
	return doc, err
}

// RunNew is Run, saying too whether it made a new draft — not one there already.
func RunNew(cfg Config) (doc *pdfdoc.Document, created bool, err error) {
	report, log, err := monthReport(cfg)
	if err != nil {
		return nil, false, err
	}
	if cfg.API != nil {
		return runAPI(cfg, report, log)
	}

	ctx, cancel := browser.NewContext(browser.WithGermanLocale())
	defer cancel()

	// Guard: check if sevDesk already has an invoice for this client+period
	existing, sevdeskLoggedIn, err := alreadyInvoiced(ctx, cfg, report)
	if err != nil {
		return log, false, err
	}
	if existing != nil {
		return withNumber(log, report.PeriodFrom, existing), false, attachTo(ctx, existing, log)
	}

	logger.Println("Creating sevDesk invoice...")
	if err := createInvoice(ctx, cfg.SevDesk, report, sevdeskLoggedIn); err != nil {
		return log, false, fmt.Errorf("creating sevDesk invoice: %w", err)
	}
	draft := newDraft(ctx, report)
	return withNumber(log, report.PeriodFrom, draft), true, attachTo(ctx, draft, log)
}

// ErrNotAttached is the draft there, but the work log not attached to it: to do by hand, or by
// running again.
var ErrNotAttached = errors.New("the draft is there, the work log not attached")

// ErrNoHours is a month without hours in Harvest: no customer invoice for it.
var ErrNoHours = errors.New("no hours in Harvest")

// attachTo attaches the work log to the invoice, the Rechnungen list showing it, if it is a
// draft with a number: one sent is not changed.
func attachTo(ctx context.Context, invoice *invoiceRow, log *pdfdoc.Document) error {
	switch {
	case invoice == nil:
		return fmt.Errorf("%w: the new draft not found in the list", ErrNotAttached)
	case !invoice.draft():
		logger.Printf("Invoice %s is %s, not a draft: the work log not attached", invoice.number(), invoice.Status)
		return nil
	}
	if err := attachWorkLog(ctx, invoice, log.Data); err != nil {
		return fmt.Errorf("%w: %w", ErrNotAttached, err)
	}
	return nil
}

// newDraft is the draft just saved, as the Rechnungen list shows it with its number. The list
// may not have it yet: it is opened again, three times at most.
func newDraft(ctx context.Context, report *ReportData) *invoiceRow {
	var found *invoiceRow
	for try := 1; try <= 3; try++ {
		row, err := findInvoice(ctx, report.ClientName, report.PeriodFrom, report.PeriodTo)
		if err != nil {
			logger.Printf("The new draft in the list (%d/3): %v", try, err)
		} else if row != nil {
			found = row
			if row.number() != "" || row.next != "" {
				return row
			}
		}
		if try < 3 {
			time.Sleep(5 * time.Second)
			_ = chromedp.Run(ctx, chromedp.Reload())
			time.Sleep(5 * time.Second)
		}
	}
	return found
}

// withNumber is the work log named after the invoice it goes with: "11_2026_Rechnung_0203_WorkLog.pdf".
// A draft without a number of its own is named after the number to come. Without an invoice, or
// a number, it keeps its name.
func withNumber(log *pdfdoc.Document, from time.Time, invoice *invoiceRow) *pdfdoc.Document {
	number := ""
	if invoice != nil {
		number = invoice.number()
		if number == "" && invoice.next != "" {
			number = invoice.next
			logger.Printf("The draft shows no number: taking the next one, %s", number)
		}
	}
	if number == "" {
		logger.Printf("Work log stays %s: no invoice number found in sevDesk's list", log.Filename)
		return log
	}
	named := *log
	named.Filename = WorkLogName(from, number)
	logger.Printf("Work log named after invoice %s: %s", number, named.Filename)
	return &named
}

// WorkLogOnly makes the month's work log, and nothing in sevDesk.
func WorkLogOnly(cfg Config) (*pdfdoc.Document, error) {
	_, log, err := monthReport(cfg)
	return log, err
}

// monthReport is the month's report — the client's hours in it — and its work log: from the
// bookings given (Zeiterfassung's) if any, else from the Harvest API with its budgets. Before the
// sevDesk check, which is slower, so that an empty month stops early.
func monthReport(cfg Config) (*ReportData, *pdfdoc.Document, error) {
	month := cfg.Month
	if month.IsZero() {
		month = time.Now()
	}
	from := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.Local)
	report := &ReportData{PeriodFrom: from, PeriodTo: from.AddDate(0, 1, -1), ClientName: cfg.SevDesk.ClientName,
		Reference: cfg.SevDesk.ReferenceNum, Shared: cfg.Shared, Positions: cfg.Positions}
	own := cfg.Entries != nil
	var entries []Entry
	var err error
	if own {
		if report.ClientName == "" {
			return nil, nil, errors.New("no client: choose the invoice's client on Kunden")
		}
		if entries, err = cfg.Entries(report.PeriodFrom, report.PeriodTo); err != nil {
			return nil, nil, err
		}
		if len(entries) == 0 {
			return nil, nil, fmt.Errorf("no bookings for %q in %s in Zeiterfassung: %w", report.ClientName, from.Format("01/2006"), ErrNoHours)
		}
	} else {
		if cfg.Harvest.Token == "" {
			return nil, nil, fmt.Errorf("no Harvest API token: set harvest.token")
		}
		client := cfg.Harvest.Client
		if client == "" {
			client = cfg.SevDesk.ClientName
		}
		if client == "" {
			return nil, nil, fmt.Errorf("no client: set harvest.client or sevdesk.clientName")
		}
		if report.ClientName == "" {
			report.ClientName = client
		}
		who := ""
		if cfg.Harvest.Person != "" {
			who = ", " + cfg.Harvest.Person + "'s"
		}
		logger.Printf("Reading the time entries of %s%s for %s from the Harvest API...", client, who, from.Format("01/2006"))
		if entries, err = APIEntries(cfg.Harvest, client, cfg.Harvest.Person, report.PeriodFrom, report.PeriodTo); err != nil {
			return nil, nil, err
		}
		if cfg.Filter != nil {
			entries = slices.DeleteFunc(entries, func(e Entry) bool { return !cfg.Filter(e) })
			if len(entries) == 0 {
				return nil, nil, fmt.Errorf("no time entries of this invoice's projects for %q: %w", client, ErrNoHours)
			}
		}
	}
	var booked float64
	for _, e := range entries {
		booked += e.Hours
	}
	report.TotalHours = booked
	logger.Printf("Period: %s – %s, %d time entries, %.2f hours", report.PeriodFrom.Format("02.01.2006"), report.PeriodTo.Format("02.01.2006"), len(entries), booked)

	days := bookedDays(entries)
	short := days > 0 && booked < float64(days*hoursPerWorkday)
	where := "in Zeiterfassung"
	var account Company
	var over, ours []Budget
	if !own {
		// The budgets are a warning only: without them, the work log all the same.
		if budgets, err := APIBudgets(cfg.Harvest); err != nil {
			logger.Printf("Project budgets not checked: %v", err)
		} else {
			over = overBudget(budgets, entries, from, time.Now())
			ours = budgetsOf(budgets, entries, from, time.Now())
		}
		if cfg.Harvest.Company == "" || short || len(over) > 0 {
			if account, err = APICompany(cfg.Harvest); err != nil {
				return nil, nil, err
			}
		}
		where = "in Harvest, " + account.BaseURI + "/time"
	}
	if short {
		logger.Printf("WARNING: %.2f hours, fewer than %d days booked × %d h = %d h: check the time entries %s",
			booked, days, hoursPerWorkday, days*hoursPerWorkday, where)
	}
	// Beyond the budget is not billed: the draft takes what the budgets have room for.
	if in, beyond := Billable(entries, ours); beyond > 0 {
		logger.Printf("WARNING: %.2f h of %.2f h beyond the budget: not billable, the draft takes %.2f h", beyond, booked, in)
		report.TotalHours = in
	}
	if cfg.PerProject {
		report.Positions = projectPositions(entries, ours, cfg.Article)
	}
	for _, b := range over {
		logger.Printf("WARNING: %s", budgetWarning(b, account.BaseURI))
	}
	company := cfg.Harvest.Company
	if company == "" {
		company = account.Name
	}
	data, err := WorkLog(company, cfg.Harvest.Logo, report.PeriodFrom, report.PeriodTo, entries, ours)
	if err != nil {
		return nil, nil, fmt.Errorf("making the work log: %w", err)
	}
	log := &pdfdoc.Document{Filename: WorkLogName(from, ""), Data: data}
	logger.Printf("Work log: %s, %d KB", log.Filename, (len(data)+1023)/1024)
	return report, log, nil
}

// ErrAlreadyInvoiced is a report sevDesk already has an invoice for: same client, a Rechnungsdatum
// within its period.
var ErrAlreadyInvoiced = errors.New("sevDesk already has an invoice for this client and period")

// CreateDraft creates a sevDesk draft invoice from a report given directly — an uploaded Harvest
// PDF, its hours and period checked by hand — rather than found in the inbox. With SkipExisting
// it refuses a client and period sevDesk already has an invoice for.
func CreateDraft(cfg Config, report *ReportData) error {
	if cfg.SevDesk.ClientName != "" {
		report.ClientName = cfg.SevDesk.ClientName
	}
	if report.ClientName == "" {
		return errors.New("no client: set sevdesk.clientName in the settings")
	}
	if report.TotalHours <= 0 || report.PeriodFrom.IsZero() || report.PeriodTo.Before(report.PeriodFrom) {
		return fmt.Errorf("need hours and a period: %.2f h, %s – %s", report.TotalHours,
			report.PeriodFrom.Format("02.01.2006"), report.PeriodTo.Format("02.01.2006"))
	}
	logger.Printf("Draft for %s: %.2f h, %s – %s", report.ClientName, report.TotalHours,
		report.PeriodFrom.Format("02.01.2006"), report.PeriodTo.Format("02.01.2006"))
	if cfg.API != nil {
		if cfg.SkipExisting {
			if existing, err := cfg.API.Find(report); err != nil {
				return fmt.Errorf("checking sevDesk for an invoice there already, so none is made twice: %w", err)
			} else if existing != nil {
				return ErrAlreadyInvoiced
			}
		}
		invoice, err := cfg.API.Create(cfg.SevDesk, report)
		if err != nil {
			return fmt.Errorf("creating sevDesk invoice: %w", err)
		}
		logger.Printf("Draft %s made by sevDesk's API", invoice.Number)
		return nil
	}

	ctx, cancel := browser.NewContext(browser.WithGermanLocale())
	defer cancel()
	existing, loggedIn, err := alreadyInvoiced(ctx, cfg, report)
	if err != nil {
		return err
	}
	if existing != nil {
		return ErrAlreadyInvoiced
	}
	logger.Println("Creating sevDesk invoice...")
	if err := createInvoice(ctx, cfg.SevDesk, report, loggedIn); err != nil {
		return fmt.Errorf("creating sevDesk invoice: %w", err)
	}
	return nil
}

// alreadyInvoiced checks sevDesk for an invoice of the report's client and period, if
// SkipExisting asks for it: the one there is, if any, and whether that left the browser logged
// in. A check that fails stops the run: an invoice made twice is worse than one not made yet.
func alreadyInvoiced(ctx context.Context, cfg Config, report *ReportData) (existing *invoiceRow, loggedIn bool, err error) {
	if !cfg.SkipExisting {
		return nil, false, nil
	}
	logger.Println("Checking sevDesk for existing invoice...")
	existing, err = checkInvoiceExists(ctx, cfg.SevDesk, report.ClientName, report.PeriodFrom, report.PeriodTo)
	if err != nil {
		return nil, true, fmt.Errorf("checking sevDesk for an invoice there already, so none is made twice: %w", err)
	}
	if existing != nil {
		logger.Printf("Skipping: sevDesk already has an invoice for %s (%s – %s)",
			report.ClientName, report.PeriodFrom.Format("02.01.2006"), report.PeriodTo.Format("02.01.2006"))
	}
	return existing, true, nil
}

// Billable is the hours of the entries that their projects' budgets in hours have room for, and
// those beyond. What a budget had left before the month is what it has left now plus the
// month's own hours, which Harvest counts as spent already. A project without a budget in hours:
// all of its hours.
func Billable(entries []Entry, budgets []Budget) (in, beyond float64) {
	fits, over := billableByProject(entries, budgets)
	for id, h := range fits {
		in += h
		beyond += over[id]
	}
	return roundHours(in), roundHours(beyond)
}

// billableByProject is Billable by project: the hours each project's budget has room for, and
// those beyond it.
func billableByProject(entries []Entry, budgets []Budget) (fits, beyond map[int]float64) {
	month := map[int]float64{}
	for _, e := range entries {
		month[e.ProjectID] += e.Hours
	}
	fits, beyond = map[int]float64{}, map[int]float64{}
	capped := map[int]bool{}
	for _, b := range budgets {
		h, ours := month[b.ProjectID]
		if !ours || capped[b.ProjectID] || b.Cost() || b.By == "none" || b.Budget <= 0 {
			continue
		}
		capped[b.ProjectID] = true
		fit := min(h, max(0, b.Budget-b.Spent+h))
		fits[b.ProjectID] = fit
		beyond[b.ProjectID] = h - fit
	}
	for id, h := range month {
		if !capped[id] {
			fits[id] = h
		}
	}
	return fits, beyond
}

// projectPositions are a line per project, in the order first booked, with the hours billable;
// none with one project only — the invoice's one line.
func projectPositions(entries []Entry, budgets []Budget, article func(Entry) string) []Position {
	fits, _ := billableByProject(entries, budgets)
	var out []Position
	seen := map[int]bool{}
	for _, e := range entries {
		if seen[e.ProjectID] {
			continue
		}
		seen[e.ProjectID] = true
		no := ""
		if article != nil {
			no = article(e)
		}
		out = append(out, Position{Project: e.Project, ArticleNo: no, Hours: roundHours(fits[e.ProjectID])})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// roundHours is hours to the hundredth, as the reports have them.
func roundHours(h float64) float64 { return math.Round(h*100) / 100 }

// budgetsOf is the budgets of the entries' projects, as they stand now. A monthly budget's
// spending is this month's, as Harvest reports it: only for the month of now.
func budgetsOf(budgets []Budget, entries []Entry, month, now time.Time) []Budget {
	ours := map[int]bool{}
	for _, e := range entries {
		ours[e.ProjectID] = true
	}
	thisMonth := month.Year() == now.Year() && month.Month() == now.Month()
	var of []Budget
	for _, b := range budgets {
		if ours[b.ProjectID] && (!b.Monthly || thisMonth) {
			of = append(of, b)
		}
	}
	return of
}

// overBudget is the budgets of the entries' projects that are spent beyond.
func overBudget(budgets []Budget, entries []Entry, month, now time.Time) []Budget {
	var over []Budget
	for _, b := range budgetsOf(budgets, entries, month, now) {
		if b.Spent > b.Budget {
			over = append(over, b)
		}
	}
	return over
}

// budgetWarning is "the budget of project X exceeded: 1500.00 h of 1440.00 h spent, 60.00 h
// over", with the project's page in Harvest.
func budgetWarning(b Budget, harvestURL string) string {
	unit := " h"
	if b.Cost() {
		unit = ""
	}
	kind := "budget"
	if b.Monthly {
		kind = "monthly budget"
	}
	return fmt.Sprintf("the %s of project %s exceeded: %.2f%s of %.2f%s spent, %.2f%s over: see %s/projects/%d",
		kind, b.Project, b.Spent, unit, b.Budget, unit, b.Spent-b.Budget, unit, harvestURL, b.ProjectID)
}

// MonthReport is the month's hours in Harvest and their work log, for an invoice written here.
func MonthReport(cfg Config) (*ReportData, *pdfdoc.Document, error) { return monthReport(cfg) }
