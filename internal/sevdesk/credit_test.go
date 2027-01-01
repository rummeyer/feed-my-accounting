package sevdesk

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/einvoice"
	"feed-my-accounting/internal/email"
)

// Credit notes as the PDF reader gives them, made up in the layouts of the real ones.
const (
	amazonCreditEU = "\n\nRechnungskorrektur\nVersendungsland: Italien\nGesamtpreis\n-55,70 €\nRechnungsdetails\nBelegnr.\nIT0000BBBBC\nZurückerstattet \nDies ist eine Gutschrift / Rechnungskorrektur für die\n \nRechnungsnummer \nIT0000AAAAI\nVerkauft von \nMuster Funk Inc. \nUSt-IDNr. IT00000000000\nRechnungsdatum \n/Lieferdatum\n28 Dezember 2026\nRechnungsnummer\nIT0000BBBBC\nOriginalrechnungsnummer\nIT0000AAAAI\nZahlbetrag\n-55,70 €\nwww.amazon.de/contact-us\nUSt.\u00a0%\n \nZwischensumme\n(ohne\u00a0USt.)\nUSt.\n0%\n-55,70 €\n0,00 €\nUSt. Gesamt\n-55,70 €\n0,00 €\n(1) Steuerfrei - Innergemeinschaftliche Lieferung - Artikel 138"
	amazonCreditDE = "\n\nRechnungskorrektur\nUSt.\u00a0%\n \nZwischensumme\n(ohne\u00a0USt.)\nUSt.\n19%\n-27,64 €\n-5,25 €\nUSt. Gesamt\n-27,64 €\n-5,25 €\nGesamtpreis\n-32,89 €\nDies ist eine Gutschrift / Rechnungskorrektur für die\n \nRechnungsnummer \nDE0000AAAAI\nVerkauft von \nMuster Kabel Inc. \nRechnungsdatum \n/Lieferdatum\n04 August 2026\nRechnungsnummer\nDE0000BBBBC\nOriginalrechnungsnummer\nDE0000AAAAI\nwww.amazon.de/contact-us"
	anthropicCN    = "\nRefund\nInvoice number\nAAAA0000-00000001\nReceipt number\n1-1\nDate issued\nDecember 19, 2026\nAnthropic Ireland, Limited\nDublin\n€6.10 refunded on December 19, 2026\nPrepaid extra usage\n1\n€170.00\n0%\n€170.00\nSubtotal\n€170.00\nTotal\n€170.00\nAmount paid\n€170.00\n(AAAA0000-00000001-CN-01) Prepaid extra usage\n-€6.10\nCredited subtotal\n-€6.10\nCredited total\n-€6.10\nAdjusted invoice total\n€163.90\n1-1 · €6.10 refunded on December 19, 2026"
	appStoreCredit = "\nGuthaben\n1.\tOktober\t2025\nBestellnummer:\nMNM0000001-1\niCloud+\n-0,33\t€\nZwischensumme\n-0,28\t€\nMehrwertsteuer\tin\tHöhe\tvon\t19\t%\n-0,05\t€\nMasterCard\t••••\t0000\t(Rückerstattung)\n-0,33\t€\nTM\tund\t©\t2025\tApple\tDistribution\tInternational\tLtd.,\tCork"
)

func TestReadCredit(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       Receipt
	}{
		{"Amazon from Italy", amazonCreditEU, Receipt{Supplier: "Muster Funk Inc.", Number: "IT0000BBBBC", Date: date(2026, 12, 28), Net: 55.7, Gross: 55.7, Rule: RuleIntraEU, Credit: true}},
		{"Amazon in Germany", amazonCreditDE, Receipt{Supplier: "Muster Kabel Inc.", Number: "DE0000BBBBC", Date: date(2026, 8, 4), Net: 27.64, Tax: 5.25, Gross: 32.89, Rate: 19, Credit: true}},
		{"Anthropic", anthropicCN, Receipt{Supplier: "Anthropic Ireland, Limited", Number: "AAAA0000-00000001-CN-01", Date: date(2026, 12, 19), Net: 6.1, Gross: 6.1, Rule: RuleReverseEU, Credit: true}},
		{"App Store", appStoreCredit, Receipt{Supplier: appleSupplier, Number: "MNM0000001-1", Date: date(2025, 10, 1), Net: 0.28, Tax: 0.05, Gross: 0.33, Rate: 19, Credit: true}},
	} {
		got, ok := ReadText(c.text)
		if !ok || got.Date.Format(time.DateOnly) != c.want.Date.Format(time.DateOnly) {
			t.Errorf("%s: %+v %v", c.name, got, ok)
			continue
		}
		got.Date, got.Due, c.want.Date = time.Time{}, time.Time{}, time.Time{}
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
	// Two credit notes on one refund, or sums that differ: left to the Autobox.
	for name, text := range map[string]string{
		"two":     strings.Replace(anthropicCN, "Credited subtotal", "(AAAA0000-00000001-CN-02) More\n-€1.00\nCredited subtotal", 1),
		"differs": strings.Replace(anthropicCN, "Credited total\n-€6.10", "Credited total\n-€7.10", 1),
		"VAT":     strings.Replace(anthropicCN, "0%", "23%", 1),
	} {
		if r, ok := ReadText(text); ok {
			t.Errorf("%s: read as %+v", name, r)
		}
	}
}

// A credit note's number is its own; the invoice it is for is named first.
func TestAmazonCreditNumber(t *testing.T) {
	if m := amazonNumber.FindStringSubmatch(amazonFor.ReplaceAllString(amazonCreditEU, "")); m == nil || m[1] != "IT0000BBBBC" {
		t.Errorf("number %v", m)
	}
}

func TestCreditFromFacts(t *testing.T) {
	f := einvoice.Facts{Number: "GS-1", TypeCode: "381", Date: date(2026, 12, 17), Seller: "Beispiel Versand", SellerVAT: "DE000000001",
		Currency: "EUR", Net: 9.32, Tax: 1.77, Gross: 11.09, Taxes: []einvoice.TaxPart{{Category: "S", Rate: 19, Basis: 9.32, Amount: 1.77}}}
	if r, ok := fromFacts(f); !ok || !r.Credit || r.Gross != 11.09 {
		t.Errorf("a credit note: %+v %v", r, ok)
	}
	f.TypeCode, f.Net, f.Tax, f.Gross = "380", -9.32, -1.77, -11.09
	if r, ok := fromFacts(f); !ok || !r.Credit || r.Gross != 11.09 || r.Tax != 1.77 {
		t.Errorf("an invoice below zero: %+v %v", r, ok)
	}
}

// Filed as income on the same account, the sums positive, its tax set one offered for income.
func TestFileCredit(t *testing.T) {
	fake := &fakeSevdesk{legacy: true}
	server := httptest.NewServer(fake)
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	for _, c := range []struct{ text, set string }{{amazonCreditEU, "89402"}, {anthropicCN, "89402"}, {amazonCreditDE, ""}} {
		r, ok := ReadText(c.text)
		if !ok {
			t.Fatal("not read")
		}
		if err := File(client, r, "6815", email.Attachment{Filename: "gutschrift.pdf", Data: []byte("%PDF")}); err != nil {
			t.Fatal(err)
		}
		var s struct {
			Voucher        map[string]any   `json:"voucher"`
			VoucherPosSave []map[string]any `json:"voucherPosSave"`
		}
		if err := json.Unmarshal([]byte(fake.saved), &s); err != nil {
			t.Fatal(err)
		}
		v, pos := s.Voucher, s.VoucherPosSave[0]
		if v["creditDebit"] != "D" || pos["sumGross"] != r.Gross || r.Gross <= 0 || pos["accountingType"].(map[string]any)["id"] != "72" {
			t.Errorf("%s: voucher %v, position %v", r.Number, v, pos)
		}
		id := ""
		if set, ok := v["taxSet"].(map[string]any); ok {
			id, _ = set["id"].(string)
		}
		if id != c.set {
			t.Errorf("%s: tax set %q, want %q", r.Number, id, c.set)
		}
	}
}

// On bookkeeping 2.0 a credit note is mailed, and said to be unread; nothing is booked.
func TestCreditMailedOn2(t *testing.T) {
	fake := &fakeSevdesk{}
	server := httptest.NewServer(fake)
	defer server.Close()
	cfg := &config.Config{Dir: t.TempDir(), Accounting: config.AccountingConfig{Provider: config.ProviderSevdeskAPI,
		Sevdesk: config.SevdeskAPIConfig{Token: "secret-token", Amazon: "6815"}}}
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	r, _ := ReadText(amazonCreditDE)
	mailed := 0
	err := deliverRead(cfg, client, r, "6815", "Amazon", email.Attachment{Filename: "gutschrift.pdf"}, func(string, email.Attachment) error { mailed++; return nil })
	if err != nil || mailed != 1 || fake.saved != "" || len(Unreads(cfg)) != 1 {
		t.Errorf("%v, mailed %d, saved %q, unread %v", err, mailed, fake.saved, Unreads(cfg))
	}
}
