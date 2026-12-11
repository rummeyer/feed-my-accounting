// Package main is the feed-my-accounting orchestrator.
// It combines travel expense reports, Apple invoice processing,
// and Vodafone invoice downloading into a single tool.
//
// Usage:
//
//	feed-my-accounting [--config path] [command] [args...]
//
// Commands:
//
//	all [M/YYYY]              Run all modules (default when no command given)
//	travel-expense [M/YYYY]   Generate and send monthly travel expense PDFs
//	amazon-invoice            Download a month's Amazon Business invoices (on its last day the current, else the previous) and send via email
//	apple-invoice             Fetch Apple invoice emails and send as PDFs
//	vodafone-invoice          Download Vodafone invoices and send via email
//	mail-receipts             Fetch the further senders' PDFs, by the rules set, and send them
//	harvest-invoice           Create sevDesk invoice from Harvest monthly report
//	serve                     Web interface on web.listen (default :8595)
package modules

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"feed-my-accounting/internal/amazon"
	"feed-my-accounting/internal/apple"
	"feed-my-accounting/internal/archive"
	"feed-my-accounting/internal/browser"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/harvest"
	"feed-my-accounting/internal/jsonfile"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/logins"
	"feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/pdfdoc"
	"feed-my-accounting/internal/sevdesk"
	"feed-my-accounting/internal/timesheet"
	"feed-my-accounting/internal/travelexpense"
	"feed-my-accounting/internal/vodafone"
)

var monthArgRegex = regexp.MustCompile(`^(0?[1-9]|1[0-2])/(20[0-9]{2})$`)

// RunTravelExpense makes the month's travel expense PDFs and sends them.
func RunTravelExpense(cfg *config.Config, year int, month time.Month) error {
	tc, err := TravelConfig(cfg)
	if err != nil {
		return err
	}
	if err := travelexpense.Run(tc, year, month); err != nil {
		return err
	}
	ledger.NoteChecked(cfg, ledger.JobSources["travel-expense"], time.Date(year, month, 1, 0, 0, 0, 0, time.Local))
	return nil
}

// TravelConfig turns the YAML's travel-expense section into the module's: dates parsed, and
// assignments pointing at their client.
func TravelConfig(cfg *config.Config) (travelexpense.Config, error) {
	te := cfg.TravelExpense
	if cfg.Staff.Current == "" {
		return travelexpense.Config{}, errors.New("travel-expense: no employee for the PDF's Lieferant: add one under Einstellungen › Mitarbeiter (staff.names)")
	}
	clients := make([]travelexpense.Client, len(te.Clients))
	for i, c := range te.Clients {
		clients[i] = travelexpense.Client{
			ID: c.ID, Name: c.Name, From: c.From, To: c.To,
			Reason: c.Reason, Distance: c.Distance, Country: c.Country, Province: c.Province,
			MealDay: c.MealDay, MealFullDay: c.MealFullDay, MealTravelDay: c.MealTravelDay,
			Lodging: c.Lodging,
		}
	}
	for _, c := range te.Clients {
		if code := strings.ToUpper(strings.TrimSpace(c.Country)); code != "" {
			if _, known := travelexpense.Countries[code]; !known {
				return travelexpense.Config{}, fmt.Errorf("travel-expense: client %q: country %q unknown, use an ISO code such as DE, AT, US", c.Name, c.Country)
			}
		}
	}
	tc := travelexpense.Config{
		Mail:             archive.BelegeMail(cfg), // stored and to Paperless as the other receipts
		Employee:         cfg.Staff.Current,
		Clients:          clients,
		ChristmasWeekOff: te.ChristmasWeekOff,
		InlandRates:      travelexpense.MealRates{Day: te.MealRates.Day, FullDay: te.MealRates.FullDay, TravelDay: te.MealRates.TravelDay},
		InlandLodging:    te.LodgingRate,
	}
	for _, b := range te.Blocked {
		from, to, err := ParseRange(b.From, b.To)
		if err != nil {
			return tc, fmt.Errorf("travel-expense.blocked: %w", err)
		}
		tc.Blocked = append(tc.Blocked, travelexpense.BlockedRange{From: from, To: to, Note: b.Note})
	}
	for _, a := range te.Assignments {
		from, to, err := ParseRange(a.From, a.To)
		if err != nil {
			return tc, fmt.Errorf("travel-expense.assignments: %w", err)
		}
		client := FindClient(te.Clients, a.Client)
		if client < 0 {
			return tc, fmt.Errorf("travel-expense.assignments: no client %q", a.Client)
		}
		tc.Assignments = append(tc.Assignments, travelexpense.Assignment{
			Client: client, From: from, To: to, Overnight: a.Overnight, Hotel: a.Hotel, NightFlight: a.NightFlight, Note: a.Note,
		})
	}
	return tc, nil
}

// Workdays says which days are workdays, as the Reisekosten have them: Monday to Friday without
// the public holidays at home, the blocked days and, when off, the Christmas week.
func Workdays(cfg *config.Config) func(time.Time) bool {
	te := cfg.TravelExpense
	tc := travelexpense.Config{ChristmasWeekOff: te.ChristmasWeekOff}
	for _, c := range te.Clients {
		tc.Clients = append(tc.Clients, travelexpense.Client{Country: c.Country, Province: c.Province})
	}
	for _, b := range te.Blocked {
		if from, to, err := ParseRange(b.From, b.To); err == nil {
			tc.Blocked = append(tc.Blocked, travelexpense.BlockedRange{From: from, To: to})
		}
	}
	return tc.Workdays()
}

// ParseRange reads YYYY-MM-DD dates; an empty to is the from day.
func ParseRange(from, to string) (time.Time, time.Time, error) {
	f, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return f, f, fmt.Errorf("date %q: want YYYY-MM-DD", from)
	}
	if to == "" {
		return f, f, nil
	}
	t, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return f, t, fmt.Errorf("date %q: want YYYY-MM-DD", to)
	}
	if t.Before(f) {
		return f, t, fmt.Errorf("%s to %s: ends before it starts", from, to)
	}
	return f, t, nil
}

// FindClient is the index of the client with this id, or else this name; -1 if none.
func FindClient(clients []config.Client, key string) int {
	for i, c := range clients {
		if c.ID == key {
			return i
		}
	}
	for i, c := range clients {
		if strings.EqualFold(c.Name, key) {
			return i
		}
	}
	return -1
}

// Checked is a run's error; without one, the month is noted as looked at by the job's source.
func Checked(cfg *config.Config, job string, month time.Time, err error) error {
	if err == nil {
		ledger.NoteChecked(cfg, ledger.SourceName(job), month)
	}
	return err
}

// AppleConfig is the apple-invoice module's configuration, from the whole.
func AppleConfig(cfg *config.Config) apple.Config {
	return apple.Config{
		Mail: archive.BelegeMail(cfg),
		Filter: apple.FilterConfig{
			Count:   cfg.AppleInvoice.Filter.Count,
			Subject: cfg.AppleInvoice.Filter.Subject,
			From:    cfg.AppleInvoice.Filter.From,
			Folders: cfg.AppleInvoice.Filter.Folders,
		},
	}
}

// RunAppleInvoice sends the current month's Apple invoices, the month noted as looked at.
func RunAppleInvoice(cfg *config.Config) error {
	return Checked(cfg, "apple-invoice", time.Now(), apple.Run(AppleConfig(cfg)))
}

// mailReceiptsConfig is the mail-receipts module's configuration, from the whole.
func mailReceiptsConfig(cfg *config.Config) mailreceipts.Config {
	mr := cfg.MailReceipts
	return mailreceipts.Config{Mail: archive.BelegeMail(cfg), Rules: mr.Rules, Count: mr.Count, Folders: mr.Folders}
}

// RunMailReceipts sends the current month's receipts of the further senders, each rule's month
// noted as looked at — and looks for senders not known yet, to be proposed as rules.
func RunMailReceipts(cfg *config.Config) error {
	err := MailReceipts(cfg, time.Now(), true, nil)
	if _, perr := ScanProposals(cfg); perr != nil {
		mailreceipts.Logf("Looking for new senders: %v", perr)
	}
	return err
}

// ProposalsFile is where the senders proposed are kept, beside the configuration.
const ProposalsFile = "feed-my-accounting-proposals.json"

// proposalMonths is how far back new senders are looked for.
const proposalMonths = 6

// Proposed are the senders found last, and when.
type Proposed struct {
	At        time.Time               `json:"at"`
	Proposals []mailreceipts.Proposal `json:"proposals"`
}

// ScanProposals looks through the folders of the further invoices — every mailbox, the last
// proposalMonths months — for senders of PDFs not known yet, and keeps them beside the
// configuration. The mailboxes' own domains are never proposed.
func ScanProposals(cfg *config.Config) (Proposed, error) {
	mc := mailReceiptsConfig(cfg)
	mails, err := email.ScanPDFSenders(mc.Mail, mc.Folders, time.Now().AddDate(0, -proposalMonths, 0))
	if err != nil {
		return Proposed{}, err
	}
	rules := append(append([]mailreceipts.Rule{}, cfg.MailReceipts.Rules...), cfg.InvoiceMails.Rules...)
	var own []string
	for _, u := range append([]string{mc.Mail.Username}, mailboxUsers(mc.Mail)...) {
		if at := strings.LastIndex(u, "@"); at >= 0 {
			own = append(own, u[at+1:])
		}
	}
	p := Proposed{At: time.Now(), Proposals: mailreceipts.Propose(mails, rules, cfg.MailReceipts.Ignored, own)}
	if cfg.Dir != "" {
		if err := jsonfile.Write(filepath.Join(cfg.Dir, ProposalsFile), p); err != nil {
			return p, err
		}
	}
	mailreceipts.Logf("Looking for new senders: %d proposed", len(p.Proposals))
	return p, nil
}

// mailboxUsers are the further mailboxes' logins.
func mailboxUsers(m email.MailConfig) []string {
	var out []string
	for _, b := range m.Mailboxes {
		out = append(out, b.Username)
	}
	return out
}

// MailReceipts collects the month's receipts of the further senders, and sends them if asked —
// each rule's month noted as looked at; found, if given, gets them all.
func MailReceipts(cfg *config.Config, month time.Time, send bool, found *[]email.Attachment) error {
	mc := mailReceiptsConfig(cfg)
	receipts, err := mailreceipts.Collect(mc, month)
	for _, r := range receipts {
		if found != nil {
			*found = append(*found, r.Files...)
		}
		if !send {
			continue
		}
		if err := mailreceipts.Send(mc, []mailreceipts.Receipts{r}); err != nil {
			return err
		}
		ledger.NoteChecked(cfg, r.Rule.Name, month)
	}
	return err
}

// LiveView is where a run asks someone to take over a page — a captcha at Vodafone's login,
// say: the web interface's, set as it starts; nil on the command line, where nobody is asked.
var LiveView *browser.Live

// vodafoneBrowser is the folder beside the configuration where MeinVodafone's login stays.
const vodafoneBrowser = "feed-my-accounting-vodafone-browser"

// VodafoneConfig is the vodafone-invoice module's configuration, from the whole: with
// StayLoggedIn, its browser profile kept beside the configuration.
func VodafoneConfig(cfg *config.Config) vodafone.Config {
	profile := ""
	if cfg.Dir != "" && cfg.VodafoneInvoice.StayLoggedIn != nil && *cfg.VodafoneInvoice.StayLoggedIn {
		profile = filepath.Join(cfg.Dir, vodafoneBrowser)
	}
	return vodafone.Config{
		Mail:     archive.BelegeMail(cfg),
		Username: cfg.VodafoneInvoice.Username,
		Password: cfg.VodafoneInvoice.Password,
		Profile:  profile,
		Live:     LiveView,
	}
}

// RunVodafoneInvoice fetches and sends Vodafone's invoices.
func RunVodafoneInvoice(cfg *config.Config) error {
	return Checked(cfg, "vodafone-invoice", time.Now(), logins.WithLogin(cfg, "vodafone", func() error { return vodafone.Run(VodafoneConfig(cfg)) }))
}

// amazonBrowser is the folder beside the configuration where Amazon's login stays, and the
// device its one-time code was given on.
const amazonBrowser = "feed-my-accounting-amazon-browser"

// AmazonProfile is Amazon's browser profile, beside the configuration; empty without one.
func AmazonProfile(cfg *config.Config) string {
	if cfg.Dir == "" {
		return ""
	}
	return filepath.Join(cfg.Dir, amazonBrowser)
}

// AmazonConfig is the amazon-invoice module's configuration, from the whole: its browser profile
// kept beside the configuration, to stay logged in.
func AmazonConfig(cfg *config.Config) amazon.Config {
	profile := AmazonProfile(cfg)
	c := amazon.Config{
		Mail:     archive.BelegeMail(cfg),
		Username: cfg.AmazonInvoice.Username,
		Password: cfg.AmazonInvoice.Password,
		Profile:  profile,
		Live:     LiveView,
	}
	return c
}

// RunAmazonInvoice fetches and sends the invoices of last month's Amazon orders.
func RunAmazonInvoice(cfg *config.Config) error {
	return Checked(cfg, "amazon-invoice", amazon.FetchedMonth(time.Now()), logins.WithLogin(cfg, "amazon", func() error { return amazon.Run(AmazonConfig(cfg)) }))
}

// HarvestConfig is the harvest-invoice module's configuration, from the whole.
func HarvestConfig(cfg *config.Config) harvest.Config {
	hc := harvestConfig(cfg)
	// The client chosen on Kunden: its name, position, article number and reference.
	if c, ok := cfg.InvoiceClient(); ok {
		hc.SevDesk.ClientName = c.Name
		hc.SevDesk.ProductName = c.Item
		hc.SevDesk.ProductNum = c.ArticleNo
		hc.SevDesk.ReferenceNum = c.OrderRef
	}
	if cfg.FromTimesheet() {
		hc.Entries = timesheetEntries(cfg)
	}
	// With sevDesk's API: the draft made and found there, the browser for the work log only.
	if cfg.Accounting.Provider == config.ProviderSevdeskAPI && cfg.Accounting.Sevdesk.Token != "" {
		hc.API = sevdesk.Drafter{Client: sevdesk.New(cfg.Accounting.Sevdesk.Token)}
	}
	return hc
}

func harvestConfig(cfg *config.Config) harvest.Config {
	return harvest.Config{
		SkipExisting: *cfg.HarvestInvoice.SkipExisting,
		Harvest: harvest.HarvestAPI{
			Token:     cfg.HarvestInvoice.Harvest.Token,
			AccountID: cfg.HarvestInvoice.Harvest.AccountID,
			Client:    cfg.HarvestInvoice.Harvest.Client,
			Person:    cfg.Staff.Current,
			Logo:      cfg.LogoPath(),
			Company:   cfg.Company.Name,
		},
		SevDesk: harvest.SevDeskConfig{
			Username:     cfg.HarvestInvoice.SevDesk.Username,
			Password:     cfg.HarvestInvoice.SevDesk.Password,
			ClientName:   cfg.HarvestInvoice.SevDesk.ClientName,
			ProductName:  cfg.HarvestInvoice.SevDesk.ProductName,
			ProductNum:   cfg.HarvestInvoice.SevDesk.ProductNum,
			ReferenceNum: cfg.HarvestInvoice.SevDesk.ReferenceNum,
		},
	}
}

// RunHarvestInvoice makes the sevDesk drafts for the month's hours, and their work logs; with
// logOnly just the work logs.
func RunHarvestInvoice(cfg *config.Config, year int, month time.Month, logOnly bool) ([]*pdfdoc.Document, error) {
	m := time.Date(year, month, 1, 0, 0, 0, 0, time.Local)
	docs, _, err := monthInvoices(cfg, m, logOnly)
	return docs, err
}

// docsOf is a document as a list: none of none.
func docsOf(doc *pdfdoc.Document) []*pdfdoc.Document {
	if doc == nil {
		return nil
	}
	return []*pdfdoc.Document{doc}
}

// RunHarvestDraft is the month's drafts in sevDesk, saying too whether one is new: from
// Zeiterfassung one per client and order number, from Harvest the invoice client's one.
func RunHarvestDraft(cfg *config.Config, year int, month time.Month) ([]*pdfdoc.Document, bool, error) {
	return monthInvoices(cfg, time.Date(year, month, 1, 0, 0, 0, 0, time.Local), false)
}

// oneInvoice is one of the month's invoices: its name in the log, its run's configuration, its
// ledger id, and its bookings in Zeiterfassung (from Harvest: none).
type oneInvoice struct {
	label    string
	hc       harvest.Config
	id       string
	bookings []timesheet.Entry
}

// monthInvoices are the month's invoices — a draft each, or with logOnly the work logs only: per
// client and order number, from Zeiterfassung or Harvest alike. One failing stops not the others.
func monthInvoices(cfg *config.Config, month time.Time, logOnly bool) ([]*pdfdoc.Document, bool, error) {
	from := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.Local)
	to := from.AddDate(0, 1, -1)
	base := HarvestConfig(cfg)
	base.Month = from
	var invoices []oneInvoice
	label := func(name, ref string) string {
		if ref != "" {
			return name + " (" + ref + ")"
		}
		return name
	}
	switch {
	case base.API == nil:
		// sevDesk's pages find an invoice by client and month only, and take one line: the
		// invoice client's one invoice there, as ever.
		invoices = append(invoices, oneInvoice{label(base.SevDesk.ClientName, ""), base, "", nil})
	case cfg.FromTimesheet():
		groups, err := invoiceGroups(cfg, from, to)
		if err != nil {
			return nil, false, err
		}
		if len(groups) == 0 {
			return nil, false, fmt.Errorf("no bookings in Zeiterfassung in %s: %w", from.Format("01/2006"), harvest.ErrNoHours)
		}
		for _, g := range groups {
			invoices = append(invoices, oneInvoice{label(g.Client.Name, g.Ref), harvestConfigOf(cfg, g, from), g.key(), g.Entries})
		}
	default:
		if base.Harvest.Token == "" {
			return nil, false, errors.New("no Harvest API token: set harvest.token")
		}
		groups, err := harvestGroups(cfg, base, from, to)
		if err != nil {
			return nil, false, err
		}
		if len(groups) == 0 {
			return nil, false, fmt.Errorf("no time entries in Harvest of a client on Kunden in %s: %w", from.Format("01/2006"), harvest.ErrNoHours)
		}
		for _, g := range groups {
			id := strings.Trim(g.Client.ID+"-"+g.Ref, "-")
			invoices = append(invoices, oneInvoice{label(g.Client.Name, g.Ref), harvestConfigOfGroup(cfg, g, from), id, nil})
		}
	}
	if len(invoices) > 1 {
		harvest.Logf("%d invoices this month: per client and order number", len(invoices))
	} else {
		invoices[0].id = "" // the month's one, as ever
	}
	var docs []*pdfdoc.Document
	var errs []error
	created, empty := false, 0
	for _, in := range invoices {
		var doc *pdfdoc.Document
		var err error
		if logOnly {
			doc, err = harvest.WorkLogOnly(in.hc)
			// Without an invoice's number to tell them apart: the client's, and order number.
			if doc != nil && len(invoices) > 1 {
				doc.Filename = strings.TrimSuffix(doc.Filename, ".pdf") + "_" + fileSafe(in.id) + ".pdf"
			}
		} else {
			var made bool
			doc, made, err = harvest.RunNew(in.hc)
			created = created || made
			if err == nil || errors.Is(err, harvest.ErrNotAttached) {
				err = errors.Join(err, keepDraft(cfg, from, doc, in.id, in.bookings))
			}
		}
		if doc != nil {
			docs = append(docs, doc)
		}
		// One without hours of several — its entries gone since they were read —: logged, not
		// the month's "no hours", which the others' invoices are not.
		if errors.Is(err, harvest.ErrNoHours) {
			empty++
			if len(invoices) > 1 {
				harvest.Logf("%s: %v", in.label, err)
				continue
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", in.label, err))
		}
	}
	if empty == len(invoices) && len(invoices) > 1 {
		return docs, created, fmt.Errorf("no hours on any of the month's invoices: %w", harvest.ErrNoHours)
	}
	return docs, created, errors.Join(errs...)
}

// fileSafe is s fit for a file's name: letters, digits, - and _ only.
func fileSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, s)
}

// keepDraft notes a draft made — or there already — in the ledger, locks its bookings in
// Zeiterfassung (from Harvest: none given, the invoice client's), and keeps its work log beside the
// invoices.
func keepDraft(cfg *config.Config, month time.Time, doc *pdfdoc.Document, id string, bookings []timesheet.Entry) error {
	name := ""
	if doc != nil {
		name = doc.Filename
	}
	ledger.RecordDraftFor(cfg, month, name, id)
	what := "Entwurf " + month.Format("01/2006")
	var merr error
	if bookings != nil {
		ids := make(map[string]bool, len(bookings))
		for _, e := range bookings {
			ids[e.ID] = true
		}
		merr = timesheet.Of(cfg.Dir).MarkBilled(ids, what)
	} else {
		merr = MarkInvoiced(cfg, month, what)
	}
	if merr != nil {
		ledger.ArchiveLog.Printf("WARNING: Zeiterfassung: %v", merr)
	}
	// The work log kept beside the invoices, named after its own.
	if doc != nil {
		if aerr := archive.ArchiveInvoice(cfg.Archive, doc.Filename, doc.Data); aerr != nil {
			ledger.ArchiveLog.Printf("Copy failed: %v", aerr)
			return fmt.Errorf("the draft is there; rclone: %w", aerr)
		}
	}
	return nil
}

// SlashMonth reads a month as the command line takes it, "11/2026"; empty is the current one.
func SlashMonth(s string) (int, time.Month, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		now := time.Now()
		return now.Year(), now.Month(), nil
	}
	if !monthArgRegex.MatchString(s) {
		return 0, 0, fmt.Errorf("month %q: want M/YYYY, e.g. 11/2026", s)
	}
	parts := strings.Split(s, "/")
	year, _ := strconv.Atoi(parts[1])
	m, _ := strconv.Atoi(parts[0])
	return year, time.Month(m), nil
}
