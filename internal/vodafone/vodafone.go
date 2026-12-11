// Package vodafone downloads Vodafone invoices (Mobilfunk/Kabel) via headless Chrome
// and sends them as PDF attachments via SMTP.
package vodafone

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"feed-my-accounting/internal/browser"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/naming"
)

var logger = log.New(os.Stderr, "[vodafone-invoice] ", log.LstdFlags)

// SetLogOutput redirects this package's log output to the given writer.
func SetLogOutput(w io.Writer) { logger.SetOutput(w) }

// ---------------------------------------------------------------------------
// Config
// ---------------------------------------------------------------------------

// Config is the MeinVodafone login and where the invoices are mailed.
type Config struct {
	Mail                email.MailConfig
	Username            string // Vodafone portal username
	Password            string // Vodafone portal password
	FallbackToLastMonth bool   // if false, skip sending when current month invoice not yet available
	// Profile keeps the browser's cookies from run to run, and "Eingeloggt bleiben" is ticked at
	// the login: the next run finds the login still there. Empty: a fresh browser each run.
	Profile string
	// Live asks someone to log in by hand — a captcha, say, or no password stored — in the web
	// interface's live view. Nil, as on the command line: such a login fails.
	Live *browser.Live
}

// ---------------------------------------------------------------------------
// Internal types
// ---------------------------------------------------------------------------

// contract is a Vodafone contract: its key on the page, its name — in the receipt's name, too.
type contract struct{ key, name string }

// contractTypes are searched in this order: Mobilfunk first, then Kabel — the same every run.
var contractTypes = []contract{
	{"mobilfunk", "Mobilfunk"},
	{"kabel", "Kabel"},
}

var months = map[string]string{
	"Januar": "01", "Februar": "02", "März": "03", "April": "04",
	"Mai": "05", "Juni": "06", "Juli": "07", "August": "08",
	"September": "09", "Oktober": "10", "November": "11", "Dezember": "12",
}

var monthNames = []string{"", "Januar", "Februar", "März", "April", "Mai", "Juni",
	"Juli", "August", "September", "Oktober", "November", "Dezember"}

// invoice is an invoice found on the page: its file name, month and year.
type invoice struct {
	Filename  string
	Month     string
	Year      string
	MonthName string
	Type      string
	PDFData   []byte
}

// Pre-compiled regexes for invoice text parsing.
var (
	invoicePatterns = []*regexp.Regexp{
		regexp.MustCompile(`Rechnung (\p{L}+) (\d{4})`),
		regexp.MustCompile(`Rechnungsdatum[:\s]+\d+\.\s*(\p{L}+)\s+(\d{4})`),
	}
	archiveEntryPattern = regexp.MustCompile(
		`(Januar|Februar|März|April|Mai|Juni|Juli|August|September|Oktober|November|Dezember)\s+\d{2}\.\d{2}\.(\d{4})`,
	)
)

// ---------------------------------------------------------------------------
// Run
// ---------------------------------------------------------------------------

// Run downloads Vodafone invoices and sends them via email.
func Run(cfg Config) error {
	attachments, err := Collect(cfg)
	if err != nil {
		return err
	}
	return Send(cfg, attachments)
}

// Send mails the invoices, if there are any.
func Send(cfg Config, attachments []email.Attachment) error {
	return email.SendPDFs(cfg.Mail, "Vodafone", attachments)
}

// Collect downloads the current Vodafone invoices — MeinVodafone has the current month's, or with
// FallbackToLastMonth the last one — without sending them.
func Collect(cfg Config) ([]email.Attachment, error) {
	// A fresh browser each run, unless a profile is kept. A kept one carried Vodafone's bot
	// check's cookies from run to run, and logins were taken for a robot with them (17.11.2026)
	// — back when the browser was killed at the end of a run, before Chrome had written the
	// cookies of the run's login: what was kept was the stale ones of before.
	// A contract whose invoice of the month is in the books already — sent, or filed by hand —
	// is not looked for: none of both missing, no login at all.
	now := time.Now()
	have := func(name string) string { return inBooks(cfg.Mail.Ledger, name) }
	var missing []contract
	for _, ct := range contractTypes {
		if how := have(vodafoneName(fmt.Sprintf("%02d", now.Month()), strconv.Itoa(now.Year()), ct.name)); how != "" {
			logger.Printf("%s %s %d: %s — not looked for", ct.name, monthNames[now.Month()], now.Year(), how)
			continue
		}
		missing = append(missing, ct)
	}
	if len(missing) == 0 {
		logger.Printf("Mobilfunk and Kabel of %s %d are in the books — no login", monthNames[now.Month()], now.Year())
		return nil, nil
	}

	opts := []browser.Option{browser.WithGermanLocale(), browser.WithWindowSize(1000, 760), browser.WithTimeout(10*time.Minute + browser.WaitForHand)}
	if cfg.Profile != "" {
		opts = append(opts, browser.WithProfile(cfg.Profile))
	}
	ctx, cancel := browser.NewContext(opts...)
	defer cancel()

	logger.Println("Logging in to Vodafone...")
	if err := login(ctx, cfg); err != nil {
		return nil, fmt.Errorf("login failed: %w", err)
	}
	logger.Printf("Looking for Vodafone invoices: %s %d", monthNames[now.Month()], now.Year())

	var results []invoice
	for _, ct := range missing {
		logger.Printf("Searching %s...", ct.name)
		if inv := downloadInvoice(ctx, ct.key, ct.name, cfg.FallbackToLastMonth, have); inv != nil {
			results = append(results, *inv)
		}
	}

	if len(results) == 0 {
		logger.Println("No Vodafone invoices found")
		return nil, nil
	}

	attachments := make([]email.Attachment, 0, len(results))
	for _, inv := range results {
		if len(inv.PDFData) > 0 {
			// One invoice a month per contract, as its name says.
			attachments = append(attachments, email.Attachment{Filename: inv.Filename, Data: inv.PDFData, Key: inv.Filename})
		}
	}
	return attachments, nil
}

// ---------------------------------------------------------------------------
// Browser
// ---------------------------------------------------------------------------

// login logs in to MeinVodafone, as a person would, the live view asked if a captcha comes.
func login(ctx context.Context, cfg Config) error {
	if err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(`
			Object.defineProperty(navigator, 'webdriver', {get: () => undefined});
		`).Do(ctx)
		return err
	})); err != nil {
		return fmt.Errorf("injecting script: %w", err)
	}

	// The login page itself, no detour by the services and their redirect by script: what
	// MeinVodafone shows there is what the run goes by — the form, its security code at once,
	// or the services it sends on to with the cookies of a login that stayed.
	logger.Println("Opening MeinVodafone...")
	if err := chromedp.Run(ctx, chromedp.Navigate("https://www.vodafone.de/meinvodafone/account/login")); err != nil {
		return fmt.Errorf("opening the login page: %w", err)
	}
	logger.Println("Waiting for login form...")
	switch loginPage(ctx, 30*time.Second) {
	case "in":
		logger.Println("Still logged in")
		return nil
	case "captcha":
		return byHand(ctx, cfg.Live, "captcha")
	case "unknown":
		return byHand(ctx, cfg.Live, "no-form")
	}
	if cfg.Username == "" || cfg.Password == "" {
		return byHand(ctx, cfg.Live, "no-password")
	}

	// The cookie banner, if it is there, answered as a person would after a look at the page.
	if err := browser.Pause(ctx, 2*time.Second, 4*time.Second); err != nil {
		return err
	}
	chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('#dip-consent-summary-reject-all')?.click()`, nil))
	if err := browser.Pause(ctx, 1500*time.Millisecond, 3*time.Second); err != nil {
		return err
	}

	logger.Println("Submitting credentials...")
	for _, f := range []struct{ sel, value, name string }{
		{"#username-text", cfg.Username, "username"},
		{"#passwordField-input", cfg.Password, "password"},
	} {
		if err := browser.TypeChecked(ctx, f.sel, f.value, f.name); err != nil {
			// Not sent: what is in the field is not what is stored. Typed again or set by a
			// script, a second try is what a bot check counts: for someone to look instead.
			logger.Printf("%v", err)
			return byHand(ctx, cfg.Live, "asks")
		}
		if err := browser.Pause(ctx, 600*time.Millisecond, 1500*time.Millisecond); err != nil {
			return err
		}
	}
	if cfg.Profile != "" {
		// Eingeloggt bleiben, kept in the profile: the next run needs no login.
		logger.Printf("Eingeloggt bleiben: %s", stayLoggedIn(ctx))
	}
	if err := browser.Pause(ctx, 800*time.Millisecond, 2*time.Second); err != nil {
		return err
	}
	if err := chromedp.Run(ctx, chromedp.Click(`#submit`, chromedp.ByID)); err != nil {
		return err
	}

	// Logged in once MeinVodafone leaves its login page; still there, it says why. Up to 20 s:
	// the redirect after a good login takes a few.
	var url, text string
	for i := 0; i < 20; i++ {
		time.Sleep(time.Second)
		if err := chromedp.Run(ctx, chromedp.Location(&url), chromedp.Text(`body`, &text, chromedp.ByQuery)); err != nil {
			return err
		}
		err := loginOutcome(url, text)
		if err == errCaptcha {
			return byHand(ctx, cfg.Live, "captcha")
		}
		if err == nil {
			logger.Println("Logged in")
			return nil
		}
		if err != errStillOnLogin {
			// Turned down — the password, or this address flagged after wrong tries, which
			// MeinVodafone answers alike (14.11.2026): someone to look and log in by hand,
			// where there is a live view; else the reason.
			if cfg.Live != nil {
				logger.Printf("%v", err)
				return byHand(ctx, cfg.Live, "refused")
			}
			return err
		}
	}
	// Neither in nor told why: a captcha, say, or a question not known yet.
	return byHand(ctx, cfg.Live, "asks")
}

// The login form's "Eingeloggt bleiben" (30.11.2026): a checkbox with its label, and on ticking
// it an overlay over the whole page — "bis zu 180 Tage" — closed by its "schließen" button.
const (
	stayLabel   = `//label[contains(normalize-space(.), "Eingeloggt bleiben")]`
	stayBoxJS   = `(() => { const l = [...document.querySelectorAll('label')].find((l) => /eingeloggt bleiben/i.test(l.innerText || l.textContent || '')); const b = l && (l.control || l.querySelector('input[type=checkbox]')); return b ? (b.checked ? 'on' : 'off') : 'missing'; })()`
	stayOverlay = `dialog.ws10-overlay[open] .ws10-overlay__close button, dialog.ws10-overlay[open] button[aria-label=schließen]`
	overlayOpen = `!!document.querySelector('dialog.ws10-overlay[open]')`
)

// stayLoggedIn ticks "Eingeloggt bleiben" as a person does — a click on its label, a look at
// the overlay it opens, a click on its close button — and says how it went: "ticked",
// "already" ticked, "missing" — no such box — or why not. Never an error: the login goes on
// without, only the next run then has to log in again.
func stayLoggedIn(ctx context.Context) string {
	look := func() string {
		var state string
		if err := chromedp.Run(ctx, chromedp.Evaluate(stayBoxJS, &state)); err != nil {
			return "missing"
		}
		return state
	}
	switch look() {
	case "on":
		return "already"
	case "missing":
		return "missing"
	}
	click, done := context.WithTimeout(ctx, 5*time.Second)
	err := chromedp.Run(click, chromedp.Click(stayLabel, chromedp.BySearch, chromedp.NodeVisible))
	done()
	if err != nil {
		return fmt.Sprintf("not clicked: %v", err)
	}
	// The overlay, read for a moment, then closed; it covers the form and its button.
	for i := 0; i < 6; i++ {
		if err := browser.Pause(ctx, 500*time.Millisecond, 900*time.Millisecond); err != nil {
			return err.Error()
		}
		var open bool
		chromedp.Run(ctx, chromedp.Evaluate(overlayOpen, &open))
		if !open {
			continue
		}
		if err := browser.Pause(ctx, 1500*time.Millisecond, 3*time.Second); err != nil {
			return err.Error()
		}
		click, done := context.WithTimeout(ctx, 5*time.Second)
		err := chromedp.Run(click, chromedp.Click(stayOverlay, chromedp.ByQuery, chromedp.NodeVisible))
		done()
		if err != nil {
			return fmt.Sprintf("overlay not closed: %v", err)
		}
		for j := 0; j < 10 && open; j++ {
			time.Sleep(300 * time.Millisecond)
			chromedp.Run(ctx, chromedp.Evaluate(overlayOpen, &open))
		}
		if open {
			return "overlay still open"
		}
		break
	}
	if look() != "on" {
		return "not ticked"
	}
	return "ticked"
}

// loginPage looks at the login page every second, up to d, for what it shows: "form", the login
// form; "captcha", its security code; "in", the page left for MeinVodafone itself, logged in
// from before; "unknown", none of these by then. A plain look, which a page between two loads
// cannot hold up as chromedp's waits for an element can.
func loginPage(ctx context.Context, d time.Duration) string {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(time.Second) {
		var url, text string
		var form bool
		if err := chromedp.Run(ctx, chromedp.Location(&url), chromedp.Text(`body`, &text, chromedp.ByQuery),
			chromedp.Evaluate(`(() => { const e = document.querySelector('#username-text'); return !!e && e.offsetParent !== null; })()`, &form)); err != nil {
			continue
		}
		switch out := loginOutcome(url, text); {
		case out == errCaptcha:
			return "captcha"
		case form:
			return "form"
		case out == nil && strings.Contains(url, "/meinvodafone/"):
			return "in"
		}
	}
	return "unknown"
}

// handReasons are why a login is handed over, for the log; the live view says them in the
// page's language, by their keys.
var handReasons = map[string]string{
	"no-password": "No password stored",
	"no-form":     "No login form",
	"asks":        "Page unknown",
	"captcha":     "Security code asked",
	"refused":     "Login refused",
}

// byHand asks someone to log in in the live view, and waits until MeinVodafone has let them in
// — wrong tries along the way included, as they type — or until they cancel, or for
// browser.WaitForHand. Without a live view, the reason is the error.
func byHand(ctx context.Context, live *browser.Live, why string) error {
	if live != nil {
		// The cookie banner out of the way first: it covers the login form.
		chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('#dip-consent-summary-reject-all')?.click()`, nil))
	}
	return browser.ByHand(ctx, browser.Hand{
		Live: live, Why: why, Reason: handReasons[why], Log: logger,
		// In once the page is no longer the login, by what it says.
		In: func(ctx context.Context) bool {
			var url, text string
			look, done := context.WithTimeout(ctx, 3*time.Second)
			defer done()
			if err := chromedp.Run(look, chromedp.Location(&url), chromedp.Text(`body`, &text, chromedp.ByQuery)); err != nil {
				return false // the page between two loads
			}
			return loginOutcome(url, text) == nil
		},
	})
}

var errStillOnLogin = errors.New("still on the login page")

// errCaptcha is MeinVodafone asking for its security code: for someone to type, in the live view.
var errCaptcha = errors.New("security code required")

// loginOutcome reads the page after the credentials went in: nil once it is no longer the
// login page; the reason MeinVodafone gives when it says one — wrong credentials, or locked
// after too many tries, which it does for the address they came from (14.11.2026);
// errStillOnLogin while it says nothing yet.
func loginOutcome(url, text string) error {
	t := strings.Join(strings.Fields(text), " ")
	// Its security code — a captcha, text in a picture — after wrong tries, on a page of its
	// own, vodafone.de/cprx/captcha (14.11.2026): not logged in. By its address, or its text.
	if strings.Contains(url, "/cprx/captcha") || strings.Contains(t, "Sicherheitscode eingeben") || strings.Contains(t, "Login - Sicherheitscode") {
		return errCaptcha
	}
	if !strings.Contains(url, "/meinvodafone/account/login") {
		return nil
	}
	lower := strings.ToLower(t)
	switch {
	case strings.Contains(lower, "gesperrt") || strings.Contains(lower, "zu viele") || strings.Contains(lower, "zu oft"):
		return errors.New("login blocked, too many tries")
	case strings.Contains(lower, "nicht korrekt") || strings.Contains(lower, "das hat leider nicht geklappt"):
		return errors.New("wrong username or password")
	}
	return errStillOnLogin
}

// ---------------------------------------------------------------------------
// Invoice downloading
// ---------------------------------------------------------------------------

const clickCurrentInvoice = `(() => {
	const btn = [...document.querySelectorAll('button')].find(btn =>
		btn.innerText.includes('Rechnung herunterladen') ||
		(btn.innerText.includes('Rechnung') && btn.classList.contains('ws10-button--primary')));
	if (btn) {
		btn.disabled = false;
		btn.classList.remove('ws10-button--disabled', 'disabled');
		btn.removeAttribute('aria-disabled');
		btn.click();
	}
})()`

const clickFirstArchiveEntry = `(() => {
	const links = [...document.querySelectorAll('button, a')].filter(b =>
		b.innerText.trim() === 'Rechnung (PDF)' &&
		b.classList.contains('ws10-button-link'));
	if (links.length > 0) links[0].click();
})()`

// downloadInvoice is a contract's current invoice with its PDF — last month's, with the fallback,
// while this month's is not there yet; nil if there is none.
// One in the books already, as have tells by its name, is not downloaded.
func downloadInvoice(ctx context.Context, contractType, typeName string, fallbackToLastMonth bool, have func(name string) string) *invoice {
	if err := navigateToInvoicePage(ctx, typeName); err != nil {
		logger.Printf("%s: failed to navigate to invoice page: %v", typeName, err)
		return nil
	}

	var pageText string
	if err := chromedp.Run(ctx, chromedp.Text(`body`, &pageText, chromedp.ByQuery)); err != nil {
		logger.Printf("%s: failed to read page text: %v", typeName, err)
		return nil
	}

	now := time.Now()
	currentMonth := fmt.Sprintf("%02d", now.Month())
	currentYear := fmt.Sprintf("%d", now.Year())

	info := parseInvoiceInfo(pageText)
	if info != nil {
		isCurrentMonth := info.Month == currentMonth && info.Year == currentYear
		if how := have(vodafoneName(info.Month, info.Year, typeName)); how != "" && (isCurrentMonth || fallbackToLastMonth) {
			logger.Printf("%s %s %s: %s — not downloaded", typeName, info.MonthName, info.Year, how)
			return nil
		}
		if isCurrentMonth || fallbackToLastMonth {
			logger.Printf("Downloading %s %s %s...", typeName, info.MonthName, info.Year)
			pdfData, err := capturePDF(ctx, clickCurrentInvoice)
			if err == nil {
				info.Type = typeName
				info.Filename = vodafoneName(info.Month, info.Year, typeName)
				info.PDFData = pdfData
				return info
			}
			logger.Printf("%s current invoice download failed, trying archive...", typeName)
		} else {
			logger.Printf("%s: no invoice for %s %s yet, skipping", typeName, monthNames[now.Month()], currentYear)
			return nil
		}
	}

	if !fallbackToLastMonth {
		logger.Printf("%s: no current month invoice found, skipping", typeName)
		return nil
	}

	archiveInfo := parseArchiveFirstEntry(pageText, currentMonth, currentYear)
	if archiveInfo == nil {
		logger.Printf("%s: no archive entry found", typeName)
		return nil
	}

	if how := have(vodafoneName(archiveInfo.Month, archiveInfo.Year, typeName)); how != "" {
		logger.Printf("%s %s %s: %s — not downloaded", typeName, archiveInfo.MonthName, archiveInfo.Year, how)
		return nil
	}
	logger.Printf("Downloading %s %s %s from archive...", typeName, archiveInfo.MonthName, archiveInfo.Year)
	pdfData, err := capturePDF(ctx, clickFirstArchiveEntry)
	if err != nil {
		logger.Printf("%s archive download failed!", typeName)
		return nil
	}

	archiveInfo.Type = typeName
	archiveInfo.Filename = vodafoneName(archiveInfo.Month, archiveInfo.Year, typeName)
	archiveInfo.PDFData = pdfData
	return archiveInfo
}

// InBooks is, by contract — Mobilfunk, Kabel —, how its invoice of month went to the books:
// "sent on 10.12.2026 07:31 already", "filed by hand as …"; a contract's missing while it did not.
// By the ledger only, the storage not asked: for the page, often asked.
func InBooks(l email.Ledger, month time.Time) map[string]string {
	out := map[string]string{}
	for _, ct := range contractTypes {
		if how := inBooks(l, vodafoneName(fmt.Sprintf("%02d", month.Month()), strconv.Itoa(month.Year()), ct.name)); how != "" {
			out[ct.name] = how
		}
	}
	return out
}

// AllInBooks says both contracts' invoices of month are in the books: a run would not log in.
func AllInBooks(l email.Ledger, month time.Time) bool {
	return len(InBooks(l, month)) == len(contractTypes)
}

// inBooks is how the invoice named name went to the books, "" if not — or none can be told.
func inBooks(l email.Ledger, name string) string {
	if l == nil {
		return ""
	}
	how, sent, err := l.Sent("Vodafone", email.Attachment{Filename: name, Key: name})
	if err != nil || !sent {
		return ""
	}
	return how
}

// vodafoneName is an invoice's name by its month and year, as the page says them ("11", "2026"),
// and its contract: 11_2026_Rechnung_Vodafone_Kabel.pdf.
func vodafoneName(month, year, contract string) string {
	mm, _ := strconv.Atoi(month)
	yyyy, _ := strconv.Atoi(year)
	return naming.Receipt(mm, yyyy, "Vodafone", contract)
}

// navigateToInvoicePage opens the invoices of a contract: Mobilfunk or Kabel.
func navigateToInvoicePage(ctx context.Context, typeName string) error {
	if err := chromedp.Run(ctx, chromedp.Navigate("https://www.vodafone.de/meinvodafone/services/")); err != nil {
		return err
	}
	if err := browser.Pause(ctx, 4*time.Second, 8*time.Second); err != nil {
		return err
	}

	// Click the contract type heading. The name is passed as a JS string
	// argument to avoid format-string injection via typeName.
	contractName := typeName + "-Vertrag"
	if err := chromedp.Run(ctx,
		chromedp.Evaluate(`((name) => {
			document.querySelectorAll('h2').forEach(h => {
				if (h.innerText.includes(name)) (h.closest('a') || h.parentElement).click();
			});
		})("`+strings.ReplaceAll(contractName, `"`, `\"`)+`")`, nil),
	); err != nil {
		return err
	}
	if err := browser.Pause(ctx, 4*time.Second, 8*time.Second); err != nil {
		return err
	}

	if err := chromedp.Run(ctx,
		chromedp.Evaluate(`
			[...document.querySelectorAll('a, button')].find(el =>
				el.innerText.includes('Rechnungen'))?.click();
		`, nil),
	); err != nil {
		return err
	}

	// Poll for invoice page content to finish loading.
	for i := 0; i < 30; i++ {
		time.Sleep(time.Second)
		var hasContent bool
		if err := chromedp.Run(ctx, chromedp.Evaluate(`
			document.body.innerText.includes('Aktuelle Rechnung') ||
			document.body.innerText.includes('Deine Rechnungen')
		`, &hasContent)); err != nil {
			return err
		}
		if hasContent {
			return nil
		}
	}
	var url string
	_ = chromedp.Run(ctx, chromedp.Location(&url))
	return fmt.Errorf("invoice page not loaded after 30 s (%s)", url)
}

// capturePDF clicks the download and catches the PDF the page makes, from its blob.
func capturePDF(ctx context.Context, clickJS string) ([]byte, error) {
	// Intercept PDF blob URLs so we can capture the raw data.
	if err := chromedp.Run(ctx, chromedp.Evaluate(`
		window._capturedPDFs = [];
		if (!window._origCreateObjectURL) window._origCreateObjectURL = URL.createObjectURL;
		URL.createObjectURL = function(blob) {
			if (blob?.type === 'application/pdf') {
				const reader = new FileReader();
				reader.onload = () => window._capturedPDFs.push(reader.result);
				reader.readAsDataURL(blob);
			}
			return window._origCreateObjectURL.call(URL, blob);
		};
	`, nil)); err != nil {
		return nil, fmt.Errorf("injecting PDF capture hook: %w", err)
	}

	if err := chromedp.Run(ctx, chromedp.Evaluate(clickJS, nil)); err != nil {
		return nil, fmt.Errorf("clicking download button: %w", err)
	}
	time.Sleep(8 * time.Second)

	var captured []string
	if err := chromedp.Run(ctx, chromedp.Evaluate(`window._capturedPDFs || []`, &captured)); err != nil {
		return nil, fmt.Errorf("reading captured PDFs: %w", err)
	}

	if len(captured) == 0 {
		return nil, fmt.Errorf("no PDF captured")
	}

	pdfBase64 := strings.TrimPrefix(captured[0], "data:application/pdf;base64,")
	return base64.StdEncoding.DecodeString(pdfBase64)
}

// parseArchiveFirstEntry finds the first archive entry after the "Rechnungsarchiv"
// section heading, skipping any entry that matches skipMonth/skipYear (the current
// month, which should be downloaded via the primary button instead).
func parseArchiveFirstEntry(text, skipMonth, skipYear string) *invoice {
	idx := strings.Index(text, "Rechnungsarchiv")
	if idx == -1 {
		return nil
	}
	archiveText := text[idx:]

	for _, matches := range archiveEntryPattern.FindAllStringSubmatch(archiveText, -1) {
		if len(matches) < 3 {
			continue
		}
		monthName := matches[1]
		year := matches[2]
		month, ok := months[monthName]
		if !ok {
			continue
		}
		if month == skipMonth && year == skipYear {
			continue
		}
		return &invoice{Month: month, Year: year, MonthName: monthName}
	}
	return nil
}

// parseInvoiceInfo is the invoice's month and year as the page's text says; nil if it does not.
func parseInvoiceInfo(text string) *invoice {
	for _, re := range invoicePatterns {
		if matches := re.FindStringSubmatch(text); len(matches) >= 3 {
			if month, ok := months[matches[1]]; ok {
				return &invoice{Month: month, Year: matches[2], MonthName: matches[1]}
			}
		}
	}
	return nil
}
