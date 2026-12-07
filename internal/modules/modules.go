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
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	amazon "feed-my-accounting/internal/amazon"
	apple "feed-my-accounting/internal/apple"
	"feed-my-accounting/internal/archive"
	"feed-my-accounting/internal/browser"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	harvest "feed-my-accounting/internal/harvest"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/logins"
	mailreceipts "feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/pdfdoc"
	travelexpense "feed-my-accounting/internal/travelexpense"
	vodafone "feed-my-accounting/internal/vodafone"
)

var monthArgRegex = regexp.MustCompile(`^(0?[1-9]|1[0-2])/(20[0-9]{2})$`)

// must ends the program when a command failed, saying which.
func Must(command string, err error) {
	if err != nil {
		fmt.Fprintf(config.LogOut, "%s error: %v\n", command, err)
		os.Exit(1)
	}
}

// runTravelExpense makes the month's travel expense PDFs and sends them.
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

// travelConfig turns the YAML's travel-expense section into the module's: dates parsed, and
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
		Mail:             ledger.LedgerMail(cfg),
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

// workdays says which days are workdays, as the Reisekosten have them: Monday to Friday without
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

// parseRange reads YYYY-MM-DD dates; an empty to is the from day.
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

// findClient is the index of the client with this id, or else this name; -1 if none.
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

// checked is a run's error; without one, the month is noted as looked at by the job's source.
func Checked(cfg *config.Config, job string, month time.Time, err error) error {
	if err == nil {
		ledger.NoteChecked(cfg, ledger.SourceName(job), month)
	}
	return err
}

// appleConfig is the apple-invoice module's configuration, from the whole.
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

// runAppleInvoice sends the current month's Apple invoices, the month noted as looked at.
func RunAppleInvoice(cfg *config.Config) error {
	return Checked(cfg, "apple-invoice", time.Now(), apple.Run(AppleConfig(cfg)))
}

// mailReceiptsConfig is the mail-receipts module's configuration, from the whole.
func mailReceiptsConfig(cfg *config.Config) mailreceipts.Config {
	mr := cfg.MailReceipts
	return mailreceipts.Config{Mail: archive.BelegeMail(cfg), Rules: mr.Rules, Count: mr.Count, Folders: mr.Folders}
}

// runMailReceipts sends the current month's receipts of the further senders, each rule's month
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
		data, err := json.MarshalIndent(p, "", "  ")
		if err == nil {
			err = os.WriteFile(filepath.Join(cfg.Dir, ProposalsFile), data, 0o600)
		}
		if err != nil {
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

// mailReceipts collects the month's receipts of the further senders, and sends them if asked —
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

// liveView is where a run asks someone to take over a page — a captcha at Vodafone's login,
// say: the web interface's, set as it starts; nil on the command line, where nobody is asked.
var LiveView *browser.Live

// vodafoneBrowser is the folder beside the configuration where MeinVodafone's login stays.
const vodafoneBrowser = "feed-my-accounting-vodafone-browser"

// vodafoneConfig is the vodafone-invoice module's configuration, from the whole: with
// StayLoggedIn, its browser profile kept beside the configuration.
func VodafoneConfig(cfg *config.Config) vodafone.Config {
	profile := ""
	if cfg.Dir != "" && cfg.VodafoneInvoice.StayLoggedIn != nil && *cfg.VodafoneInvoice.StayLoggedIn {
		profile = filepath.Join(cfg.Dir, vodafoneBrowser)
	}
	return vodafone.Config{
		Mail:                archive.BelegeMail(cfg),
		Username:            cfg.VodafoneInvoice.Username,
		Password:            cfg.VodafoneInvoice.Password,
		FallbackToLastMonth: *cfg.VodafoneInvoice.FallbackToLastMonth,
		Profile:             profile,
		Live:                LiveView,
	}
}

// runVodafoneInvoice fetches and sends Vodafone's invoices, if the login gate lets it: never a
// second login in a month, nor within a week, from the schedule or the command line.
func RunVodafoneInvoice(cfg *config.Config) error {
	if err := logins.LoginGate(cfg, "vodafone", time.Now()); err != nil {
		return err
	}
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

// amazonConfig is the amazon-invoice module's configuration, from the whole: its browser profile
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
	if LiveView == nil {
		c.Ask = terminalAsk()
	}
	return c
}

// terminalAsk asks in the terminal the command runs in, the answer a line typed there; nil if
// it runs in none — cron, a script — where nobody is there to answer.
func terminalAsk() func(prompt string) (string, error) {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return nil
	}
	in := bufio.NewReader(os.Stdin)
	return func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		line, err := in.ReadString('\n')
		return strings.TrimSpace(line), err
	}
}

// runAmazonInvoice fetches and sends the invoices of last month's Amazon orders, if the login
// gate lets it, as Vodafone's.
func RunAmazonInvoice(cfg *config.Config) error {
	if err := logins.LoginGate(cfg, "amazon", time.Now()); err != nil {
		return err
	}
	return Checked(cfg, "amazon-invoice", amazon.FetchedMonth(time.Now()), logins.WithLogin(cfg, "amazon", func() error { return amazon.Run(AmazonConfig(cfg)) }))
}

// harvestConfig is the harvest-invoice module's configuration, from the whole.
func HarvestConfig(cfg *config.Config) harvest.Config {
	hc := harvestConfig(cfg)
	// The client chosen on Kunden: its name, position, article number and reference.
	if c, ok := cfg.InvoiceClient(); ok {
		hc.SevDesk.ClientName = c.Name
		hc.SevDesk.ProductName = c.Item
		hc.SevDesk.ProductNum = c.ArticleNo
		hc.SevDesk.ReferenceNum = c.BuyerRef
		if hc.SevDesk.ReferenceNum == "" {
			hc.SevDesk.ReferenceNum = c.OrderRef
		}
		hc.Harvest.Client = c.Harvest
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

// runHarvestInvoice makes the sevDesk draft for the month's hours in Harvest, and their work
// log; with logOnly just the work log.
func RunHarvestInvoice(cfg *config.Config, year int, month time.Month, logOnly bool) (*pdfdoc.Document, error) {
	hc := HarvestConfig(cfg)
	hc.Month = time.Date(year, month, 1, 0, 0, 0, 0, time.Local)
	if logOnly {
		return harvest.WorkLogOnly(hc)
	}
	doc, err := harvest.Run(hc)
	// The draft made, its work log not attached: the draft noted all the same.
	if err == nil || errors.Is(err, harvest.ErrNotAttached) {
		name := ""
		if doc != nil {
			name = doc.Filename
		}
		ledger.RecordDraft(cfg, hc.Month, name)
		// The work log kept beside the invoices, named after its own.
		if doc != nil {
			if aerr := archive.ArchiveInvoice(cfg.Archive, doc.Filename, doc.Data); aerr != nil {
				ledger.ArchiveLog.Printf("Copy failed: %v", aerr)
				err = errors.Join(err, fmt.Errorf("the draft is there; rclone: %w", aerr))
			}
		}
	}
	return doc, err
}

// harvestFromCommandLine is runHarvestInvoice with the work log saved in the current directory.
func HarvestFromCommandLine(cfg *config.Config, year int, month time.Month) error {
	log, err := RunHarvestInvoice(cfg, year, month, false)
	if log != nil {
		if werr := os.WriteFile(log.Filename, log.Data, 0o644); werr != nil {
			return errors.Join(err, werr)
		}
		fmt.Fprintf(config.LogOut, "Work log saved as %s\n", log.Filename)
	}
	return err
}

// slashMonth reads a month as the command line takes it, "11/2026"; empty is the current one.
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

// parseMonthArg is the month among the arguments, "11/2026"; the current one if none is.
func ParseMonthArg(args []string) (int, time.Month) {
	for _, arg := range args {
		if monthArgRegex.MatchString(arg) {
			parts := strings.Split(arg, "/")
			year, _ := strconv.Atoi(parts[1])
			m, _ := strconv.Atoi(parts[0])
			return year, time.Month(m)
		}
	}
	year, month, _ := time.Now().Date()
	return year, month
}
