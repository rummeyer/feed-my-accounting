// Package harvest provides sevDesk invoice creation via browser automation.
//
// sevDesk is an AngularJS SPA using Angular UI Grid for lists. All interactions
// happen through chromedp (headless Chrome):
//
//   - Date fields MUST be set via the daterangepicker jQuery plugin's callback(),
//     not by setting input values directly (Angular model won't update).
//   - Rechnungsdatum is pre-filled with today's date by sevDesk — left unchanged.
//   - The invoice list uses div[role="row"] / div[role="gridcell"] (not <tr>/<td>).
//   - Direct URL navigation to list pages doesn't work (SPA redirects to dashboard),
//     so we use the hamburger menu to navigate.
package harvest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// SevDeskConfig holds sevDesk login and invoice defaults.
type SevDeskConfig struct {
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	ClientName   string `yaml:"clientName"`   // fixed client name (overrides name extracted from email)
	ProductName  string `yaml:"productName"`  // search term for product field (e.g. "Acme Produkt")
	ProductNum   string `yaml:"productNum"`   // article number to select from dropdown (e.g. "0102")
	ReferenceNum string `yaml:"referenceNum"` // Kundenreferenz für E-Rechnung
}

// ---------------------------------------------------------------------------
// Login & navigation helpers
// ---------------------------------------------------------------------------

// sevdeskLogin navigates to sevDesk and logs in with the given credentials.
func sevdeskLogin(ctx context.Context, user, pass string) error {
	if err := chromedp.Run(ctx,
		chromedp.Navigate("https://my.sevdesk.de/"),
		chromedp.Sleep(3*time.Second),
	); err != nil {
		return err
	}

	if err := waitForLoginForm(ctx); err != nil {
		return err
	}

	if err := chromedp.Run(ctx,
		chromedp.WaitVisible(`input[type="email"], input[placeholder*="E-Mail"]`, chromedp.ByQuery),
		chromedp.Click(`input[type="email"], input[placeholder*="E-Mail"]`, chromedp.ByQuery),
		chromedp.Sleep(200*time.Millisecond),
		chromedp.SendKeys(`input[type="email"], input[placeholder*="E-Mail"]`, user, chromedp.ByQuery),
		chromedp.Click(`input[type="password"], input[placeholder*="Passwort"]`, chromedp.ByQuery),
		chromedp.Sleep(200*time.Millisecond),
		chromedp.SendKeys(`input[type="password"], input[placeholder*="Passwort"]`, pass, chromedp.ByQuery),
	); err != nil {
		return fmt.Errorf("filling login form: %w", err)
	}

	clickButton(ctx, `button[type="submit"]`, "Anmelden")

	// Wait for dashboard to load (hamburger menu or sidebar appears after login)
	if err := waitForSelector(ctx, `[class*="hamburger"], [class*="menu-toggle"], [class*="sidebar"]`, 15*time.Second); err != nil {
		// Fallback: if no specific element found, give it a moment
		time.Sleep(5 * time.Second)
	}

	// The banner comes again on the dashboard, seconds after it — over the menu, which then
	// takes no click (25.11.2026: the Rechnungen list never opened).
	awaitCookieBanner(ctx, 12*time.Second)
	return nil
}

// awaitCookieBanner closes the cookie banner once it shows, watching for it up to wait.
func awaitCookieBanner(ctx context.Context, wait time.Duration) {
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if dismissCookieBanner(ctx) {
			return
		}
	}
}

// dismissCookieBanner clicks the cookie consent button if present.
// waitForLoginForm waits until the login form takes input. sevDesk's cookie banner comes a few
// seconds after the form — the page itself takes half a minute on a Raspberry Pi — as a modal
// that keeps the form from taking focus until it is closed (11.11.2026: "Element is not
// focusable"). So: close the banner once it is there, with the necessary cookies only; and
// with no banner, wait a little before taking the form for ready.
func waitForLoginForm(ctx context.Context) error {
	const grace = 8 * time.Second // how long a form without banner is watched for one coming
	var seen time.Time
	dismissed := false
	for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		var state string
		if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
			const visible = (e) => e && e.offsetParent !== null;
			const buttons = [...document.querySelectorAll('button')].filter(visible);
			const banner = buttons.find((b) => b.innerText.includes('Nur Notwendige')) ||
				buttons.find((b) => b.innerText.includes('Alle akzeptieren'));
			if (banner) { banner.click(); return 'banner'; }
			const e = document.querySelector('input[type="email"], input[placeholder*="E-Mail"]');
			if (!visible(e)) return 'loading';
			e.focus();
			return document.activeElement === e ? 'ready' : 'blocked';
		})()`, &state)); err != nil {
			return fmt.Errorf("waiting for the login form: %w", err)
		}
		switch state {
		case "banner":
			dismissed = true
		case "ready":
			if seen.IsZero() {
				seen = time.Now()
			}
			if dismissed || time.Since(seen) >= grace {
				return nil
			}
		}
	}
	return fmt.Errorf("the login form never took input (cookie banner?)")
}

// dismissCookieBanner closes the cookie banner, if it shows, with the necessary cookies only;
// whether it did.
func dismissCookieBanner(ctx context.Context) bool {
	var clicked bool
	chromedp.Run(ctx, chromedp.Evaluate(`(() => {
		const buttons = [...document.querySelectorAll('button')].filter((b) => b.offsetParent !== null);
		const b = buttons.find((b) => b.innerText.includes('Nur Notwendige')) ||
			buttons.find((b) => b.innerText.includes('Alle akzeptieren'));
		if (b) b.click();
		return !!b;
	})()`, &clicked))
	if clicked {
		time.Sleep(time.Second)
	}
	return clicked
}

// clickButton clicks a button by CSS selector, falling back to text search.
func clickButton(ctx context.Context, selector, text string) {
	chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
		const btn = document.querySelector('%s') ||
			[...document.querySelectorAll('button')].find(b => b.innerText.includes('%s'));
		if (btn) btn.click();
	})()`, selector, text), nil))
}

// navigateToInvoiceList opens the Rechnungen list via the menu. Direct URL navigation to
// /fi/index/type/RE redirects to the dashboard, so it is clicked through. Done once the list
// shows rows: a click while sevDesk is still loading after the login is lost as it lands on the
// dashboard, and the cookie banner may come up over the menu meanwhile (25.11.2026). Tried
// three times.
func navigateToInvoiceList(ctx context.Context) error {
	// The menu there first: sevDesk shows a skeleton for a while after the login.
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		var ready bool
		chromedp.Run(ctx, chromedp.Evaluate(`[...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Rechnungen')`, &ready))
		if ready {
			break
		}
	}
	for attempt := 1; attempt <= 3; attempt++ {
		dismissCookieBanner(ctx)
		var result string
		chromedp.Run(ctx, chromedp.Evaluate(`(() => {
			const btn = document.querySelector('[class*="hamburger"], [class*="menu-toggle"]');
			if (btn && btn.offsetParent !== null) btn.click();
		})()`, nil))
		time.Sleep(2 * time.Second)
		chromedp.Run(ctx, chromedp.Evaluate(`(() => {
			for (const el of document.querySelectorAll('a, [role="menuitem"], [class*="nav"] span, [class*="sidebar"] a')) {
				if (el.textContent.trim() === 'Rechnungen' || el.textContent.trim() === 'Ausgangsrechnungen') {
					el.click();
					return 'ok';
				}
			}
			for (const el of document.querySelectorAll('*')) {
				if (el.children.length === 0 && el.textContent.trim() === 'Rechnungen' && el.offsetParent !== null) {
					el.click();
					return 'ok';
				}
			}
			return 'not found';
		})()`, &result))
		if result == "ok" && waitForSelector(ctx, `[role="row"] [role="gridcell"]`, 20*time.Second) == nil {
			return nil
		}
		logger.Printf("Rechnungen list not open (attempt %d/3, menu %s), trying again...", attempt, result)
	}
	logger.Printf("WARNING: the Rechnungen list did not open after 3 attempts")
	return nil
}

// waitForSelector waits for a CSS selector to become visible, with a timeout.
func waitForSelector(ctx context.Context, sel string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return chromedp.Run(ctx, chromedp.WaitVisible(sel, chromedp.ByQuery))
}

// ---------------------------------------------------------------------------
// Duplicate check
// ---------------------------------------------------------------------------

// checkInvoiceExists logs into sevDesk, navigates to the Rechnungen list,
// and checks whether any invoice already exists for the given client with
// a Rechnungsdatum within the Leistungszeitraum (from–to).
//
// This is a heuristic: since there's at most one invoice per client per
// month, matching client name + date-in-range is sufficient. The check covers
// all statuses (Entwurf, Offen, Bezahlt, etc.).
func checkInvoiceExists(ctx context.Context, cfg SevDeskConfig, clientName string, from, to time.Time) (*invoiceRow, error) {
	if err := sevdeskLogin(ctx, cfg.Username, cfg.Password); err != nil {
		return nil, fmt.Errorf("sevDesk login: %w", err)
	}
	return findInvoice(ctx, clientName, from, to)
}

// findInvoice is the client's invoice with a Rechnungsdatum within from to to in the Rechnungen
// list, logged in already; nil if there is none.
func findInvoice(ctx context.Context, clientName string, from, to time.Time) (*invoiceRow, error) {
	logger.Println("Navigating to Rechnungen...")
	if err := navigateToInvoiceList(ctx); err != nil {
		return nil, fmt.Errorf("navigating to invoices: %w", err)
	}

	rows, err := readInvoiceList(ctx)
	if err != nil {
		return nil, err
	}
	logger.Printf("Found %d invoices in list", len(rows))

	fromDay := truncateToDay(from)
	toDay := truncateToDay(to)

	for _, row := range rows {
		if !strings.Contains(row.Text, clientName) {
			continue
		}
		datum := parseDatum(row.Datum)
		if datum.IsZero() || datum.Before(fromDay) || datum.After(toDay) {
			continue
		}
		row.next = nextNumber(rows)
		number := row.number()
		if number == "" {
			number = "– (next " + row.next + ")"
		}
		logger.Printf("Found invoice: %s, Nr. %s", clientName, number)
		return &row, nil
	}

	logger.Println("No matching invoice found in list")
	return nil, nil
}

// invoiceRow holds the parsed data from a single row in the invoice list.
type invoiceRow struct {
	Status string   // e.g. "Entwurf", "Offen", "Bezahlt"
	Datum  string   // e.g. "10.04.26" or "27.02.26"
	Text   string   // full row text for client name matching
	Cells  []string // each cell's text, the invoice number among them
	Index  int      // its place among the rows the list shows, to open it by
	// For a draft, which may have no number yet: the one after the highest of the invoices that
	// are not drafts, as many digits long — "0203" after "0202".
	next string
}

// numberCell is an invoice number as a cell of its own: "0202", or with a prefix, "RE-0202".
var numberCell = regexp.MustCompile(`^(?:[A-Za-z]{1,6}[-_ /]?)?(\d{3,})$`)

// numberNamed is the invoice number as sevDesk's list writes it beneath the client:
// "Acme GmbH\nRechnung Nr. 0203" (12.11.2026).
var numberNamed = regexp.MustCompile(`Rechnung(?:s)?[ -]?(?:Nr|nummer)\.?:?\s*(?:[A-Za-z]{1,6}[-_ /]?)?(\d{3,})`)

// number is the invoice's number, its digits — "0202" — named as such, or in a cell that holds
// only it, the status and the date aside; empty if there is none: a draft may have none yet.
func (r invoiceRow) number() string {
	for _, cell := range r.Cells {
		if m := numberNamed.FindStringSubmatch(cell); m != nil {
			return m[1]
		}
	}
	for i, cell := range r.Cells {
		if i == 0 || i == 4 {
			continue
		}
		if m := numberCell.FindStringSubmatch(strings.TrimSpace(cell)); m != nil {
			return m[1]
		}
	}
	return ""
}

// nextNumber is the number after the highest of the invoices that are not drafts, as many digits
// long; empty if none of them has one. Drafts are left out: their number is not theirs yet.
func nextNumber(rows []invoiceRow) string {
	highest, width := -1, 0
	for _, r := range rows {
		if strings.EqualFold(strings.TrimSpace(r.Status), "Entwurf") {
			continue
		}
		if n, err := strconv.Atoi(r.number()); err == nil && n > highest {
			highest, width = n, len(r.number())
		}
	}
	if highest < 0 {
		return ""
	}
	return fmt.Sprintf("%0*d", width, highest+1)
}

// readInvoiceList extracts all invoice rows from the currently displayed
// Rechnungen page. sevDesk uses Angular UI Grid with div[role="row"] elements
// containing div[role="gridcell"] children.
func readInvoiceList(ctx context.Context) ([]invoiceRow, error) {
	// The table fills in after the page: read until it has rows, and as many twice in a row
	// (12.11.2026: read at once, it had none, and an invoice there already was made again).
	var rows []invoiceRow
	count := -1
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		read, err := readInvoiceRows(ctx)
		if err != nil {
			return nil, err
		}
		if len(read) > 0 && len(read) == count {
			return read, nil
		}
		rows, count = read, len(read)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("the Rechnungen list showed no invoices within 30 s: not loaded? (a sevDesk without any invoice yet: switch off \"Nicht doppelt anlegen\")")
	}
	return rows, nil
}

// readInvoiceRows reads the rows the Rechnungen table shows now.
func readInvoiceRows(ctx context.Context) ([]invoiceRow, error) {
	var listJSON string
	chromedp.Run(ctx, chromedp.Evaluate(`(() => {
		const rows = [];
		for (const row of document.querySelectorAll('[role="row"]')) {
			const cells = row.querySelectorAll('[role="gridcell"]');
			if (cells.length === 0) continue;
			const cellTexts = [...cells].map(c => c.innerText.trim());
			rows.push({
				status: cellTexts[0] || '',
				datum:  cellTexts[4] || '',
				text:   row.innerText.trim().substring(0, 300),
				cells:  cellTexts.map(c => c.substring(0, 80)),
			});
		}
		return JSON.stringify(rows);
	})()`, &listJSON))

	if listJSON == "" {
		return nil, fmt.Errorf("could not read invoice list")
	}

	var raw []struct {
		Status string   `json:"status"`
		Datum  string   `json:"datum"`
		Text   string   `json:"text"`
		Cells  []string `json:"cells"`
	}
	if err := json.Unmarshal([]byte(listJSON), &raw); err != nil {
		return nil, fmt.Errorf("parsing invoice list: %w", err)
	}

	rows := make([]invoiceRow, len(raw))
	for i, r := range raw {
		rows[i] = invoiceRow{Status: r.Status, Datum: r.Datum, Text: r.Text, Cells: r.Cells, Index: i}
	}
	return rows, nil
}

// ---------------------------------------------------------------------------
// Invoice creation
// ---------------------------------------------------------------------------

// createInvoice logs into sevDesk and creates a draft invoice via the web UI.
// It fills in all fields (client, dates, product, quantity, references) and
// saves as "Entwurf" (draft). It never sends the invoice.
//
// If alreadyLoggedIn is true, the login step is skipped (the duplicate check
// already established a session in the same browser context).
func createInvoice(ctx context.Context, cfg SevDeskConfig, data *ReportData, alreadyLoggedIn bool) error {
	if !alreadyLoggedIn {
		logger.Println("Logging in to sevDesk...")
		if err := sevdeskLogin(ctx, cfg.Username, cfg.Password); err != nil {
			return fmt.Errorf("sevDesk login: %w", err)
		}
	}

	logger.Println("Opening invoice form...")
	if err := openInvoiceForm(ctx); err != nil {
		return fmt.Errorf("opening invoice form: %w", err)
	}

	logger.Println("Selecting client...")
	if err := selectClient(ctx, data.ClientName); err != nil {
		return fmt.Errorf("selecting client: %w", err)
	}

	// sevDesk shows a "Daten übernehmen" dialog after selecting a client.
	logger.Println("Dismissing data transfer dialog...")
	dismissDataDialog(ctx)

	// Rechnungsdatum is pre-filled with today's date — no action needed.

	logger.Println("Setting service period...")
	if err := setServicePeriod(ctx, data.PeriodFrom, data.PeriodTo); err != nil {
		return fmt.Errorf("setting service period: %w", err)
	}

	if cfg.ReferenceNum != "" {
		logger.Println("Setting reference number...")
		setReferenceNumber(ctx, cfg.ReferenceNum)
		logger.Println("Setting client reference...")
		setClientReference(ctx, cfg.ReferenceNum)
	}

	logger.Println("Adding position...")
	if err := addPosition(ctx, cfg.ProductName, cfg.ProductNum, data.TotalHours); err != nil {
		return fmt.Errorf("adding position: %w", err)
	}

	logger.Println("Saving invoice as draft...")
	if err := saveInvoice(ctx); err != nil {
		return fmt.Errorf("saving invoice: %w", err)
	}

	logger.Println("sevDesk invoice draft created successfully")
	return nil
}

// openInvoiceForm navigates directly to the new invoice form.
func openInvoiceForm(ctx context.Context) error {
	if err := chromedp.Run(ctx,
		chromedp.Navigate("https://my.sevdesk.de/fi/edit/type/RE/id/"),
		chromedp.Sleep(5*time.Second),
	); err != nil {
		return fmt.Errorf("navigating to invoice form: %w", err)
	}
	dismissCookieBanner(ctx)
	if err := waitForSelector(ctx, `input[placeholder="Person oder Organisation"]`, 15*time.Second); err != nil {
		return fmt.Errorf("invoice form did not load: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Invoice form field setters
// ---------------------------------------------------------------------------

// selectClient types the client name into sevDesk's contact search and clicks the suggestion
// for exactly that client — by its name, not the first company offered. None or several alike:
// an error, so no draft is made for the wrong client.
func selectClient(ctx context.Context, clientName string) error {
	if err := chromedp.Run(ctx,
		chromedp.Click(`input[placeholder="Person oder Organisation"]`, chromedp.ByQuery),
		chromedp.Sleep(300*time.Millisecond),
		chromedp.SendKeys(`input[placeholder="Person oder Organisation"]`, clientName, chromedp.ByQuery),
		chromedp.Sleep(2*time.Second),
	); err != nil {
		return err
	}

	var texts []string
	if err := chromedp.Run(ctx, chromedp.Evaluate(`[...document.querySelectorAll('li')].map(li => li.innerText)`, &texts)); err != nil {
		return err
	}
	i, err := pickClient(texts, clientName)
	if err != nil {
		return err
	}
	var result string
	// Clicked only if it is still the one picked: suggestions come late, the list may have changed.
	want, _ := json.Marshal(texts[i])
	chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
		const li = document.querySelectorAll('li')[%d];
		if (!li) return 'gone';
		if (li.innerText !== %s) return 'changed';
		(li.querySelector('a') || li).click();
		return 'ok: ' + li.innerText.trim().replace(/\n/g, ' ').substring(0, 80);
	})()`, i, want), &result))
	logger.Printf("Client: %s", result)
	if !strings.HasPrefix(result, "ok") {
		return fmt.Errorf("client %q: the suggestion went away or changed (%s) – nothing clicked", clientName, result)
	}
	time.Sleep(3 * time.Second)
	return nil
}

// pickClient finds among the suggestions' texts the one for name: its first line the name, case
// and spaces aside; else the one only whose first line holds it. Its index, or an error.
func pickClient(texts []string, name string) (int, error) {
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	want := norm(name)
	if want == "" {
		return -1, errors.New("no client name")
	}
	exact, holds := -1, []int{}
	for i, t := range texts {
		first := norm(strings.SplitN(strings.TrimSpace(t), "\n", 2)[0])
		switch {
		case first == want:
			if exact >= 0 {
				return -1, fmt.Errorf("client %q: sevDesk has it twice", name)
			}
			exact = i
		case strings.Contains(first, want):
			holds = append(holds, i)
		}
	}
	if exact >= 0 {
		return exact, nil
	}
	if len(holds) == 1 {
		return holds[0], nil
	}
	if len(holds) > 1 {
		return -1, fmt.Errorf("client %q: several in sevDesk hold the name, none is it exactly", name)
	}
	return -1, fmt.Errorf("client %q not found among sevDesk's contacts", name)
}

// dismissDataDialog clicks "Abbrechen" on the "Daten übernehmen" dialog
// that appears after selecting a client.
func dismissDataDialog(ctx context.Context) {
	chromedp.Run(ctx, chromedp.Evaluate(`(() => {
		const btn = [...document.querySelectorAll('button')].find(b => b.innerText.trim() === 'Abbrechen');
		if (btn) btn.click();
	})()`, nil))
	time.Sleep(2 * time.Second)
}

// setServicePeriod switches the Lieferdatum to "Zeitraum" mode and sets the
// date range via the daterangepicker jQuery plugin's callback(). Using
// callback() is the only way to update both the input value and Angular model;
// setStartDate/setEndDate + updateElement() does NOT persist on save.
func setServicePeriod(ctx context.Context, from, to time.Time) error {
	// Switch from single Lieferdatum to Zeitraum (date range)
	var clickResult string
	chromedp.Run(ctx, chromedp.Evaluate(`(() => {
		const els = [...document.querySelectorAll('a, button, span, div, [ng-click]')];
		const zeitraum = els.find(el =>
			el.textContent.trim() === 'Zeitraum' && el.offsetParent !== null);
		if (zeitraum) { zeitraum.click(); return 'clicked'; }
		return 'not found';
	})()`, &clickResult))
	logger.Printf("Zeitraum switch: %s", clickResult)
	time.Sleep(2 * time.Second)

	if clickResult == "not found" {
		return nil
	}

	// Set dates via the daterangepicker plugin instance
	fromStr := from.Format("02.01.2006")
	toStr := to.Format("02.01.2006")
	var result string
	chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
		for (const inp of document.querySelectorAll('input')) {
			try {
				const dp = $(inp).data('daterangepicker');
				if (!dp) continue;
				dp.setStartDate(moment('%s', 'DD.MM.YYYY'));
				dp.setEndDate(moment('%s', 'DD.MM.YYYY'));
				dp.callback(dp.startDate, dp.endDate, 'custom');
				return 'set: ' + inp.value;
			} catch(e) { return 'error: ' + e.message; }
		}
		return 'no daterangepicker found';
	})()`, fromStr, toStr), &result))
	logger.Printf("Leistungszeitraum: %s", result)
	time.Sleep(time.Second)

	// Close the picker overlay
	chromedp.Run(ctx, chromedp.Evaluate(`document.body.click()`, nil))
	time.Sleep(500 * time.Millisecond)
	return nil
}

// setReferenceNumber selects "Bestellung vom Käufer BT-13" from the custom
// dropdown left of the "Referenznummer eintragen" field, then fills the field.
func setReferenceNumber(ctx context.Context, refNum string) {
	// Step 1: Click the custom dropdown button next to the reference field
	var dropdownResult string
	chromedp.Run(ctx, chromedp.Evaluate(`(() => {
		const refInput = document.querySelector('input[placeholder="Referenznummer eintragen"]');
		if (!refInput) return 'refInput not found';
		const container = refInput.parentElement.parentElement;
		const btn = container.querySelector('button[class*="select-button"]') ||
			container.querySelector('[class*="select-module"] button') ||
			container.querySelector('[class*="select"] button');
		if (btn) { btn.click(); return 'opened'; }
		return 'button not found';
	})()`, &dropdownResult))
	time.Sleep(500 * time.Millisecond)

	// Step 2: Click the "Bestellung vom Käufer BT-13" option in the opened dropdown
	if dropdownResult == "opened" {
		chromedp.Run(ctx, chromedp.Evaluate(`(() => {
			for (const el of document.querySelectorAll('li, [role="option"], [class*="option"], [class*="menu-item"]')) {
				if (el.innerText.includes('BT-13') || el.innerText.includes('Bestellung')) {
					el.click();
					return 'set: ' + el.innerText.trim().replace(/\n/g, ' ');
				}
			}
			return 'BT-13 option not found';
		})()`, &dropdownResult))
	}
	logger.Printf("Reference type: %s", dropdownResult)
	time.Sleep(500 * time.Millisecond)

	// Step 3: Fill the reference number
	chromedp.Run(ctx,
		chromedp.Click(`input[placeholder="Referenznummer eintragen"]`, chromedp.ByQuery),
		chromedp.Sleep(200*time.Millisecond),
		chromedp.SendKeys(`input[placeholder="Referenznummer eintragen"]`, refNum, chromedp.ByQuery),
		chromedp.Sleep(500*time.Millisecond),
	)
}

// setClientReference fills the Kundenreferenz/Auftragsnummer field
// (required for E-Rechnung/XRechnung). Uses execCommand to trigger Angular model update.
func setClientReference(ctx context.Context, refNum string) {
	var result string
	chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
		const ref = [...document.querySelectorAll('input')].find(inp =>
			inp.placeholder.includes('Auftragsnummer') ||
			inp.placeholder.includes('Kundenreferenz'));
		if (ref) {
			ref.focus();
			ref.select();
			document.execCommand('selectAll');
			document.execCommand('insertText', false, '%s');
			ref.dispatchEvent(new Event('change', {bubbles: true}));
			ref.blur();
			return 'set: ' + ref.value;
		}
		return 'field not found';
	})()`, strings.ReplaceAll(refNum, `"`, `\"`)), &result))
	logger.Printf("Kundenreferenz: %s", result)
}

// addPosition searches for a product, selects it from the typeahead dropdown,
// and sets the quantity (Menge = hours).
func addPosition(ctx context.Context, searchTerm, articleNum string, hours float64) error {
	if err := chromedp.Run(ctx,
		chromedp.Click(`input[placeholder="Produkt suchen"]`, chromedp.ByQuery),
		chromedp.Sleep(300*time.Millisecond),
		chromedp.SendKeys(`input[placeholder="Produkt suchen"]`, searchTerm, chromedp.ByQuery),
		chromedp.Sleep(2*time.Second),
	); err != nil {
		return err
	}

	// Select matching article from typeahead dropdown
	escapedNum := strings.ReplaceAll(articleNum, `"`, `\"`)
	var result string
	if err := chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
		const matches = document.querySelectorAll('li.uib-typeahead-match');
		for (const li of matches) {
			if (li.innerText.trim().includes("%s")) {
				(li.querySelector('a') || li).click();
				return 'clicked: ' + li.innerText.trim().replace(/\n/g, ' ');
			}
		}
		if (matches.length > 0) {
			(matches[0].querySelector('a') || matches[0]).click();
			return 'fallback: ' + matches[0].innerText.trim().replace(/\n/g, ' ');
		}
		return 'no matches';
	})()`, escapedNum), &result)); err != nil {
		return err
	}
	logger.Printf("Product: %s", result)
	time.Sleep(3 * time.Second)

	// Verify price loaded
	var priceCheck string
	chromedp.Run(ctx, chromedp.Evaluate(`(() => {
		const p = document.querySelector('input[ng-model="position.priceNet"]');
		return p ? 'priceNet=' + p.value : 'not found';
	})()`, &priceCheck))
	logger.Printf("Price: %s", priceCheck)

	// Set quantity via execCommand to trigger Angular model update
	hoursStr := strings.ReplaceAll(fmt.Sprintf("%.2f", hours), ".", ",")
	var mengeResult string
	if err := chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
		const inp = document.querySelector('input[ng-model*="quantity"]');
		if (inp) {
			inp.focus();
			inp.select();
			document.execCommand('selectAll');
			document.execCommand('insertText', false, '%s');
			inp.dispatchEvent(new Event('input', {bubbles: true}));
			inp.dispatchEvent(new Event('change', {bubbles: true}));
			inp.blur();
			return 'set: ' + inp.value;
		}
		return 'not found';
	})()`, hoursStr), &mengeResult)); err != nil {
		return err
	}
	logger.Printf("Menge: %s", mengeResult)
	time.Sleep(time.Second)
	return nil
}

// saveInvoice clicks the toolbar save button (floppy disk icon, second
// tooltip-wrapped button after the preview/eye button).
func saveInvoice(ctx context.Context) error {
	chromedp.Run(ctx, chromedp.Evaluate(`window.scrollTo(0, 0)`, nil))
	time.Sleep(time.Second)

	var result string
	if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
		const btns = [...document.querySelectorAll('[class*="tooltip-children"] button')];
		if (btns.length >= 2) {
			btns[1].dispatchEvent(new MouseEvent('click', {bubbles: true, cancelable: true}));
			return 'clicked save button';
		}
		return 'not found (btns: ' + btns.length + ')';
	})()`, &result)); err != nil {
		return err
	}
	logger.Printf("Save: %s", result)
	time.Sleep(10 * time.Second)
	return nil
}

// ---------------------------------------------------------------------------
// The work log attached
// ---------------------------------------------------------------------------

// draft says whether the row is a draft: one that can still be changed.
func (r invoiceRow) draft() bool { return strings.EqualFold(strings.TrimSpace(r.Status), "Entwurf") }

// AttachmentName is the work log's name attached to the invoice, beside sevDesk's own "0203.pdf":
// "0203_WorkLog.pdf".
func AttachmentName(number string) string { return number + "_WorkLog.pdf" }

// attachWorkLog opens the draft from the Rechnungen list shown and attaches the work log under
// Dokumente hinzufügen, as "0203_WorkLog.pdf" — sevDesk binds it into the E-Rechnung, and it
// goes with the invoice's mail. One there under that name already is left as it is.
func attachWorkLog(ctx context.Context, row *invoiceRow, data []byte) error {
	number := row.number()
	if number == "" {
		return errors.New("the draft has no number to name the work log by")
	}
	name := AttachmentName(number)
	logger.Printf("Opening draft %s to attach the work log...", number)
	var clicked string
	if err := chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`(() => {
		const rows = [...document.querySelectorAll('[role="row"]')].filter(r => r.querySelector('[role="gridcell"]'));
		const row = rows[%d];
		if (!row) return '';
		const cells = row.querySelectorAll('[role="gridcell"]');
		(cells[2] || cells[0]).click();
		return row.innerText.replace(/\s+/g, ' ');
	})()`, row.Index), &clicked)); err != nil {
		return err
	}
	if !strings.Contains(clicked, number) {
		return fmt.Errorf("draft %s not found in the list to open (row %d: %q)", number, row.Index, clicked)
	}
	if err := waitForSelector(ctx, `.fi-invoice-attachments`, 30*time.Second); err != nil {
		return fmt.Errorf("the draft's Dokumente hinzufügen did not show: %w", err)
	}
	time.Sleep(3 * time.Second)
	dismissCookieBanner(ctx)

	// What the draft has: its own PDF, "0203.pdf", and the documents attached.
	badges := func() []string {
		var names []string
		// sevDesk's own as a badge, those attached as tags: a button with the name.
		chromedp.Run(ctx, chromedp.Evaluate(`[...new Set([...document.querySelectorAll('.fi-invoice-attachments span, .fi-invoice-attachments button')].filter(e => e.children.length === 0).map(e => e.innerText.trim()).filter(t => /\.(pdf|jpe?g|png)$/i.test(t)))]`, &names))
		return names
	}
	have := badges()
	if !slices.Contains(have, number+".pdf") {
		return fmt.Errorf("opened an invoice that is not %s: %q", number, have)
	}
	if slices.Contains(have, name) {
		logger.Printf("%s is attached to draft %s already", name, number)
		return nil
	}

	if err := uploadFile(ctx, name, data); err != nil {
		return fmt.Errorf("attaching the work log: %w", err)
	}
	for deadline := time.Now().Add(30 * time.Second); !slices.Contains(have, name); time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			return fmt.Errorf("%s not shown on the draft after uploading: %q", name, have)
		}
		have = badges()
	}
	logger.Printf("%s attached to draft %s; saving...", name, number)
	return saveInvoice(ctx)
}

// uploadFile picks a file for Dokumente hinzufügen as one would: "Dateien hochladen" clicked, the
// file chosen in the dialog — which the browser hands here instead of showing it. A file dropped
// on the box by script does not do: sevDesk's upload reads the files dropped as entries, which
// such a drop has none of (25.11.2026).
func uploadFile(ctx context.Context, name string, data []byte) error {
	dir, err := os.MkdirTemp("", "feed-my-accounting-sevdesk-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	if err := chromedp.Run(ctx, page.SetInterceptFileChooserDialog(true)); err != nil {
		return err
	}
	defer chromedp.Run(ctx, page.SetInterceptFileChooserDialog(false))
	opened := make(chan cdp.BackendNodeID, 1)
	listen, stop := context.WithCancel(ctx)
	defer stop()
	chromedp.ListenTarget(listen, func(ev any) {
		if e, ok := ev.(*page.EventFileChooserOpened); ok {
			select {
			case opened <- e.BackendNodeID:
			default:
			}
		}
	})
	const link = `.fi-invoice-attachments .file-upload-box a`
	if err := chromedp.Run(ctx, chromedp.ScrollIntoView(link, chromedp.ByQuery), chromedp.Click(link, chromedp.ByQuery)); err != nil {
		return fmt.Errorf("clicking Dateien hochladen: %w", err)
	}
	select {
	case node := <-opened:
		return chromedp.Run(ctx, dom.SetFileInputFiles([]string{path}).WithBackendNodeID(node))
	case <-time.After(15 * time.Second):
		return errors.New("Dateien hochladen opened no file dialog")
	}
}

// ---------------------------------------------------------------------------
// Date parsing helpers
// ---------------------------------------------------------------------------

// parseDatum parses German date strings in DD.MM.YYYY or DD.MM.YY format.
func parseDatum(s string) time.Time {
	for _, layout := range []string{"2.1.2006", "02.01.2006", "2.1.06", "02.01.06"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// truncateToDay strips the time component from a timestamp.
func truncateToDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
