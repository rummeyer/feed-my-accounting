package einvoice

import (
	"reflect"
	"testing"
	"time"
)

// factsXML is an invoice as a shop mails it, Factur-X: made up, its order number the seller's,
// its tax total once in euros and once in another currency.
const factsXML = `<?xml version="1.0" encoding="UTF-8"?>
<rsm:CrossIndustryInvoice xmlns:rsm="urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100"
  xmlns:ram="urn:un:unece:uncefact:data:standard:ReusableAggregateBusinessInformationEntity:100"
  xmlns:udt="urn:un:unece:uncefact:data:standard:UnqualifiedDataType:100">
 <rsm:ExchangedDocument>
  <ram:ID>DE1TESTINV01</ram:ID>
  <ram:TypeCode>380</ram:TypeCode>
  <ram:IssueDateTime><udt:DateTimeString format="102">20261217</udt:DateTimeString></ram:IssueDateTime>
 </rsm:ExchangedDocument>
 <rsm:SupplyChainTradeTransaction>
  <ram:ApplicableHeaderTradeAgreement>
   <ram:BuyerReference>999-0000000-0000001</ram:BuyerReference>
   <ram:SellerTradeParty>
    <ram:Name>Beispiel Versand S.à r.l.</ram:Name>
    <ram:SpecifiedTaxRegistration><ram:ID schemeID="VA">DE000000001</ram:ID></ram:SpecifiedTaxRegistration>
   </ram:SellerTradeParty>
   <ram:SellerOrderReferencedDocument><ram:IssuerAssignedID>999-0000000-0000001</ram:IssuerAssignedID></ram:SellerOrderReferencedDocument>
  </ram:ApplicableHeaderTradeAgreement>
  <ram:ApplicableHeaderTradeSettlement>
   <ram:InvoiceCurrencyCode>EUR</ram:InvoiceCurrencyCode>
   <ram:ApplicableTradeTax>
    <ram:CalculatedAmount>1.77</ram:CalculatedAmount><ram:TypeCode>VAT</ram:TypeCode>
    <ram:BasisAmount>9.32</ram:BasisAmount><ram:CategoryCode>S</ram:CategoryCode>
    <ram:RateApplicablePercent>19.0</ram:RateApplicablePercent>
   </ram:ApplicableTradeTax>
   <ram:SpecifiedTradeSettlementHeaderMonetarySummation>
    <ram:LineTotalAmount>9.32</ram:LineTotalAmount>
    <ram:TaxBasisTotalAmount>9.32</ram:TaxBasisTotalAmount>
    <ram:TaxTotalAmount currencyID="CHF">1.66</ram:TaxTotalAmount>
    <ram:TaxTotalAmount currencyID="EUR">1.77</ram:TaxTotalAmount>
    <ram:GrandTotalAmount>11.09</ram:GrandTotalAmount>
   </ram:SpecifiedTradeSettlementHeaderMonetarySummation>
  </ram:ApplicableHeaderTradeSettlement>
 </rsm:SupplyChainTradeTransaction>
</rsm:CrossIndustryInvoice>`

func TestReadFacts(t *testing.T) {
	f, err := ReadFacts([]byte(factsXML))
	if err != nil {
		t.Fatal(err)
	}
	want := Facts{Number: "DE1TESTINV01", TypeCode: "380", Date: time.Date(2026, 12, 17, 0, 0, 0, 0, time.Local),
		Seller: "Beispiel Versand S.à r.l.", SellerVAT: "DE000000001", Order: "999-0000000-0000001", Currency: "EUR",
		Net: 9.32, Tax: 1.77, Gross: 11.09}
	want.Taxes = []TaxPart{{Category: "S", Rate: 19, Basis: 9.32, Amount: 1.77}}
	if !reflect.DeepEqual(f, want) {
		t.Errorf("read\n%+v, want\n%+v", f, want)
	}
	if f.ID() != "DE000000001/DE1TESTINV01" {
		t.Errorf("ID %q", f.ID())
	}
	if _, err := ReadFacts([]byte(`<Invoice/>`)); err == nil {
		t.Error("UBL or anything else is not read")
	}
}

// An invoice made here, inside its PDF, is read back from it; a PDF without one is none.
func TestFactsFromPDF(t *testing.T) {
	inv := sample()
	pdf, err := PDF(inv, nil, time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	f, ok := FactsFromPDF(pdf)
	if !ok {
		t.Fatal("not read")
	}
	if f.Number != "0204" || f.Order != "4500012345" || f.ID() != "DE123456789/0204" || f.Net != 20000 || f.Gross != 23800 || f.Tax != 3800 {
		t.Errorf("read %+v", f)
	}
	page, err := Render(inv, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := FactsFromPDF(page); ok {
		t.Error("a PDF without XML has none")
	}
	if _, ok := FactsFromPDF([]byte("not a pdf")); ok {
		t.Error("not a PDF")
	}
}
