package sevdesk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BaseURL is sevDesk's API.
const BaseURL = "https://my.sevdesk.de/api/v1"

// Client calls sevDesk's API with a user's token.
type Client struct {
	Token string
	Base  string // BaseURL; a test server in tests
	HTTP  *http.Client

	version string // the bookkeeping system, once asked: see Version
	chart   string // the chart of accounts, "skr03" or "skr04", once asked: see Chart
	system  string // its accounting system's id, as AccountingSystemNumbers name it
}

// New is a client for the token.
func New(token string) *Client {
	return &Client{Token: token, Base: BaseURL, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// callRaw sends a GET and decodes the whole answer into out: for "total", beside "objects".
func (c *Client) callRaw(method, path string, query url.Values, out any) error {
	var raw json.RawMessage
	return c.call(method, path, query, nil, "", &raw, out)
}

// call sends a request and decodes the answer's "objects" into out, if out is given — and the
// whole answer into whole, if that is given.
func (c *Client) call(method, path string, query url.Values, body io.Reader, contentType string, out any, whole ...any) error {
	u := c.Base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.Token)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("sevDesk: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("sevDesk: %w", err)
	}
	if res.StatusCode == http.StatusUnauthorized {
		return errors.New("sevDesk: the API token was not accepted")
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("sevDesk: %s %s: HTTP %d: %s", method, path, res.StatusCode, message(data))
	}
	if out == nil {
		return nil
	}
	var envelope struct {
		Objects json.RawMessage `json:"objects"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("sevDesk: %s %s: %w", method, path, err)
	}
	if err := json.Unmarshal(envelope.Objects, out); err != nil {
		return fmt.Errorf("sevDesk: %s %s: %w", method, path, err)
	}
	for _, w := range whole {
		if err := json.Unmarshal(data, w); err != nil {
			return fmt.Errorf("sevDesk: %s %s: %w", method, path, err)
		}
	}
	return nil
}

// message is what an error answer says, short.
func message(data []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	if len(data) > 300 {
		data = data[:300]
	}
	return string(data)
}

// Upload hands sevDesk a file for a voucher: the name it is known by then.
func (c *Client) Upload(filename string, data []byte) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	var out struct {
		Filename string `json:"filename"`
	}
	if err := c.call(http.MethodPost, "/Voucher/Factory/uploadTempFile", nil, &body, form.FormDataContentType(), &out); err != nil {
		return "", err
	}
	if out.Filename == "" {
		return "", errors.New("sevDesk: the upload gave no file name")
	}
	return out.Filename, nil
}

// Account is a booking account as sevDesk knows it, and the tax rule for an expense at a rate.
type Account struct {
	ID       int    // sevDesk's AccountDatev id
	Name     string // "Mobilfunk", say
	TaxRule  string // the tax rule's id
	TaxRules string // those allowed, for an error
	// On bookkeeping system 1.0: the category (accounting type) booked on instead of DATEV's
	// account, and for a receipt without German VAT the tax set instead of the tax rule.
	Category string
	TaxSet   string
}

// taxSetNames are the words a tax set's name has, by the tax rule it stands for. For an
// acquisition from another EU country the last made of those named so: a user's own, if any.
var taxSetNames = map[string]string{
	RuleIntraEU:   "innergemeinschaftliche lieferungen 19",
	RuleReverseEU: "reverse charge",
}

// creditSetNames are the same for a credit note, which is income: sevDesk's own set for that,
// the same for goods and for a service by reverse charge.
var creditSetNames = map[string]string{
	RuleIntraEU:   "innergemeinschaftliche lieferungen 19",
	RuleReverseEU: "innergemeinschaftliche lieferungen 19",
}

// TaxSet is the id of the tax set standing for a tax rule, for an account on sevDesk's tax
// types; a credit note's is one offered for income.
func (c *Client) TaxSet(rule string, credit bool) (string, error) {
	name := taxSetNames[rule]
	if credit {
		name = creditSetNames[rule]
	}
	var sets []struct {
		ID   json.Number `json:"id"`
		Text string      `json:"text"`
		// "1" if offered for income.
		Income any `json:"showDebitVoucher"`
	}
	if name == "" {
		return "", fmt.Errorf("sevDesk: no tax set for %q", rule)
	}
	if err := c.call(http.MethodGet, "/TaxSet", nil, nil, "", &sets); err != nil {
		return "", err
	}
	best := int64(-1)
	for _, set := range sets {
		id, err := set.ID.Int64()
		if credit && fmt.Sprint(set.Income) != "1" {
			continue
		}
		if err == nil && id > best && strings.Contains(strings.ToLower(set.Text), name) {
			best = id
		}
	}
	if best < 0 {
		return "", fmt.Errorf("sevDesk: no tax set named like %q", name)
	}
	return strconv.FormatInt(best, 10), nil
}

// Guide is the booking account by its number, with the tax rule for an expense at rate.
func (c *Client) Guide(number string, rate int, rule string) (Account, error) {
	n, err := strconv.Atoi(number)
	if err != nil {
		return Account{}, fmt.Errorf("sevDesk: account %q is no number", number)
	}
	type guide struct {
		AccountDatevID     int      `json:"accountDatevId"`
		AccountName        string   `json:"accountName"`
		AllowedReceiptType []string `json:"allowedReceiptTypes"`
		AllowedTaxRules    []struct {
			ID       json.Number `json:"id"`
			Name     string      `json:"name"`
			TaxRates []string    `json:"taxRates"`
		} `json:"allowedTaxRules"`
	}
	// One account as an object, though the API's description says a list: either is taken.
	var raw json.RawMessage
	if err := c.call(http.MethodGet, "/ReceiptGuidance/forAccountNumber", url.Values{"accountNumber": {strconv.Itoa(n)}}, nil, "", &raw); err != nil {
		return Account{}, err
	}
	var guides []guide
	if err := json.Unmarshal(raw, &guides); err != nil {
		var one guide
		if err := json.Unmarshal(raw, &one); err != nil {
			return Account{}, fmt.Errorf("sevDesk: the account's guidance: %w", err)
		}
		guides = []guide{one}
	}
	want := map[int]string{0: "ZERO", 7: "SEVEN", 19: "NINETEEN"}[rate]
	for _, g := range guides {
		account := Account{ID: g.AccountDatevID, Name: g.AccountName}
		for _, allowed := range g.AllowedTaxRules {
			account.TaxRules += fmt.Sprintf(" %s (%s)", allowed.Name, allowed.ID)
			for _, r := range allowed.TaxRates {
				// The rule named, or else the first at the rate: deductible input tax.
				if r == want && account.TaxRule == "" && (rule == "" || allowed.Name == rule) {
					account.TaxRule = allowed.ID.String()
				}
			}
		}
		if account.TaxRule != "" {
			return account, nil
		}
		return Account{}, fmt.Errorf("sevDesk: account %s (%s) allows no tax rule %s at %d %%:%s", number, g.AccountName, rule, rate, account.TaxRules)
	}
	return Account{}, fmt.Errorf("sevDesk: account %s not found", number)
}

// Filed says whether a voucher with this description — the receipt's number — is in sevDesk.
func (c *Client) Filed(description string) (bool, error) {
	var vouchers []struct {
		ID          json.Number `json:"id"`
		Description string      `json:"description"`
	}
	if err := c.call(http.MethodGet, "/Voucher", url.Values{"descriptionLike": {description}, "limit": {"1000"}}, nil, "", &vouchers); err != nil {
		return false, err
	}
	for _, v := range vouchers {
		if v.Description == description {
			return true, nil
		}
	}
	return false, nil
}

// Voucher books a receipt as an open voucher on the account — not a draft: its figures are
// read and checked, or known — the uploaded file attached. sevDesk links it to its payment.
// A credit note is income on the same account.
func (c *Client) Voucher(r Receipt, account Account, file, comment string) error {
	side := "C" // an expense
	if r.Credit {
		side = "D"
	}
	head := map[string]any{
		"voucherDate":  r.Date.Format("02.01.2006"),
		"supplierName": r.Supplier,
		"description":  r.Number,
		"status":       100,
		"creditDebit":  side,
	}
	// sevDesk's "Fälligkeit": the day the receipt names, else its own — the travel expenses', say.
	due := r.Due
	if due.IsZero() {
		due = r.Date
	}
	head["paymentDeadline"] = due.Format("02.01.2006")
	_, err := c.saveVoucher(head, r.Rate, r.Net, r.Gross, account, comment, file)
	return err
}

// ref is a reference to another of sevDesk's objects.
type ref struct {
	ID         any    `json:"id"`
	ObjectName string `json:"objectName"`
}

// saveVoucher saves a voucher of one position on the account — head its date, supplier,
// number, status and side — the uploaded file attached, if any: the voucher's id.
func (c *Client) saveVoucher(head map[string]any, rate int, net, gross float64, account Account, comment, file string) (string, error) {
	head["objectName"], head["mapAll"], head["voucherType"] = "Voucher", true, "VOU"
	pos := map[string]any{
		"objectName":   "VoucherPos",
		"mapAll":       true,
		"accountDatev": ref{account.ID, "AccountDatev"},
		"taxRate":      rate,
		"net":          false,
		"sumNet":       net,
		"sumGross":     gross,
		"comment":      comment,
	}
	switch {
	case account.Category == "":
		head["taxRule"] = ref{account.TaxRule, "TaxRule"}
	case account.TaxSet != "":
		head["taxType"], head["taxSet"] = "custom", ref{account.TaxSet, "TaxSet"}
		pos["accountingType"] = ref{account.Category, "AccountingType"}
		delete(pos, "accountDatev")
	default:
		head["taxType"] = "default"
		pos["accountingType"] = ref{account.Category, "AccountingType"}
		delete(pos, "accountDatev")
	}
	// The order matters to sevDesk: voucherPosDelete, then filename, last.
	body := struct {
		Voucher          map[string]any   `json:"voucher"`
		VoucherPosSave   []map[string]any `json:"voucherPosSave"`
		VoucherPosDelete any              `json:"voucherPosDelete"`
		Filename         string           `json:"filename,omitempty"`
	}{head, []map[string]any{pos}, nil, file}
	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	var saved struct {
		Voucher struct {
			ID json.Number `json:"id"`
		} `json:"voucher"`
	}
	if err := c.call(http.MethodPost, "/Voucher/Factory/saveVoucher", nil, bytes.NewReader(data), "application/json", &saved); err != nil {
		return "", err
	}
	return saved.Voucher.ID.String(), nil
}
