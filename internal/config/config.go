package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"feed-my-accounting/internal/email"
	mailreceipts "feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/naming"

	"gopkg.in/yaml.v3"
)

// ---------------------------------------------------------------------------
// Config structs (YAML-facing)
// ---------------------------------------------------------------------------

// Client represents a client with trip details used by the travel-expense module.
type Client struct {
	ID       string `yaml:"id"`
	Name     string `yaml:"name"`
	From     string `yaml:"from"`
	To       string `yaml:"to"`
	Reason   string `yaml:"reason"`
	Distance int    `yaml:"distance"`           // one-way distance in km
	Country  string `yaml:"country,omitempty"`  // ISO 3166 code, default DE: whose public holidays count
	Province string `yaml:"province,omitempty"` // German state abbreviation (e.g., "BW", "BY"), Germany only

	// Meal allowance in EUR; empty for the inland rates (mealRates).
	MealDay       float64 `yaml:"mealDay,omitempty"`       // day trip, more than 8 hours
	MealFullDay   float64 `yaml:"mealFullDay,omitempty"`   // a full day away, overnight trips
	MealTravelDay float64 `yaml:"mealTravelDay,omitempty"` // arrival or departure day
	// Flat rate for a night without a hotel invoice; empty for the inland one (lodgingRate).
	Lodging float64 `yaml:"lodging,omitempty"`

	// For the customer invoice: the client's address, who gets the invoice, its tax ID and its
	// references, and what is invoiced — the position, its price per hour, the days to pay.
	Street      string  `yaml:"street,omitempty"`
	Zip         string  `yaml:"zip,omitempty"`
	City        string  `yaml:"city,omitempty"`
	Email       string  `yaml:"email,omitempty"`    // the invoice goes there
	CC          string  `yaml:"cc,omitempty"`       // and in copy there, several with commas
	VATID       string  `yaml:"vatId,omitempty"`    // USt-IdNr.
	BuyerRef    string  `yaml:"buyerRef,omitempty"` // read only: now the order number of the invoice details
	OrderRef    string  `yaml:"orderRef,omitempty"` // the client's order number (BT-13)
	ArticleNo   string  `yaml:"articleNo,omitempty"`
	Item        string  `yaml:"item,omitempty"`     // the position's name: "Beratung"
	ItemText    string  `yaml:"itemText,omitempty"` // beneath it, more lines
	Rate        float64 `yaml:"rate,omitempty"`     // net EUR per hour
	PaymentDays int     `yaml:"paymentDays,omitempty"`
	Harvest     string  `yaml:"harvest,omitempty"` // read only: now harvest-invoice.harvest.client
}

// DateRange is days from From to To (YYYY-MM-DD), inclusive; To empty for one day.
type DateRange struct {
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to,omitempty" json:"to"`
	Note string `yaml:"note,omitempty" json:"note"`
}

// Assignment gives a date range to one client, by its id or name: as day trips, or overnight.
type Assignment struct {
	Client    string `yaml:"client" json:"client"`
	From      string `yaml:"from" json:"from"`
	To        string `yaml:"to,omitempty" json:"to"`
	Overnight bool   `yaml:"overnight,omitempty" json:"overnight"`
	Hotel     bool   `yaml:"hotel,omitempty" json:"hotel"` // the nights have a hotel invoice: no flat rate
	// The flight home goes through the night before the day of arrival: no flat rate for it.
	NightFlight bool   `yaml:"nightFlight,omitempty" json:"nightFlight"`
	Note        string `yaml:"note,omitempty" json:"note"`
}

// MealRates are the meal allowance rates in EUR; zero for the legal German ones.
type MealRates struct {
	Day       float64 `yaml:"day,omitempty"`       // day trip, more than 8 hours: 14
	FullDay   float64 `yaml:"fullDay,omitempty"`   // a full day away: 28
	TravelDay float64 `yaml:"travelDay,omitempty"` // arrival or departure day: 14
}

// TravelExpenseConfig is the travel-expense module's: the clients, their days and rates.
type TravelExpenseConfig struct {
	Employee         string       `yaml:"employee,omitempty"`    // until 1.10: now staff.current, moved there on reading
	MealRates        MealRates    `yaml:"mealRates,omitempty"`   // inland rates, for clients without their own
	LodgingRate      float64      `yaml:"lodgingRate,omitempty"` // inland flat rate for a night; empty: the legal 20
	Clients          []Client     `yaml:"clients"`
	ChristmasWeekOff *bool        `yaml:"christmasWeekOff,omitempty"` // default: true
	Blocked          []DateRange  `yaml:"blocked,omitempty"`          // vacation and other days off
	Assignments      []Assignment `yaml:"assignments,omitempty"`      // days given to a client explicitly
}

// ScheduleEntry runs a job on a cron schedule while the web interface runs: travel-expense,
// amazon-invoice, apple-invoice, vodafone-invoice, mail-receipts, harvest-invoice or invoice-mails.
type ScheduleEntry struct {
	Job     string `yaml:"job" json:"job"`
	Cron    string `yaml:"cron" json:"cron"` // minute hour day month weekday, as in crontab
	Enabled bool   `yaml:"enabled" json:"enabled"`
}

// WebConfig is the web interface's: where it listens, whether it answers the home network
// only, and an optional password asked for by the browser (HTTP basic auth, any user name).
type WebConfig struct {
	Listen   string `yaml:"listen,omitempty"`
	HomeOnly *bool  `yaml:"homeOnly,omitempty"` // default: true
	// Password is the page's one password of before 1.13, asked by HTTP basic auth: on starting,
	// it becomes the selected employee's login.
	Password string `yaml:"password,omitempty"`
	// ProxyToken is what a reverse proxy outside the home network's addresses — Caddy in Docker,
	// say — sends in X-Proxy-Token to have its X-Forwarded-For believed. Empty: none such.
	ProxyToken string `yaml:"proxyToken,omitempty"`
}

// homeOnly says whether only the home network may reach the web interface: unless switched off.
func (w WebConfig) OnlyAtHome() bool { return w.HomeOnly == nil || *w.HomeOnly }

// MailFilterConfig finds a module's emails: in the inbox first, then where they may have been
// filed away.
type MailFilterConfig struct {
	Count   int      `yaml:"count"`   // how many of the month's emails to scan at the most, in each folder
	From    string   `yaml:"from"`    // sender domains, comma-separated
	Subject string   `yaml:"subject"` // Anthropic: the subject's start; Apple: the whole subject
	Folders []string `yaml:"folders"` // searched in this order
}

// ArchiveConfig is the storage the receipts and invoices are copied to, with rclone: Remote is the
// rclone remote set up for it (`rclone config`: iCloud Drive, Google Drive, OneDrive, WebDAV, …),
// Folder where in it the receipts go, {YYYY} and {MM} standing for the receipt's year and month.
type ArchiveConfig struct {
	Enabled bool   `yaml:"enabled"` // rclone used: for the receipts mailed, the work logs, the invoices
	Remote  string `yaml:"remote,omitempty"`
	Folder  string `yaml:"folder,omitempty"` // default "Belege/{YYYY}/{MM}"
	// InvoiceFolder is where the work log of each invoice goes, named after it —
	// 11_2026_Rechnung_0203_WorkLog.pdf — {YYYY} the invoice's year; empty: it is not kept.
	InvoiceFolder string `yaml:"invoiceFolder,omitempty"`
}

// PaperlessConfig is the Paperless-ngx the receipts and invoices are uploaded to: URL its address,
// http://nas:8000, Token an API token of the user they belong to, Tags given each receipt and
// InvoiceTags each invoice — Firma, for a workflow there to file them by.
type PaperlessConfig struct {
	Enabled     bool     `yaml:"enabled"` // Paperless used: for the receipts mailed, the invoices
	URL         string   `yaml:"url,omitempty"`
	Token       string   `yaml:"token,omitempty"`
	Tags        []string `yaml:"tags,omitempty"`
	InvoiceTags []string `yaml:"invoiceTags,omitempty"`
}

// AccountingConfig is where the bookkeeping is done: sevDesk — receipts mailed to its Autobox,
// the customer's invoice drafted on its pages — or DATEV, by mail to the client's addresses for
// Belege online or by its APIs. Empty: sevDesk, as before.
type AccountingConfig struct {
	Provider  string          `yaml:"provider,omitempty"` // "sevdesk", "sevdesk-api", "datev-mail" or "datev" (the APIs)
	Autobox   string          `yaml:"autobox,omitempty"`  // sevDesk's: where its receipts are mailed
	DatevMail DatevMailConfig `yaml:"datevMail,omitempty"`
	// ReceiptsCopy sends the receipts mailed in copy to the company's e-mail too; off by default.
	ReceiptsCopy bool `yaml:"receiptsCopy,omitempty"`
	// InvoiceCopy sends the invoice written here in copy to the company's e-mail; nil: yes.
	InvoiceCopy *bool `yaml:"invoiceCopy,omitempty"`
	// Sevdesk is sevDesk's API, in its Pro plan: receipts it can read booked as vouchers, each on
	// its booking account, rather than mailed to the Autobox.
	Sevdesk SevdeskAPIConfig `yaml:"sevdesk,omitempty"`
}

// SevdeskAPIConfig is sevDesk's API token and the booking accounts (DATEV account numbers, SKR03
// or SKR04 as the books keep them) the receipts read go to. A receipt with no account set is
// mailed to the Autobox as before.
type SevdeskAPIConfig struct {
	Token          string `yaml:"token,omitempty"`
	VodafoneMobile string `yaml:"vodafoneMobile,omitempty"` // Vodafone's mobile invoices: 6805 Mobilfunk in SKR04, say
	VodafoneCable  string `yaml:"vodafoneCable,omitempty"`  // Vodafone's cable invoices: internet and landline
	Apple          string `yaml:"apple,omitempty"`          // Apple's invoices: 6837 Software in SKR04, say
	Amazon         string `yaml:"amazon,omitempty"`         // Amazon Business's, if one account fits them all
	// The travel expenses made here, filed with their totals as they are known, not read:
	// 6668, 6664 and 6660 in SKR04 for an employee's, say.
	Mileage string `yaml:"mileage,omitempty"` // Kilometergelderstattung
	Meals   string `yaml:"meals,omitempty"`   // Verpflegungsmehraufwand
	Lodging string `yaml:"lodging,omitempty"` // Übernachtungspauschale
	// Bank are the rules for the bank's transactions without a receipt — taxes, social
	// insurance, salaries: each booked by a voucher on its account, made and paid at once.
	Bank []BankRule `yaml:"bank,omitempty"`
}

// BankRule books a bank transaction whose payee or purpose has one of its words on an account:
// "UMS.ST" on 3820, say. Account is the booking account's number or, on sevDesk's bookkeeping
// 1.0, a category's name.
type BankRule struct {
	Name    string `yaml:"name"`
	Match   string `yaml:"match"` // words, several with commas: any of them
	Account string `yaml:"account"`
	Off     bool   `yaml:"off,omitempty"`
}

// Words are the rule's words, lower-cased.
func (r BankRule) Words() []string {
	var out []string
	for _, w := range strings.Split(r.Match, ",") {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// DatevMailConfig are the client's addresses at DATEV Unternehmen online, Belege online: the
// receipts go to the one for invoices received, the invoices written here to the one for those
// sent.
type DatevMailConfig struct {
	Incoming string `yaml:"incoming,omitempty"` // Rechnungseingang
	Outgoing string `yaml:"outgoing,omitempty"` // Rechnungsausgang
}

// The providers by name.
const (
	ProviderDatev     = "datev"
	ProviderDatevMail = "datev-mail"
	// ProviderSevdeskAPI is sevDesk with its API (the Pro plan): the receipts read filed as
	// drafts on their booking accounts, the others mailed to the Autobox.
	ProviderSevdeskAPI = "sevdesk-api"
)

// UsesDatev says the books are in DATEV: by mail or by its APIs — the customer invoice then
// written here, sevDesk's ways off.
func (c *Config) UsesDatev() bool {
	return c.Accounting.Provider == ProviderDatev || c.Accounting.Provider == ProviderDatevMail
}

// DatevByMail says DATEV is reached by mail, to the client's addresses for Belege online.
func (c *Config) DatevByMail() bool { return c.Accounting.Provider == ProviderDatevMail }

// ReceiptsTo is where the receipts are mailed: sevDesk's Autobox, or with DATEV by mail the
// client's address for invoices received.
func (c *Config) ReceiptsTo() string {
	if c.DatevByMail() {
		return c.Accounting.DatevMail.Incoming
	}
	return c.Accounting.Autobox
}

// ReceiptsCopyTo is whom the receipts mailed go to in copy: the company's e-mail, if ticked.
func (c *Config) ReceiptsCopyTo() string {
	if c.Accounting.ReceiptsCopy {
		return strings.TrimSpace(c.Company.Email)
	}
	return ""
}

// InvoiceCopyTo is whom the invoice written here goes to in copy: the company's e-mail, unless
// unticked.
func (c *Config) InvoiceCopyTo() string {
	if c.Accounting.InvoiceCopy == nil || *c.Accounting.InvoiceCopy {
		return strings.TrimSpace(c.Company.Email)
	}
	return ""
}

// receiptsAddresses takes mail.to and mail.cc of before 2.0, where the receipts went: the
// recipient as the Autobox, a copy to the company's e-mail as the tick for it. A copy elsewhere
// has no place: dropped.
func receiptsAddresses(cfg *Config) {
	if to := strings.TrimSpace(cfg.Mail.To); to != "" && cfg.Accounting.Autobox == "" {
		cfg.Accounting.Autobox = to
	}
	// The copy to me: to the company's e-mail. One not set yet takes the copy's address.
	if cc := strings.TrimSpace(cfg.Mail.CC); cc != "" {
		if strings.TrimSpace(cfg.Company.Email) == "" {
			cfg.Company.Email = cc
		}
		if strings.EqualFold(cc, strings.TrimSpace(cfg.Company.Email)) {
			cfg.Accounting.ReceiptsCopy = true
		}
	}
	cfg.Mail.To, cfg.Mail.CC = "", ""
}

// DraftPush says whether a new draft made by the schedule is told by a push.
func (c *Config) DraftPush() bool {
	return c.HarvestInvoice.DraftPush == nil || *c.HarvestInvoice.DraftPush
}

// InvoicesOff says sevDesk's customer invoices are switched off — from Harvest, by hand, from
// the mailbox: with DATEV, the invoice is written here instead.
func (c *Config) InvoicesOff() bool { return c.UsesDatev() }

// ModuleOff says whether a module, by its job, is switched off.
func (c *Config) ModuleOff(job string) bool { return slices.Contains(c.Off, job) }

// ErrInvoicesOff is a customer invoice asked for with DATEV chosen.
var ErrInvoicesOff = errors.New("mit DATEV aus – die Kundenrechnung entsteht hier (Rechnung › Rechnung schreiben)")

// DatevConfig is the app registered in the DATEV Developer Portal: its client ID and secret, the
// redirect URI given there, and the scopes of the APIs subscribed. Sandbox for the portal's test
// environment, until DATEV has approved the app for real clients. Who logs in at DATEV — the tax
// adviser, with access to all his clients — does so on the page; the token is kept beside the
// configuration, not in it.
type DatevConfig struct {
	Enabled      bool   `yaml:"enabled"`
	Sandbox      bool   `yaml:"sandbox"`
	ClientID     string `yaml:"clientId,omitempty"`
	ClientSecret string `yaml:"clientSecret,omitempty"`
	RedirectURI  string `yaml:"redirectUri,omitempty"`
	Scopes       string `yaml:"scopes,omitempty"` // empty: DefaultDatevScopes
	// Client is the client whose Belege online the receipts go to: DATEV's technical ID,
	// consultant and client number, "455148-1".
	Client string `yaml:"client,omitempty"`
}

// DefaultDatevScopes are the scopes asked for without any set: the login, staying logged in (a
// refresh token), and of the API accounting:documents its clients' list (accounting:clients:read)
// and the upload to their Belege online (accounting:documents).
const DefaultDatevScopes = "openid profile offline_access accounting:clients:read accounting:documents"

// AmazonInvoiceConfig is the Amazon Business login whose orders' invoices are fetched.
type AmazonInvoiceConfig struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// AnthropicInvoiceConfig is the anthropic-invoice module's of before 1.25, read to become a
// mail rule.
type AnthropicInvoiceConfig struct {
	Filter MailFilterConfig `yaml:"filter"`
}

// AppleInvoiceConfig finds Apple's invoice mails.
type AppleInvoiceConfig struct {
	Filter MailFilterConfig `yaml:"filter"`
}

// AdvisorConfig is the tax adviser, told by mail once a month is booked: the address, and the
// mail's subject and text, {MM}, {YYYY} and {MONAT} standing for the month.
type AdvisorConfig struct {
	// From is whom the mail is from; empty: mail.from.
	From    string `yaml:"from,omitempty"`
	To      string `yaml:"to,omitempty"`
	ReplyTo string `yaml:"replyTo,omitempty"` // where the adviser's answer goes; empty: the sender
	Cc      string `yaml:"cc,omitempty"`      // a copy, several with commas; empty: none
	Bcc     string `yaml:"bcc,omitempty"`     // a blind copy, to oneself say; empty: none
	Subject string `yaml:"subject,omitempty"` // default "Belege {MM}/{YYYY}"
	Text    string `yaml:"text,omitempty"`    // default: all receipts of {MM}/{YYYY} booked in sevDesk
}

// InvoiceMailConfig is the mail a customer invoice written here goes out with: subject and text,
// with {Nr}, {Monat}, {Betrag}, {Kunde}, {Bestellung}, {Firma}, {Ansprechpartner} and {Signatur}
// in them; a part in [brackets] left out if a placeholder in it is empty. Empty: the defaults —
// sevDesk's mail, word for word, as the customers know it.
type InvoiceMailConfig struct {
	Subject string `yaml:"subject,omitempty"`
	Text    string `yaml:"text,omitempty"`
}

// The invoice mail's defaults.
const (
	DefaultInvoiceSubject = "Rechnung Nr. {Nr} von {Firma}[ zur Bestellung Nr. {Bestellung}]"
	DefaultInvoiceText    = "Sehr geehrte Damen und Herren,\n\nIm Anhang befindet sich eine PDF-Datei meiner Rechnung sowie des Zeitnachweises. Bei Überweisung geben Sie bitte die Rechnungsnummer an. Vielen Dank.\n\n{Signatur}\n"
)

// NotifyConfig is how the phone is told: by Pushover, of a scheduled run that failed, and on the
// closing day of what last month is still waiting for.
type NotifyConfig struct {
	Pushover struct {
		Enabled bool   `yaml:"enabled"`
		Token   string `yaml:"token,omitempty"`  // the application's API token
		User    string `yaml:"user,omitempty"`   // the user's key
		Device  string `yaml:"device,omitempty"` // one device's name; empty: all of the user's
	} `yaml:"pushover"`
	// ClosingDay is the day of the month, at 9:00, that the month before is looked over; 0 is the 5th.
	ClosingDay int `yaml:"closingDay,omitempty"`
	// Closing tells of a month not complete on its closing day: unless switched off.
	Closing *bool `yaml:"closing,omitempty"`
}

// closingOn says whether a month not complete is told of.
func (n NotifyConfig) ClosingOn() bool { return n.Closing == nil || *n.Closing }

// closingDay is the day the month before is looked over.
func (n NotifyConfig) EffectiveClosingDay() int {
	if n.ClosingDay < 1 || n.ClosingDay > 28 {
		return 5
	}
	return n.ClosingDay
}

// MailReceiptsConfig are the further senders whose PDFs are taken from the mailboxes, a rule
// each, and where to look for them.
type MailReceiptsConfig struct {
	Count   int                 `yaml:"count,omitempty"`   // how many of the month's mails to scan at the most, in each folder
	Folders []string            `yaml:"folders,omitempty"` // searched in this order
	Rules   []mailreceipts.Rule `yaml:"rules,omitempty"`
	// Ignored are the senders' domains not to be proposed as rules any more.
	Ignored []string `yaml:"ignored,omitempty"`
}

// InvoiceMailsConfig are the customers' invoices, as they come back from the mailboxes — the
// copy sevDesk sends of each: stored in the storage's folder for invoices, and given to Paperless
// with its tags for invoices, as far as rclone and Paperless are used. A rule each, as for the
// further senders; its name is the customer.
type InvoiceMailsConfig struct {
	Count   int                 `yaml:"count,omitempty"`   // how many of the month's mails to scan at the most, in each folder
	Folders []string            `yaml:"folders,omitempty"` // searched in this order; default INBOX
	Rules   []mailreceipts.Rule `yaml:"rules,omitempty"`
}

// VodafoneInvoiceConfig is the MeinVodafone login, and whether last month's invoice will do
// while this month's is not there yet.
type VodafoneInvoiceConfig struct {
	Username            string `yaml:"username"`
	Password            string `yaml:"password"`
	FallbackToLastMonth *bool  `yaml:"fallbackToLastMonth,omitempty"` // default: true
	// StayLoggedIn keeps the browser beside the configuration and ticks "Eingeloggt bleiben":
	// MeinVodafone keeps the login up to 180 days. Default: true.
	StayLoggedIn *bool `yaml:"stayLoggedIn,omitempty"`
}

// HarvestInvoiceConfig is the Kundenrechnung's: the Harvest API, and the sevDesk login and what
// the draft is made of.
type HarvestInvoiceConfig struct {
	SkipExisting *bool `yaml:"skipExisting,omitempty"` // default: true
	// DraftPush is a push when the schedule made a new draft, to finish it; nil: yes.
	DraftPush *bool `yaml:"draftPush,omitempty"`
	// ClientID is the client on Kunden the month's invoice from Harvest is for: its name, position,
	// article number and reference make sevDesk's draft, and the invoice written here.
	ClientID string `yaml:"clientId,omitempty"`
	// Source is where the month's hours come from: empty for Harvest, "timesheet" for Zeiterfassung.
	Source string `yaml:"source,omitempty"`
	// What the invoice says of the work when the hours come from Harvest; from Zeiterfassung
	// the project's say it.
	OrderRef  string  `yaml:"orderRef,omitempty"`
	ArticleNo string  `yaml:"articleNo,omitempty"`
	Item      string  `yaml:"item,omitempty"`
	ItemText  string  `yaml:"itemText,omitempty"`
	Rate      float64 `yaml:"rate,omitempty"`
	Harvest   struct {
		Token     string `yaml:"token"`     // personal access token for the Harvest API v2
		AccountID string `yaml:"accountId"` // empty: the token's Harvest account
		Client    string `yaml:"client"`    // client in Harvest; empty: sevdesk.clientName
	} `yaml:"harvest"`
	SevDesk struct {
		Username     string `yaml:"username"`
		Password     string `yaml:"password"`
		ClientName   string `yaml:"clientName"`   // fixed client name (overrides name from email)
		ProductName  string `yaml:"productName"`  // search term for product (e.g. "Acme Produkt")
		ProductNum   string `yaml:"productNum"`   // article number to select from dropdown (e.g. "0102")
		ReferenceNum string `yaml:"referenceNum"` // Kundenreferenz für E-Rechnung
	} `yaml:"sevdesk"`
}

// Config is the unified YAML configuration for all modules.
// The "mail" block holds shared SMTP/IMAP credentials and addresses;
// each module has its own section for module-specific settings.
// CompanyConfig is the company the tool works for, as its documents name it.
type CompanyConfig struct {
	Name string `yaml:"name,omitempty"` // empty: the work log takes Harvest's account name

	// What the customer invoices say of the company — the seller — in the letterhead, the footer
	// and the XRechnung.
	Street  string `yaml:"street,omitempty"`
	Zip     string `yaml:"zip,omitempty"`
	City    string `yaml:"city,omitempty"`
	Country string `yaml:"country,omitempty"` // ISO 3166, DE if empty
	Contact string `yaml:"contact,omitempty"` // Ihr Ansprechpartner
	Phone   string `yaml:"phone,omitempty"`
	Mobile  string `yaml:"mobile,omitempty"` // in the invoice mail's signature only
	// MailPhone is the phone in the invoice mail's signature, if not the one on the invoice.
	MailPhone string `yaml:"mailPhone,omitempty"`
	// SignatureText is the mails' signature with placeholders from the fields above; empty:
	// DefaultSignature, sevDesk's. See Signature.
	SignatureText string `yaml:"signature,omitempty"`
	Email         string `yaml:"email,omitempty"`
	Web           string `yaml:"web,omitempty"`
	VATID         string `yaml:"vatId,omitempty"`    // USt-IdNr.
	TaxNo         string `yaml:"taxNo,omitempty"`    // Steuernummer
	Register      string `yaml:"register,omitempty"` // "Amtsgericht Stuttgart, HRB 744506"
	Managers      string `yaml:"managers,omitempty"` // Geschäftsführung
	BankName      string `yaml:"bankName,omitempty"`
	IBAN          string `yaml:"iban,omitempty"`
	BIC           string `yaml:"bic,omitempty"`
	// NextInvoice is the number the next customer invoice gets; empty: the highest in the
	// storage's folder for invoices, plus one. Counted on as each is issued.
	NextInvoice string `yaml:"nextInvoice,omitempty"`
}

// StaffConfig is who works with the tool: the employees, and the one selected — the Lieferant on
// the travel expenses, and whose hours in Harvest make the work log and the invoice.
type StaffConfig struct {
	Names   []string `yaml:"names"`
	Current string   `yaml:"current"`
	// Logins are the employees' passwords for the web interface, by name: bcrypt hashes. One is
	// enough for the web interface to ask for a login.
	Logins map[string]string `yaml:"logins,omitempty"`
	// TOTP are the employees' authenticator secrets, by name, base32: one set up, its code is
	// asked from outside after the password. Set up and removed on their own, never sent to the page.
	TOTP map[string]string `yaml:"totp,omitempty"`
	// Emails are the employees' mail addresses, by name: what they log in with from outside.
	Emails map[string]string `yaml:"emails,omitempty"`
	// Passwords are new ones, from the settings page, by name: hashed into Logins on saving,
	// never kept as they are. NoLogin are the names whose password goes.
	Passwords map[string]string `yaml:"-"`
	NoLogin   []string          `yaml:"-"`
}

// Named is the employee a login is for: by the mail address typed, whatever its case and spaces
// around it — by the name only for one without a mail address yet, so that no one is locked out
// before it is set. Empty, ok false: no one.
func (s StaffConfig) Named(typed string) (string, bool) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return "", false
	}
	for _, name := range s.Names {
		if email := strings.TrimSpace(s.Emails[name]); email != "" && strings.EqualFold(email, typed) {
			return name, true
		}
	}
	for _, name := range s.Names {
		if strings.TrimSpace(s.Emails[name]) == "" && strings.EqualFold(strings.TrimSpace(name), typed) {
			return name, true
		}
	}
	return "", false
}

// Config is the whole configuration, config.yaml: a section per module, beside what they share.
type Config struct {
	Company CompanyConfig    `yaml:"company,omitempty"`
	Staff   StaffConfig      `yaml:"staff"`
	Mail    email.MailConfig `yaml:"mail"`
	Archive ArchiveConfig    `yaml:"archive,omitempty"`
	// ICloud is Archive by its name in 1.21: read, and saved as Archive.
	ICloud        *ArchiveConfig      `yaml:"icloud,omitempty" json:"-"`
	Paperless     PaperlessConfig     `yaml:"paperless,omitempty"`
	Accounting    AccountingConfig    `yaml:"accounting,omitempty"`
	Datev         DatevConfig         `yaml:"datev,omitempty"`
	TravelExpense TravelExpenseConfig `yaml:"travel-expense"`
	AmazonInvoice AmazonInvoiceConfig `yaml:"amazon-invoice"`
	// AnthropicInvoice is the module of before 1.25, a mail rule since: read, and made one.
	AnthropicInvoice *AnthropicInvoiceConfig `yaml:"anthropic-invoice,omitempty" json:"-"`
	AppleInvoice     AppleInvoiceConfig      `yaml:"apple-invoice"`
	VodafoneInvoice  VodafoneInvoiceConfig   `yaml:"vodafone-invoice"`
	MailReceipts     MailReceiptsConfig      `yaml:"mail-receipts,omitempty"`
	InvoiceMails     InvoiceMailsConfig      `yaml:"invoice-mails,omitempty"`
	Notify           NotifyConfig            `yaml:"notify,omitempty"`
	Advisor          AdvisorConfig           `yaml:"advisor,omitempty"`
	HarvestInvoice   HarvestInvoiceConfig    `yaml:"harvest-invoice"`
	Web              WebConfig               `yaml:"web,omitempty"`
	Schedule         []ScheduleEntry         `yaml:"schedule,omitempty"`
	// Naming is how the files made here are named: receipts, travel expenses, invoices, work
	// logs. Empty: as always, 11_2026_Rechnung_….
	Naming naming.Templates `yaml:"naming,omitempty"`
	// InvoiceMail is the mail the customer invoice written here goes to the customer with.
	InvoiceMail InvoiceMailConfig `yaml:"invoice-mail,omitempty"`
	// Experimental shows what is not tried with real data yet: DATEV's APIs. Off by default.
	Experimental bool `yaml:"experimental,omitempty"`
	// Projects are the orders time is booked on, in Zeiterfassung; what each invoices.
	Projects []Project `yaml:"projects,omitempty"`
	// Tasks are all the tasks there are — Analyse, Besprechung, …; each project picks its own.
	Tasks []string `yaml:"tasks,omitempty"`
	// Off are the modules not used, by their jobs (vodafone-invoice, travel-expense, …): not
	// run by the schedule, not waited for at the closing, not shown. Empty: all used.
	Off []string `yaml:"off,omitempty"`
	// LoginTest lifts the login gate for logins by hand, to test them: Amazon's and Vodafone's
	// send buttons on, and the logins not noted — the schedule's runs go on as planned. Only
	// in config.yaml, switched off again after the test: Vodafone blocks logins too often.
	LoginTest bool `yaml:"loginTest,omitempty"`

	Dir string `yaml:"-"` // the folder the configuration is in, where the logo is kept beside it: never saved
}

// logoBase is the logo's file name beside the configuration, without its extension.
const LogoBase = "feed-my-accounting-logo"

// logoTypes are the logo's extensions, as the PDFs can show them.
var logoTypes = []string{".png", ".jpg"}

// logoPath is the logo kept beside the configuration; empty without one.
func (c *Config) LogoPath() string {
	for _, ext := range logoTypes {
		if path := filepath.Join(c.Dir, LogoBase+ext); FileExists(path) {
			return path
		}
	}
	return ""
}

// fileExists says whether path is a file.
func FileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ---------------------------------------------------------------------------
// Config loading
// ---------------------------------------------------------------------------

// findConfigFile searches the current directory, then the executable directory.
func FindConfigFile(filename string) (string, error) {
	if _, err := os.Stat(filename); err == nil {
		return filename, nil
	}
	exePath, err := os.Executable()
	if err == nil {
		exeDir := filepath.Dir(exePath)
		exeConfigPath := filepath.Join(exeDir, filename)
		if _, err := os.Stat(exeConfigPath); err == nil {
			return exeConfigPath, nil
		}
	}
	return "", fmt.Errorf("config file %q not found in current directory or executable directory", filename)
}

// loadConfig reads and parses the YAML configuration file.
// If configPath is non-empty, it is used directly; otherwise the file is auto-located.
func LoadConfig(filename, configPath string) (*Config, error) {
	var path string
	var err error

	if configPath != "" {
		path = configPath
	} else {
		path, err = FindConfigFile(filename)
		if err != nil {
			return nil, err
		}
	}

	cfg, err := ReadConfig(path)
	if err != nil {
		return nil, err
	}
	applyDefaults(cfg)
	return cfg, nil
}

// readConfig reads the configuration as written, without defaults: the web interface edits it.
func ReadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}
	normalizeStaff(&cfg)
	// The copy's block by its name in 1.21, icloud: as archive, saved so.
	if cfg.ICloud != nil {
		if cfg.Archive == (ArchiveConfig{}) {
			cfg.Archive = *cfg.ICloud
		}
		cfg.ICloud = nil
	}
	anthropicToRule(&cfg)
	invoiceClient(&cfg)
	clientsToProjects(&cfg)
	harvestFields(&cfg)
	buyerRefToOrder(&cfg)
	harvestName(&cfg)
	taskList(&cfg)
	receiptsAddresses(&cfg)
	naming.Use(cfg.Naming)
	cfg.Dir = filepath.Dir(path)
	return &cfg, nil
}

// saveConfig writes the configuration, readable only by its owner as it holds passwords. The
// file it replaces is kept beside it as config.yaml.bak, as the web interface rewrites it
// without its comments.
func SaveConfig(path string, cfg *Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil {
		if err := os.WriteFile(path+".bak", old, 0o600); err != nil {
			return fmt.Errorf("backing up config: %w", err)
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// applyDefaults fills in what the configuration leaves out.
// normalizeStaff is the employees as read, on the web interface as well: the one name of before
// 1.10 among them, empty rows and names given twice left out, and one selected if there are any.
func normalizeStaff(cfg *Config) {
	// The one name of before 1.10, the travel expenses' Lieferant, is the first employee.
	if old := strings.TrimSpace(cfg.TravelExpense.Employee); old != "" {
		if !slices.Contains(cfg.Staff.Names, old) {
			cfg.Staff.Names = append([]string{old}, cfg.Staff.Names...)
		}
		if cfg.Staff.Current == "" {
			cfg.Staff.Current = old
		}
		cfg.TravelExpense.Employee = ""
	}
	// Rows added on the web interface and left empty, and names given twice, are not employees.
	var names []string
	for _, n := range cfg.Staff.Names {
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	cfg.Staff.Names, cfg.Staff.Current = names, strings.TrimSpace(cfg.Staff.Current)
	// An employee gone takes their login along, and their authenticator.
	for name := range cfg.Staff.Logins {
		if !slices.Contains(names, name) {
			delete(cfg.Staff.Logins, name)
		}
	}
	for name := range cfg.Staff.TOTP {
		if !slices.Contains(names, name) {
			delete(cfg.Staff.TOTP, name)
		}
	}
	if !slices.Contains(cfg.Staff.Names, cfg.Staff.Current) {
		cfg.Staff.Current = ""
		if len(cfg.Staff.Names) > 0 {
			cfg.Staff.Current = cfg.Staff.Names[0]
		}
	}
}

// applyDefaults fills in what is left empty with its default.
func applyDefaults(cfg *Config) {
	if cfg.Mail.From == "" {
		cfg.Mail.From = cfg.Mail.Username
	}
	if cfg.AppleInvoice.Filter.Count == 0 {
		cfg.AppleInvoice.Filter.Count = 1000
	}
	if cfg.AppleInvoice.Filter.From == "" {
		cfg.AppleInvoice.Filter.From = "apple.com"
	}
	if cfg.AppleInvoice.Filter.Subject == "" {
		cfg.AppleInvoice.Filter.Subject = "Deine Rechnung von Apple"
	}
	if len(cfg.AppleInvoice.Filter.Folders) == 0 {
		cfg.AppleInvoice.Filter.Folders = []string{"INBOX", "Rechnungen"}
	}
	if cfg.MailReceipts.Count == 0 {
		cfg.MailReceipts.Count = 1000
	}
	if len(cfg.MailReceipts.Folders) == 0 {
		cfg.MailReceipts.Folders = []string{"INBOX", "Rechnungen"}
	}
	if cfg.InvoiceMails.Count == 0 {
		cfg.InvoiceMails.Count = 1000
	}
	if len(cfg.InvoiceMails.Folders) == 0 {
		cfg.InvoiceMails.Folders = []string{"INBOX"}
	}
	if cfg.Archive.Folder == "" {
		cfg.Archive.Folder = "Belege/{YYYY}/{MM}"
	}
	if cfg.VodafoneInvoice.FallbackToLastMonth == nil {
		t := true
		cfg.VodafoneInvoice.FallbackToLastMonth = &t
	}
	if cfg.VodafoneInvoice.StayLoggedIn == nil {
		t := true
		cfg.VodafoneInvoice.StayLoggedIn = &t
	}
	if cfg.HarvestInvoice.SkipExisting == nil {
		t := true
		cfg.HarvestInvoice.SkipExisting = &t
	}
	if cfg.Web.Listen == "" {
		cfg.Web.Listen = ":8595"
	}
}

// anthropicToRule makes the Anthropic module of before 1.25 a rule of mail-receipts, as it is
// since: its filter the rule — the receipt PDF of each mail, not the invoice beside it — and its
// schedule entry mail-receipts', unless that has one already.
func anthropicToRule(cfg *Config) {
	scheduled := -1
	for i, e := range cfg.Schedule {
		if e.Job == "anthropic-invoice" {
			scheduled = i
		}
	}
	if cfg.AnthropicInvoice == nil && scheduled < 0 {
		return
	}
	var f MailFilterConfig
	if cfg.AnthropicInvoice != nil {
		f = cfg.AnthropicInvoice.Filter
	}
	has := false
	for _, r := range cfg.MailReceipts.Rules {
		has = has || strings.EqualFold(r.Name, "Anthropic")
	}
	if !has {
		rule := mailreceipts.Rule{Name: "Anthropic", From: f.From, Subject: f.Subject, Attachment: "receipt"}
		if rule.From == "" {
			rule.From = "mail.anthropic.com, stripe.com"
		}
		if rule.Subject == "" {
			rule.Subject = "Your receipt from Anthropic"
		}
		cfg.MailReceipts.Rules = append([]mailreceipts.Rule{rule}, cfg.MailReceipts.Rules...)
	}
	if len(cfg.MailReceipts.Folders) == 0 && len(f.Folders) > 0 {
		cfg.MailReceipts.Folders = f.Folders
	}
	if cfg.MailReceipts.Count == 0 && f.Count > 0 {
		cfg.MailReceipts.Count = f.Count
	}
	if scheduled >= 0 {
		taken := slices.ContainsFunc(cfg.Schedule, func(e ScheduleEntry) bool { return e.Job == "mail-receipts" })
		if taken {
			cfg.Schedule = slices.Delete(cfg.Schedule, scheduled, scheduled+1)
		} else {
			cfg.Schedule[scheduled].Job = "mail-receipts"
		}
	}
	cfg.AnthropicInvoice = nil
}

const Version = "2.3.2"

// logOut is where all module log output is written. Defaults to stderr;
// main() tees it to a log file next to the executable at startup.
var LogOut io.Writer = os.Stderr

// InvoiceClient is the client the month's invoice from Harvest is for; ok false without one.
// What it invoices — position, text, rate, order number — comes from its project.
func (c *Config) InvoiceClient() (Client, bool) {
	cl, ok := c.ClientByID(c.HarvestInvoice.ClientID)
	if !ok {
		return Client{}, false
	}
	return c.WithInvoiceFields(cl), true
}

// WithInvoiceFields is the client with what the invoice says of the work — item, text, rate,
// article and order number: from Zeiterfassung its project's, from Harvest those set there.
func (c *Config) WithInvoiceFields(cl Client) Client {
	if !c.FromTimesheet() {
		return withProject(cl, c.HarvestInvoice.fields())
	}
	if p, ok := c.invoiceProject(cl.ID); ok {
		return withProject(cl, p)
	}
	return cl
}

// invoiceClient is the sevDesk invoice's settings of before as the client's on Kunden: the
// client named as sevDesk's chosen, and what was set for the draft — the product, its number,
// the reference, the name in Harvest — taken into its fields left empty.
func invoiceClient(cfg *Config) {
	hi := &cfg.HarvestInvoice
	name := strings.ToLower(strings.TrimSpace(hi.SevDesk.ClientName))
	if hi.ClientID != "" || name == "" {
		return
	}
	for i := range cfg.TravelExpense.Clients {
		c := &cfg.TravelExpense.Clients[i]
		if strings.ToLower(strings.TrimSpace(c.Name)) != name || strings.TrimSpace(c.ID) == "" {
			continue
		}
		hi.ClientID = c.ID
		fill := func(dst *string, v string) {
			if strings.TrimSpace(*dst) == "" {
				*dst = strings.TrimSpace(v)
			}
		}
		fill(&c.Item, hi.SevDesk.ProductName)
		fill(&c.ArticleNo, hi.SevDesk.ProductNum)
		fill(&c.BuyerRef, hi.SevDesk.ReferenceNum)
		return
	}
}
