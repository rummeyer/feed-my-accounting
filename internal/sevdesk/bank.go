package sevdesk

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
)

// BankWindow is how far back the bank's open transactions are looked at: older ones left open
// were settled otherwise — booked before sevDesk had the account, say — and are not touched.
const BankWindow = 45 * 24 * time.Hour

// Transaction is a bank transaction as sevDesk has it from the bank.
type Transaction struct {
	ID      string
	Account string // the bank account's id in sevDesk
	Date    time.Time
	Amount  float64 // negative, paid out
	Payee   string
	Purpose string
}

// OpenTransactions are the bank's transactions not booked yet, from since on.
func (c *Client) OpenTransactions(since time.Time) ([]Transaction, error) {
	var raw []struct {
		ID           json.Number `json:"id"`
		ValueDate    string      `json:"valueDate"`
		Amount       json.Number `json:"amount"`
		Payee        string      `json:"payeePayerName"`
		Purpose      string      `json:"paymtPurpose"`
		Status       json.Number `json:"status"`
		CheckAccount struct {
			ID json.Number `json:"id"`
		} `json:"checkAccount"`
	}
	query := url.Values{"isBooked": {"false"}, "startDate": {since.Format(time.DateOnly)}, "limit": {"1000"}}
	if err := c.call(http.MethodGet, "/CheckAccountTransaction", query, nil, "", &raw); err != nil {
		return nil, err
	}
	var out []Transaction
	for _, t := range raw {
		date, err := time.ParseInLocation(time.DateOnly, t.ValueDate[:min(len(t.ValueDate), 10)], time.Local)
		amount, aerr := strconv.ParseFloat(t.Amount.String(), 64)
		// Open only — 100 — and within the window: the query's filters are not relied on.
		if err != nil || aerr != nil || t.Status.String() != "100" || date.Before(since) || amount == 0 {
			continue
		}
		out = append(out, Transaction{
			ID: t.ID.String(), Account: t.CheckAccount.ID.String(), Date: date, Amount: amount,
			Payee: strings.TrimSpace(t.Payee), Purpose: strings.Join(strings.Fields(t.Purpose), " "),
		})
	}
	return out, nil
}

// Book books a transaction by a voucher on the account, numbered number, the position saying
// what it is — "LSt 10/2026", with the purpose: made open, then paid
// by the transaction — as sevDesk's own booking without a receipt does. A voucher not paid is
// deleted again, so the next run starts over.
func (c *Client) Book(t Transaction, account Account, number, what string) error {
	side, gross := "C", -t.Amount // paid out: an expense
	if t.Amount > 0 {
		side, gross = "D", t.Amount // paid in: a refund
	}
	id, err := c.saveVoucher(map[string]any{
		"voucherDate":     t.Date.Format("02.01.2006"),
		"paymentDeadline": t.Date.Format("02.01.2006"), // due the day the bank paid it
		"supplierName":    t.Payee,
		"description":     number,
		"status":          100,
		"creditDebit":     side,
	}, 0, gross, gross, account, strings.TrimSpace(what+" · "+t.Purpose), "")
	if err != nil {
		return err
	}
	if id == "" {
		return errors.New("sevDesk: the voucher saved gave no id")
	}
	// The amount as the bank has it, paid out negative: positive, sevDesk takes an expense as
	// paid back and leaves it part-paid.
	body, _ := json.Marshal(map[string]any{
		"amount":                  t.Amount,
		"date":                    t.Date.Format("02.01.2006"),
		"type":                    "N",
		"checkAccount":            ref{t.Account, "CheckAccount"},
		"checkAccountTransaction": ref{t.ID, "CheckAccountTransaction"},
		"createFeed":              true,
	})
	if err := c.call(http.MethodPut, "/Voucher/"+id+"/bookAmount", nil, strings.NewReader(string(body)), "application/json", nil); err != nil {
		if derr := c.deleteVoucher(id); derr != nil {
			return fmt.Errorf("%w (and voucher %s, not paid, could not be deleted: %v)", err, id, derr)
		}
		return err
	}
	return nil
}

// BankRuleFor is the first rule on whose words the transaction's payee or purpose has one.
func BankRuleFor(rules []config.BankRule, t Transaction) (config.BankRule, bool) {
	text := strings.ToLower(t.Payee + " " + t.Purpose)
	for _, r := range rules {
		if r.Off || strings.TrimSpace(r.Account) == "" {
			continue
		}
		for _, w := range r.Words() {
			if strings.Contains(text, w) {
				return r, true
			}
		}
	}
	return config.BankRule{}, false
}

var (
	quarterRe   = regexp.MustCompile(`\b([1-4])\.? ?VJ\.? ?(\d\d)\b`)
	monthNameRe = regexp.MustCompile(`(?i)\b(JAN|FEB|MRZ|MAE|MÄR|APR|MAI|JUN|JUL|AUG|SEP|OKT|NOV|DEZ)[A-Z]*\.? ?(\d\d)\b`)
	monthYearRe = regexp.MustCompile(`\b(0[1-9]|1[0-2])/(20\d\d)\b`)
	contribRe   = regexp.MustCompile(`(?i)\bBEITRAG (0[1-9]|1[0-2])(\d\d)\b`)
	dayRe       = regexp.MustCompile(`\b(0[1-9]|[12]\d|3[01])(0[1-9]|1[0-2])(\d\d)\b`)
	yearRe      = regexp.MustCompile(`\b(20\d\d)\b`)
	taxNumberRe = regexp.MustCompile(`(?i)\b(STEUERNR|ERSTATT)\.?\s*\S+`)
)

var monthNumbers = map[string]int{"JAN": 1, "FEB": 2, "MRZ": 3, "MAE": 3, "MÄR": 3, "APR": 4, "MAI": 5, "JUN": 6, "JUL": 7, "AUG": 8, "SEP": 9, "OKT": 10, "NOV": 11, "DEZ": 12}

// Period is the time a payment is for, as its purpose says it: "10/2026" for LOHNST OKT.26,
// "Q3/2026" for KOERPST 3VJ.26, "2025" for UMS.ST 2025, "01.12.2026" for a day — else the
// month it was paid in.
func Period(purpose string, paid time.Time) string {
	p := taxNumberRe.ReplaceAllString(purpose, " ") // the tax number's digits are no period
	if m := quarterRe.FindStringSubmatch(p); m != nil {
		return fmt.Sprintf("Q%s/20%s", m[1], m[2])
	}
	if m := monthNameRe.FindStringSubmatch(p); m != nil {
		return fmt.Sprintf("%02d/20%s", monthNumbers[strings.ToUpper(m[1])], m[2])
	}
	if m := monthYearRe.FindStringSubmatch(p); m != nil {
		return m[1] + "/" + m[2]
	}
	if m := contribRe.FindStringSubmatch(p); m != nil {
		return m[1] + "/20" + m[2]
	}
	if m := dayRe.FindStringSubmatch(p); m != nil {
		return m[1] + "." + m[2] + ".20" + m[3]
	}
	if m := yearRe.FindStringSubmatch(p); m != nil {
		return m[1]
	}
	return paid.Format("01/2006")
}

// BankNumber is a voucher's number for a transaction: the day it was paid and the first number
// not taken that day, "20261209-1".
func BankNumber(t Transaction, taken func(string) (bool, error)) (string, error) {
	day := t.Date.Format("20060102")
	for n := 1; n < 100; n++ {
		number := fmt.Sprintf("%s-%d", day, n)
		is, err := taken(number)
		if err != nil {
			return "", err
		}
		if !is {
			return number, nil
		}
	}
	return "", fmt.Errorf("voucher numbers %s-1 to -99 taken", day)
}

// BankWhat is what a transaction booked by a rule is, for the voucher's position: the rule's
// name and the period, "LSt 10/2026".
func BankWhat(rule config.BankRule, t Transaction) string {
	return strings.TrimSpace(rule.Name + " " + Period(t.Purpose, t.Date))
}

// RunBank books the bank's open transactions of the last weeks that a rule has, each by a
// voucher on the rule's account. Nothing unless sevDesk is reached by its API, with rules.
func RunBank(cfg *config.Config) error {
	api := cfg.Accounting.Sevdesk
	if cfg.Accounting.Provider != config.ProviderSevdeskAPI || api.Token == "" {
		return errors.New("bank: only with sevDesk by its API (Einstellungen › Buchhaltung)")
	}
	if len(api.Bank) == 0 {
		logger.Printf("bank: no rules")
		return nil
	}
	return BookOpen(New(api.Token), api.Bank, time.Now())
}

// BookOpen books the open transactions from BankWindow before now on that a rule has.
func BookOpen(client *Client, rules []config.BankRule, now time.Time) error {
	from := now.Add(-BankWindow)
	open, err := client.OpenTransactions(time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.Local))
	if err != nil {
		return err
	}
	var errs []error
	booked := 0
	for _, t := range open {
		rule, ok := BankRuleFor(rules, t)
		if !ok {
			continue
		}
		if err := bookOne(client, rule, t); err != nil {
			errs = append(errs, fmt.Errorf("%s %.2f € %s: %w", t.Date.Format("02.01.2006"), t.Amount, t.Payee, err))
			continue
		}
		booked++
	}
	logger.Printf("bank: %d open transactions, %d booked", len(open), booked)
	return errors.Join(errs...)
}

func bookOne(client *Client, rule config.BankRule, t Transaction) error {
	account, err := client.Account(strings.TrimSpace(rule.Account), 0, "", false)
	if err != nil {
		return err
	}
	number, err := BankNumber(t, client.Filed)
	if err != nil {
		return err
	}
	what := BankWhat(rule, t)
	if err := client.Book(t, account, number, what); err != nil {
		return err
	}
	logger.Printf("bank: %s %.2f € %s booked as %s (%s) on %s %s", t.Date.Format("02.01.2006"), math.Abs(t.Amount), t.Payee, number, what, rule.Account, account.Name)
	return nil
}

// deleteVoucher deletes a voucher not paid: an open one cannot be, so made a draft first.
func (c *Client) deleteVoucher(id string) error {
	body := strings.NewReader(`{"objectName":"Voucher","status":50}`)
	if err := c.call(http.MethodPut, "/Voucher/"+id, nil, body, "application/json", nil); err != nil {
		return err
	}
	return c.call(http.MethodDelete, "/Voucher/"+id, nil, nil, "", nil)
}
