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
	"time"
)

// BaseURL is sevDesk's API.
const BaseURL = "https://my.sevdesk.de/api/v1"

// Client calls sevDesk's API with a user's token.
type Client struct {
	Token string
	Base  string // BaseURL; a test server in tests
	HTTP  *http.Client
}

// New is a client for the token.
func New(token string) *Client {
	return &Client{Token: token, Base: BaseURL, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// call sends a request and decodes the answer's "objects" into out, if out is given.
func (c *Client) call(method, path string, query url.Values, body io.Reader, contentType string, out any) error {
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
}

// Guide is the booking account by its number, with the tax rule for an expense at rate.
func (c *Client) Guide(number string, rate int, rule string) (Account, error) {
	n, err := strconv.Atoi(number)
	if err != nil {
		return Account{}, fmt.Errorf("sevDesk: account %q is no number", number)
	}
	var guides []struct {
		AccountDatevID     int      `json:"accountDatevId"`
		AccountName        string   `json:"accountName"`
		AllowedReceiptType []string `json:"allowedReceiptTypes"`
		AllowedTaxRules    []struct {
			ID       json.Number `json:"id"`
			Name     string      `json:"name"`
			TaxRates []string    `json:"taxRates"`
		} `json:"allowedTaxRules"`
	}
	if err := c.call(http.MethodGet, "/ReceiptGuidance/forAccountNumber", url.Values{"accountNumber": {strconv.Itoa(n)}}, nil, "", &guides); err != nil {
		return Account{}, err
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
	if err := c.call(http.MethodGet, "/Voucher", url.Values{"descriptionLike": {description}, "limit": {"10"}}, nil, "", &vouchers); err != nil {
		return false, err
	}
	for _, v := range vouchers {
		if v.Description == description {
			return true, nil
		}
	}
	return false, nil
}

// Draft files a receipt as a draft voucher on the account, the uploaded file attached.
func (c *Client) Draft(r Receipt, account Account, file, comment string) error {
	type ref struct {
		ID         any    `json:"id"`
		ObjectName string `json:"objectName"`
	}
	// The order matters to sevDesk: voucherPosDelete, then filename, last.
	body := struct {
		Voucher          map[string]any   `json:"voucher"`
		VoucherPosSave   []map[string]any `json:"voucherPosSave"`
		VoucherPosDelete any              `json:"voucherPosDelete"`
		Filename         string           `json:"filename"`
	}{
		Voucher: map[string]any{
			"objectName":   "Voucher",
			"mapAll":       true,
			"voucherDate":  r.Date.Format("02.01.2006"),
			"supplierName": r.Supplier,
			"description":  r.Number,
			"status":       50,
			"taxRule":      ref{account.TaxRule, "TaxRule"},
			"creditDebit":  "C",
			"voucherType":  "VOU",
		},
		VoucherPosSave: []map[string]any{{
			"objectName":   "VoucherPos",
			"mapAll":       true,
			"accountDatev": ref{account.ID, "AccountDatev"},
			"taxRate":      r.Rate,
			"net":          false,
			"sumNet":       r.Net,
			"sumGross":     r.Gross,
			"comment":      comment,
		}},
		Filename: file,
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return c.call(http.MethodPost, "/Voucher/Factory/saveVoucher", nil, bytes.NewReader(data), "application/json", nil)
}
