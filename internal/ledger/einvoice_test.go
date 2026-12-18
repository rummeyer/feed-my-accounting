package ledger

import (
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/einvoice"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/pdfdoc"
)

// eInvoice is a PDF with an e-invoice inside, made up: its number and order as given; extra
// makes the page differ, the file another.
func eInvoice(t *testing.T, number, order, extra string) []byte {
	t.Helper()
	doc := pdfdoc.New()
	doc.AddPage()
	doc.SetFont("Helvetica", "", 10)
	doc.Text(20, 20, "Rechnung "+number+extra)
	page, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	xml := `<rsm:CrossIndustryInvoice xmlns:rsm="urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100"
 xmlns:ram="urn:un:unece:uncefact:data:standard:ReusableAggregateBusinessInformationEntity:100">
 <rsm:ExchangedDocument><ram:ID>` + number + `</ram:ID><ram:TypeCode>380</ram:TypeCode></rsm:ExchangedDocument>
 <rsm:SupplyChainTradeTransaction>
  <ram:ApplicableHeaderTradeAgreement>
   <ram:SellerTradeParty><ram:Name>Beispiel Versand</ram:Name>
    <ram:SpecifiedTaxRegistration><ram:ID schemeID="VA">DE000000001</ram:ID></ram:SpecifiedTaxRegistration></ram:SellerTradeParty>
   <ram:SellerOrderReferencedDocument><ram:IssuerAssignedID>` + order + `</ram:IssuerAssignedID></ram:SellerOrderReferencedDocument>
  </ram:ApplicableHeaderTradeAgreement>
  <ram:ApplicableHeaderTradeSettlement><ram:InvoiceCurrencyCode>EUR</ram:InvoiceCurrencyCode>
   <ram:SpecifiedTradeSettlementHeaderMonetarySummation><ram:GrandTotalAmount>11.09</ram:GrandTotalAmount></ram:SpecifiedTradeSettlementHeaderMonetarySummation>
  </ram:ApplicableHeaderTradeSettlement>
 </rsm:SupplyChainTradeTransaction>
</rsm:CrossIndustryInvoice>`
	pdf, err := einvoice.Hybrid(page, []byte(xml), "Rechnung", "Beispiel Versand", time.Date(2026, 12, 18, 9, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	return pdf
}

// An invoice mailed by the shop and the same downloaded from its portal are one: by the
// e-invoice's number, whatever the files; a download without XML by its order and the number on
// its page — by the order alone when that is not read.
func TestLedgerKnowsAnEInvoiceFromAnySource(t *testing.T) {
	l := LedgerOf(&config.Config{Dir: t.TempDir()})
	mailed := email.Attachment{Filename: "12_2026_Rechnung_Shop_18122026.pdf", Data: eInvoice(t, "INV-1", "999-1", ""), Key: "<m1@example.com>/INV-1.pdf"}
	if err := l.Record("Shop-Mail", []email.Attachment{mailed}); err != nil {
		t.Fatal(err)
	}
	same := email.Attachment{Filename: "12_2026_Rechnung_Shop_17122026.pdf", Data: eInvoice(t, "INV-1", "999-1", " (Download)"), Key: "999-1#1", Order: "999-1"}
	if _, ok, _ := l.Sent("Shop", same); !ok {
		t.Error("the same e-invoice, downloaded: sent already")
	}
	plain := email.Attachment{Filename: "12_2026_Rechnung_Shop_17122026.pdf", Data: []byte("%PDF-1.4 no XML"), Key: "999-1#1", Order: "999-1"}
	if _, ok, _ := l.Sent("Shop", plain); !ok {
		t.Error("the order's invoice without XML, its e-invoice mailed: sent already")
	}
	// Its number read from the page: the same number is the same invoice; another number of the
	// same order is the order's second invoice — new.
	if _, ok, _ := l.Sent("Shop", email.Attachment{Filename: "y.pdf", Data: []byte("%PDF-1.4 page 1"), Order: "999-1", Number: "INV-1"}); !ok {
		t.Error("the download with the e-invoice's number: sent already")
	}
	if _, ok, _ := l.Sent("Shop", email.Attachment{Filename: "z.pdf", Data: []byte("%PDF-1.4 page 2"), Order: "999-1", Number: "INV-9"}); ok {
		t.Error("the order's second invoice, by its number, is new")
	}
	other := email.Attachment{Filename: "x.pdf", Data: eInvoice(t, "INV-2", "999-1", ""), Key: "999-1#2", Order: "999-1"}
	if _, ok, _ := l.Sent("Shop", other); ok {
		t.Error("a second e-invoice of the same order is new")
	}
	// Two downloads without XML of one order are two invoices.
	if err := l.Record("Shop", []email.Attachment{{Filename: "a.pdf", Data: []byte("%PDF-1.4 a"), Key: "777-1#1", Order: "777-1"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := l.Sent("Shop", email.Attachment{Filename: "b.pdf", Data: []byte("%PDF-1.4 b"), Key: "777-1#2", Order: "777-1"}); ok {
		t.Error("the order's second invoice is new")
	}
	// The other way round: downloaded without XML first, its e-invoice mailed after.
	if _, ok, _ := l.Sent("Shop-Mail", email.Attachment{Filename: "c.pdf", Data: eInvoice(t, "INV-7", "777-1", ""), Key: "<m2@example.com>/INV-7.pdf"}); !ok {
		t.Error("the e-invoice of an order downloaded without XML: sent already")
	}
}
