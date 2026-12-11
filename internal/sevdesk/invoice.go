package sevdesk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"feed-my-accounting/internal/harvest"
)

// Invoice is a customer invoice in sevDesk, as far as a run needs it.
type Invoice struct {
	ID     string
	Number string
	Status string // "100" a draft, "200" open, "1000" paid
	Date   time.Time
	From   time.Time // the service period
	To     time.Time
	// Reference is the order number it was made for: its internal note, the foot text's
	// [%REFNUMMER%].
	Reference string
}

// Draft says whether the invoice is still a draft.
func (i Invoice) Draft() bool { return i.Status == "100" }

// InvoiceSpec is a draft to make: the client by name, the article by number, the hours, the
// service period and the order number — the reference — if any.
type InvoiceSpec struct {
	Client    string
	ArticleNo string
	Hours     float64
	From, To  time.Time
	Reference string
	Date      time.Time // the invoice's date; zero is today
	// Positions are its lines, if more than the one of ArticleNo and Hours: a project's each.
	Positions []PositionSpec
	// Shared says the client has an invoice per order number this month: its internal note is
	// Reference, empty too — never the last invoice's, another order's.
	Shared bool
}

// PositionSpec is a line of a draft: an article's hours, a note beneath its text — the project.
type PositionSpec struct {
	ArticleNo string
	Hours     float64
	Note      string
}

// apiDate reads sevDesk's dates, "2026-11-30T00:00:00+01:00".
func apiDate(s string) time.Time {
	if len(s) < 10 {
		return time.Time{}
	}
	t, _ := time.ParseInLocation(time.DateOnly, s[:10], time.Local)
	return t
}

// ContactID is the id of the contact — an organisation — with exactly that name, case and
// spaces aside: none or several, an error, so no invoice goes to the wrong one.
func (c *Client) ContactID(name string) (string, error) {
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	var contacts []struct {
		ID   json.Number `json:"id"`
		Name string      `json:"name"`
	}
	if err := c.call(http.MethodGet, "/Contact", url.Values{"depth": {"1"}, "limit": {"10000"}}, nil, "", &contacts); err != nil {
		return "", err
	}
	var ids []string
	for _, k := range contacts {
		if norm(k.Name) == norm(name) {
			ids = append(ids, k.ID.String())
		}
	}
	switch len(ids) {
	case 1:
		return ids[0], nil
	case 0:
		return "", fmt.Errorf("sevDesk: no contact named %q", name)
	}
	return "", fmt.Errorf("sevDesk: %d contacts named %q", len(ids), name)
}

// Invoices are the contact's invoices, cancellations and the like aside.
func (c *Client) Invoices(contactID string) ([]Invoice, error) {
	var raw []struct {
		ID     json.Number `json:"id"`
		Number string      `json:"invoiceNumber"`
		Status json.Number `json:"status"`
		Type   string      `json:"invoiceType"`
		Date   string      `json:"invoiceDate"`
		From   string      `json:"deliveryDate"`
		To     string      `json:"deliveryDateUntil"`
		Note   string      `json:"customerInternalNote"`
	}
	query := url.Values{"contact[id]": {contactID}, "contact[objectName]": {"Contact"}, "limit": {"1000"}}
	if err := c.call(http.MethodGet, "/Invoice", query, nil, "", &raw); err != nil {
		return nil, err
	}
	var out []Invoice
	for _, r := range raw {
		if r.Type != "" && r.Type != "RE" {
			continue
		}
		out = append(out, Invoice{ID: r.ID.String(), Number: r.Number, Status: r.Status.String(), Date: apiDate(r.Date), From: apiDate(r.From), To: apiDate(r.To),
			Reference: strings.TrimSpace(r.Note)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out, nil
}

// InvoiceFor is the client's invoice for the period from to: one whose service starts in it, or
// dated within it — nil if there is none.
func (c *Client) InvoiceFor(client string, from, to time.Time) (*Invoice, error) {
	return c.InvoiceForOrder(client, "", false, from, to)
}

// InvoiceForOrder is InvoiceFor, and with shared — the client has an invoice per order number
// this month — only one made for reference.
func (c *Client) InvoiceForOrder(client, reference string, shared bool, from, to time.Time) (*Invoice, error) {
	contact, err := c.ContactID(client)
	if err != nil {
		return nil, err
	}
	invoices, err := c.Invoices(contact)
	if err != nil {
		return nil, err
	}
	within := func(t time.Time) bool { return !t.IsZero() && !t.Before(from) && !t.After(to) }
	reference = strings.TrimSpace(reference)
	var unknown []string
	for i := len(invoices) - 1; i >= 0; i-- {
		in := invoices[i]
		if !within(in.From) && !within(in.Date) {
			continue
		}
		if !shared || ofOrder(in.Reference, reference) {
			return &invoices[i], nil
		}
		if in.Reference == "" {
			unknown = append(unknown, in.Number)
		}
	}
	// One there without an order number — written by hand, say —: maybe this order's. Said,
	// the draft made all the same.
	if len(unknown) > 0 {
		logger.Printf("WARNING: %s has invoice %s for the period without an order number in its internal note; if it is order %s's, enter the number there and delete the new draft",
			client, strings.Join(unknown, ", "), reference)
	}
	return nil, nil
}

// ofOrder says whether an invoice's internal note names the order: the number in it, "PO
// 4500000777" too; no order, an empty note.
func ofOrder(note, reference string) bool {
	if reference == "" {
		return note == ""
	}
	return strings.Contains(note, reference)
}

// NextInvoiceNumber is the number the next invoice gets, as sevDesk's number range says: "0205".
// sevDesk counts on when an invoice is issued, not for a draft — as its own page does, a draft
// takes the next number, and a draft deleted leaves no gap.
func (c *Client) NextInvoiceNumber() (string, error) {
	var seq struct {
		Format string      `json:"format"`
		Next   json.Number `json:"nextSequence"`
	}
	if err := c.call(http.MethodGet, "/SevSequence/Factory/getByType", url.Values{"objectType": {"Invoice"}, "type": {"RE"}}, nil, "", &seq); err != nil {
		return "", err
	}
	if seq.Next == "" {
		return "", errors.New("sevDesk: no next invoice number")
	}
	format := seq.Format
	if format == "" {
		format = "%NUMBER"
	}
	next, err := strconv.Atoi(seq.Next.String())
	if err != nil {
		return "", fmt.Errorf("sevDesk: the next invoice number %q: %w", seq.Next, err)
	}
	// A draft takes its number before sevDesk counts on: one there — another client's of the same
	// run, say — has it already, the next is taken. Width as sevDesk's: "104" after "0103".
	drafts, err := c.draftNumbers()
	if err != nil {
		return "", err
	}
	width := len(seq.Next.String())
	for {
		number := strings.ReplaceAll(format, "%NUMBER", fmt.Sprintf("%0*d", width, next))
		if strings.Contains(number, "%") {
			return "", fmt.Errorf("sevDesk: the invoice numbers' format %q is not one known here", seq.Format)
		}
		if !drafts[number] {
			return number, nil
		}
		next++
	}
}

// draftNumbers are the numbers the drafts there have.
func (c *Client) draftNumbers() (map[string]bool, error) {
	var raw []struct {
		Number string `json:"invoiceNumber"`
	}
	if err := c.call(http.MethodGet, "/Invoice", url.Values{"status": {"100"}, "limit": {"1000"}}, nil, "", &raw); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range raw {
		if r.Number != "" {
			out[r.Number] = true
		}
	}
	return out, nil
}

// part is an article as sevDesk has it.
type part struct {
	ID     json.Number `json:"id"`
	Number string      `json:"partNumber"`
	Name   string      `json:"name"`
	Text   string      `json:"text"`
	Price  json.Number `json:"price"`
	Tax    json.Number `json:"taxRate"`
	Unity  struct {
		ID json.Number `json:"id"`
	} `json:"unity"`
}

// articleByNumber is the article with that number.
func (c *Client) articleByNumber(number string) (part, error) {
	var parts []part
	if err := c.call(http.MethodGet, "/Part", url.Values{"partNumber": {number}}, nil, "", &parts); err != nil {
		return part{}, err
	}
	for _, p := range parts {
		if p.Number == number {
			return p, nil
		}
	}
	return part{}, fmt.Errorf("sevDesk: no article numbered %q", number)
}

// templateFields are what an invoice takes over from the client's last one: as sevDesk's page
// takes the contact's data, and the texts written for this client.
var templateFields = []string{
	"address", "addressName", "addressStreet", "addressZip", "addressCity", "addressCountry",
	"contactPerson", "paymentMethod", "timeToPay", "taxType", "taxText", "taxRule", "taxSet",
	"currency", "showNet", "smallSettlement", "headText", "footText", "customerInternalNote",
	"einvoiceReference", "propertyIsEInvoice", "discount", "discountTime", "taxRate",
}

// CreateInvoiceDraft makes a draft invoice for the hours: the client's last invoice its template
// — address, texts, contact person, payment, tax — the article's position, the service period,
// today's date and the next number. The client's first invoice is made by hand.
func (c *Client) CreateInvoiceDraft(spec InvoiceSpec) (Invoice, error) {
	hours := spec.Hours
	if len(spec.Positions) > 0 {
		hours = 0
		for _, p := range spec.Positions {
			hours += p.Hours
		}
	}
	if hours <= 0 {
		return Invoice{}, fmt.Errorf("sevDesk: no hours to invoice (%.2f)", hours)
	}
	contact, err := c.ContactID(spec.Client)
	if err != nil {
		return Invoice{}, err
	}
	invoices, err := c.Invoices(contact)
	if err != nil {
		return Invoice{}, err
	}
	if len(invoices) == 0 {
		return Invoice{}, fmt.Errorf("sevDesk: no invoice to %s yet to take as the template: write the first by hand", spec.Client)
	}
	last := invoices[len(invoices)-1]
	var full []map[string]any
	if err := c.call(http.MethodGet, "/Invoice/"+last.ID, nil, nil, "", &full); err != nil || len(full) == 0 {
		return Invoice{}, fmt.Errorf("sevDesk: the last invoice %s: %v", last.Number, err)
	}
	lines := spec.Positions
	if len(lines) == 0 {
		lines = []PositionSpec{{ArticleNo: spec.ArticleNo, Hours: spec.Hours}}
	}
	articles := map[string]part{}
	for _, l := range lines {
		no := l.ArticleNo
		if no == "" {
			no = spec.ArticleNo
		}
		if _, ok := articles[no]; ok {
			continue
		}
		a, err := c.articleByNumber(no)
		if err != nil {
			return Invoice{}, err
		}
		articles[no] = a
	}
	number, err := c.NextInvoiceNumber()
	if err != nil {
		return Invoice{}, err
	}
	date := spec.Date
	if date.IsZero() {
		date = time.Now()
	}
	head := map[string]any{}
	for _, k := range templateFields {
		if v, ok := full[0][k]; ok && v != nil {
			head[k] = v
		}
	}
	// The header as the last one's, its number the new one: "Rechnungs Nr. 0205".
	header, _ := full[0]["header"].(string)
	if header == "" || last.Number == "" || !strings.Contains(header, last.Number) {
		header = "Rechnung Nr. " + last.Number
	}
	header = strings.ReplaceAll(header, last.Number, number)
	// Fields sevDesk will not have empty: the template's, else none.
	for k, v := range map[string]any{"taxRate": 0, "discount": 0, "taxType": "default", "currency": "EUR", "showNet": true} {
		if _, ok := head[k]; !ok {
			head[k] = v
		}
	}
	if spec.Reference != "" || spec.Shared {
		// An order number written into the last one's texts as a number, not [%REFNUMMER%]: the
		// new one's there too.
		if before, _ := full[0]["customerInternalNote"].(string); strings.TrimSpace(before) != "" && strings.TrimSpace(before) != spec.Reference {
			for _, k := range []string{"headText", "footText"} {
				if text, ok := head[k].(string); ok {
					head[k] = strings.ReplaceAll(text, strings.TrimSpace(before), spec.Reference)
				}
			}
		}
		head["customerInternalNote"] = spec.Reference // the order number, the foot text's [%REFNUMMER%]
	}
	for k, v := range map[string]any{
		"objectName":        "Invoice",
		"mapAll":            true,
		"invoiceNumber":     number,
		"header":            header,
		"contact":           ref{contact, "Contact"},
		"invoiceDate":       date.Format("02.01.2006"),
		"deliveryDate":      spec.From.Format("02.01.2006"),
		"deliveryDateUntil": spec.To.Format("02.01.2006"),
		"status":            100,
		"invoiceType":       "RE",
	} {
		head[k] = v
	}
	var positions []map[string]any
	for _, l := range lines {
		no := l.ArticleNo
		if no == "" {
			no = spec.ArticleNo
		}
		article := articles[no]
		price, _ := article.Price.Float64()
		rate, _ := article.Tax.Float64()
		text := article.Text
		if l.Note != "" && len(lines) > 1 {
			text = strings.TrimSpace(text + "\n" + l.Note) // which project's hours
		}
		positions = append(positions, map[string]any{
			"objectName": "InvoicePos",
			"mapAll":     true,
			"part":       ref{article.ID.String(), "Part"},
			"name":       article.Name,
			"text":       text,
			"quantity":   l.Hours,
			"price":      price,
			"taxRate":    rate,
			"unity":      ref{article.Unity.ID.String(), "Unity"},
		})
	}
	// The order matters to sevDesk, and all four are sent.
	body := struct {
		Invoice          map[string]any   `json:"invoice"`
		InvoicePosSave   []map[string]any `json:"invoicePosSave"`
		InvoicePosDelete any              `json:"invoicePosDelete"`
		DiscountSave     any              `json:"discountSave"`
		DiscountDelete   any              `json:"discountDelete"`
	}{head, positions, nil, nil, nil}
	data, err := json.Marshal(body)
	if err != nil {
		return Invoice{}, err
	}
	var saved struct {
		Invoice struct {
			ID     json.Number `json:"id"`
			Number string      `json:"invoiceNumber"`
			Status json.Number `json:"status"`
		} `json:"invoice"`
	}
	if err := c.call(http.MethodPost, "/Invoice/Factory/saveInvoice", nil, bytes.NewReader(data), "application/json", &saved); err != nil {
		return Invoice{}, err
	}
	out := Invoice{ID: saved.Invoice.ID.String(), Number: saved.Invoice.Number, Status: saved.Invoice.Status.String(), Date: date, From: spec.From, To: spec.To}
	if out.Number == "" {
		out.Number = number
	}
	if out.Status == "" {
		out.Status = "100"
	}
	if _, err := strconv.Atoi(strings.TrimLeft(out.ID, "0")); out.ID == "" || err != nil {
		return out, errors.New("sevDesk: the invoice saved gave no id")
	}
	return out, nil
}

// Drafter is the customer invoice's draft by the API, as the harvest package asks for it.
type Drafter struct{ Client *Client }

// Find is the client's invoice for the period, nil if there is none.
func (d Drafter) Find(report *harvest.ReportData) (*harvest.APIInvoice, error) {
	invoice, err := d.Client.InvoiceForOrder(report.ClientName, report.Reference, report.Shared, report.PeriodFrom, report.PeriodTo)
	if err != nil || invoice == nil {
		return nil, err
	}
	return &harvest.APIInvoice{Number: invoice.Number, Draft: invoice.Draft()}, nil
}

// Create makes the draft for the report's hours: the article and order number configured.
func (d Drafter) Create(cfg harvest.SevDeskConfig, report *harvest.ReportData) (*harvest.APIInvoice, error) {
	spec := InvoiceSpec{
		Client: report.ClientName, ArticleNo: cfg.ProductNum, Hours: report.TotalHours,
		From: report.PeriodFrom, To: report.PeriodTo, Reference: cfg.ReferenceNum, Shared: report.Shared,
	}
	for _, p := range report.Positions {
		spec.Positions = append(spec.Positions, PositionSpec{ArticleNo: p.ArticleNo, Hours: p.Hours, Note: p.Project})
	}
	invoice, err := d.Client.CreateInvoiceDraft(spec)
	if err != nil {
		return nil, err
	}
	return &harvest.APIInvoice{Number: invoice.Number, Draft: invoice.Draft()}, nil
}
