package sevdesk

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeInvoices answers as sevDesk does for a customer invoice: a contact, its invoices, the
// number range and an article; the draft saved kept.
type fakeInvoices struct {
	saved  string
	drafts string // the drafts there, by status=100: invoiceNumber objects
}

func (f *fakeInvoices) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/Contact":
		_, _ = io.WriteString(w, `{"objects":[{"id":"7","name":"Muster  GmbH"},{"id":"8","name":"Muster GmbH & Co. KG"}]}`)
	case r.URL.Path == "/Invoice" && r.URL.Query().Get("status") == "100":
		_, _ = io.WriteString(w, `{"objects":[`+f.drafts+`]}`)
	case r.URL.Path == "/Invoice" && r.URL.Query().Get("contact[id]") == "7":
		_, _ = io.WriteString(w, `{"objects":[
			{"id":"101","invoiceNumber":"0102","status":"1000","invoiceType":"RE","invoiceDate":"2026-10-30T00:00:00+01:00","deliveryDate":"2026-10-01T00:00:00+02:00","deliveryDateUntil":"2026-10-31T00:00:00+01:00"},
			{"id":"99","invoiceNumber":"0101","status":"1000","invoiceType":"SR","invoiceDate":"2026-11-02T00:00:00+01:00"},
			{"id":"102","invoiceNumber":"0103","status":"200","invoiceType":"RE","invoiceDate":"2026-11-30T00:00:00+01:00","deliveryDate":"2026-11-01T00:00:00+01:00","deliveryDateUntil":"2026-11-30T00:00:00+01:00","customerInternalNote":"4500000001"}]}`)
	case r.URL.Path == "/Invoice/102":
		_, _ = io.WriteString(w, `{"objects":[{"id":"102","invoiceNumber":"0103","header":"Rechnungs Nr. 0103","address":"Muster GmbH\nMusterweg 1\n12345 Musterstadt",
			"headText":"<p>zu Ihrer Bestellung 4500000001</p>","footText":"<p>Bestellung Nr. [%REFNUMMER%]</p>","customerInternalNote":"4500000001","contactPerson":{"id":"5","objectName":"SevUser"},
			"paymentMethod":{"id":"6","objectName":"PaymentMethod"},"timeToPay":"14","taxType":"default","currency":"EUR","showNet":"1","sumGross":"999","status":"200"}]}`)
	case r.URL.Path == "/SevSequence/Factory/getByType":
		_, _ = io.WriteString(w, `{"objects":{"format":"0%NUMBER","nextSequence":"104"}}`)
	case r.URL.Path == "/Part":
		if r.URL.Query().Get("partNumber") == "0103" {
			_, _ = io.WriteString(w, `{"objects":[{"id":"56","partNumber":"0103","name":"Entwicklung","text":"Abrechnung in Stunden","price":"100","taxRate":"19","unity":{"id":"9"}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"objects":[{"id":"55","partNumber":"0102","name":"Beratung","text":"Abrechnung in Stunden","price":"120","taxRate":"19","unity":{"id":"9"}}]}`)
	case r.URL.Path == "/Invoice/Factory/saveInvoice":
		data, _ := io.ReadAll(r.Body)
		f.saved = string(data)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"objects":{"invoice":{"id":"103","invoiceNumber":"0104","status":"100"}}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestInvoiceDraft(t *testing.T) {
	fake := &fakeInvoices{}
	server := httptest.NewServer(fake)
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local)

	// December: none yet; November's the open one; the cancellation is no invoice of a month.
	if got, err := client.InvoiceFor("muster gmbh", from, to); err != nil || got != nil {
		t.Fatalf("December: %+v, %v", got, err)
	}
	nov, err := client.InvoiceFor("Muster GmbH", from.AddDate(0, -1, 0), from.AddDate(0, 0, -1))
	if err != nil || nov == nil || nov.Number != "0103" || nov.Draft() {
		t.Fatalf("November: %+v, %v", nov, err)
	}
	if _, err := client.InvoiceFor("Muster", from, to); err == nil {
		t.Error("a client by part of its name taken")
	}

	got, err := client.CreateInvoiceDraft(InvoiceSpec{Client: "Muster GmbH", ArticleNo: "0102", Hours: 80.5, From: from, To: to,
		Reference: "4500000002", Date: time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Number != "0104" || !got.Draft() {
		t.Errorf("draft %+v", got)
	}
	for _, want := range []string{
		`"invoiceNumber":"0104"`, `"header":"Rechnungs Nr. 0104"`, `"status":100`, `"invoiceType":"RE"`,
		`"contact":{"id":"7","objectName":"Contact"}`, `"invoiceDate":"31.12.2026"`, `"deliveryDate":"01.12.2026"`, `"deliveryDateUntil":"31.12.2026"`,
		`"customerInternalNote":"4500000002"`, `"headText":"\u003cp\u003ezu Ihrer Bestellung 4500000002\u003c/p\u003e"`, `"footText":"\u003cp\u003eBestellung Nr. [%REFNUMMER%]\u003c/p\u003e"`,
		`"contactPerson":{"id":"5","objectName":"SevUser"}`, `"timeToPay":"14"`, `"address":"Muster GmbH\nMusterweg 1\n12345 Musterstadt"`,
		`"part":{"id":"55","objectName":"Part"}`, `"quantity":80.5`, `"price":120`, `"taxRate":19`, `"name":"Beratung"`,
		`"invoicePosDelete":null,"discountSave":null,"discountDelete":null`,
	} {
		if !strings.Contains(fake.saved, want) {
			t.Errorf("draft without %s:\n%s", want, fake.saved)
		}
	}
	// The last one's sums and state are not taken over.
	for _, not := range []string{`"sumGross"`, `"status":"200"`, `"id":"102"`} {
		if strings.Contains(fake.saved, not) {
			t.Errorf("draft with %s", not)
		}
	}
}

// A client with an invoice per order number: November's is found only by its own; a draft's
// number taken, the next is; a line per project, its name beneath the article's text.
func TestInvoiceDraftPerOrder(t *testing.T) {
	fake := &fakeInvoices{drafts: `{"invoiceNumber":"0104"},{"invoiceNumber":"0105"}`}
	server := httptest.NewServer(fake)
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	nov0, nov1 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local), time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local)

	if got, err := client.InvoiceForOrder("Muster GmbH", "4500000009", true, nov0, nov1); err != nil || got != nil {
		t.Errorf("another order's: %+v, %v", got, err)
	}
	if got, err := client.InvoiceForOrder("Muster GmbH", "4500000001", true, nov0, nov1); err != nil || got == nil || got.Number != "0103" {
		t.Errorf("its own order's: %+v, %v", got, err)
	}
	if got, err := client.InvoiceForOrder("Muster GmbH", "4500000009", false, nov0, nov1); err != nil || got == nil {
		t.Errorf("one invoice a month: any of the month's: %+v, %v", got, err)
	}
	if got, err := client.InvoiceForOrder("Muster GmbH", "00000001", true, nov0, nov1); err != nil || got == nil {
		t.Errorf("the number in the note: %+v, %v", got, err)
	}
	if got, err := client.InvoiceForOrder("Muster GmbH", "", true, nov0, nov1); err != nil || got != nil {
		t.Errorf("no order: only a note empty: %+v, %v", got, err)
	}

	if n, err := client.NextInvoiceNumber(); err != nil || n != "0106" {
		t.Errorf("next number %q, %v; want 0106, past the drafts", n, err)
	}

	dec0, dec1 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local), time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local)
	// The client's invoices per order: the note this one's, empty too — not the last one's.
	if _, err := client.CreateInvoiceDraft(InvoiceSpec{Client: "Muster GmbH", ArticleNo: "0102", Hours: 1, From: dec0, To: dec1, Shared: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fake.saved, `"customerInternalNote":""`) {
		t.Errorf("the last invoice's order number taken:\n%s", fake.saved)
	}
	if _, err := client.CreateInvoiceDraft(InvoiceSpec{Client: "Muster GmbH", ArticleNo: "0102", From: dec0, To: dec1, Reference: "4500000002",
		Positions: []PositionSpec{{ArticleNo: "0102", Hours: 40, Note: "Portal"}, {ArticleNo: "0103", Hours: 12.5, Note: "App"}}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"invoiceNumber":"0106"`, `"quantity":40`, `"quantity":12.5`, `"part":{"id":"56","objectName":"Part"}`,
		`"text":"Abrechnung in Stunden\nPortal"`, `"text":"Abrechnung in Stunden\nApp"`, `"price":100`} {
		if !strings.Contains(fake.saved, want) {
			t.Errorf("draft without %s:\n%s", want, fake.saved)
		}
	}
}
