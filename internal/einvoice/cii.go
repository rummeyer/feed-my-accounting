package einvoice

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"strings"
	"time"
)

// The XRechnung as UN/CEFACT Cross Industry Invoice (CII), XRechnung 3.0 — the syntax and the
// elements sevDesk's invoices have had, so that the books take ours as they took those.
const (
	guideline = "urn:cen.eu:en16931:2017#compliant#urn:xeinkauf.de:kosit:xrechnung_3.0"
	process   = "urn:fdc:peppol.eu:2017:poacc:billing:01:1.0"
)

// XMLName is the name the XRechnung goes by inside the PDF.
const XMLName = "xrechnung.xml"

// CII is the invoice as XRechnung: the XML a machine books from.
func CII(inv Invoice) []byte {
	var b bytes.Buffer
	w := &ciiWriter{b: &b}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<rsm:CrossIndustryInvoice xmlns:rsm="urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100" xmlns:ram="urn:un:unece:uncefact:data:standard:ReusableAggregateBusinessInformationEntity:100" xmlns:udt="urn:un:unece:uncefact:data:standard:UnqualifiedDataType:100" xmlns:qdt="urn:un:unece:uncefact:data:standard:QualifiedDataType:100" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` + "\n")

	w.open("rsm:ExchangedDocumentContext")
	w.open("ram:BusinessProcessSpecifiedDocumentContextParameter")
	w.text("ram:ID", process)
	w.close("ram:BusinessProcessSpecifiedDocumentContextParameter")
	w.open("ram:GuidelineSpecifiedDocumentContextParameter")
	w.text("ram:ID", guideline)
	w.close("ram:GuidelineSpecifiedDocumentContextParameter")
	w.close("rsm:ExchangedDocumentContext")

	w.open("rsm:ExchangedDocument")
	w.text("ram:ID", inv.Number)
	w.text("ram:TypeCode", "380") // commercial invoice
	w.date("ram:IssueDateTime", inv.Issued)
	if inv.Title != "" {
		w.open("ram:IncludedNote")
		w.text("ram:Content", inv.Title)
		w.close("ram:IncludedNote")
	}
	w.close("rsm:ExchangedDocument")

	w.open("rsm:SupplyChainTradeTransaction")
	for i, l := range inv.Lines {
		w.open("ram:IncludedSupplyChainTradeLineItem")
		w.open("ram:AssociatedDocumentLineDocument")
		w.text("ram:LineID", fmt.Sprint(i+1))
		w.close("ram:AssociatedDocumentLineDocument")
		w.open("ram:SpecifiedTradeProduct")
		w.textIf("ram:SellerAssignedID", l.ArticleNo)
		w.text("ram:Name", l.Name)
		w.textIf("ram:Description", l.Description)
		w.close("ram:SpecifiedTradeProduct")
		w.open("ram:SpecifiedLineTradeAgreement")
		w.open("ram:NetPriceProductTradePrice")
		w.text("ram:ChargeAmount", dec(l.Price*100, 4))
		w.attr("ram:BasisQuantity", "unitCode", l.Unit, "1.0000")
		w.close("ram:NetPriceProductTradePrice")
		w.close("ram:SpecifiedLineTradeAgreement")
		w.open("ram:SpecifiedLineTradeDelivery")
		w.attr("ram:BilledQuantity", "unitCode", l.Unit, dec(l.Quantity*100, 4))
		w.close("ram:SpecifiedLineTradeDelivery")
		w.open("ram:SpecifiedLineTradeSettlement")
		w.tax(inv.VATPercent, -1, -1)
		w.open("ram:SpecifiedTradeSettlementLineMonetarySummation")
		w.text("ram:LineTotalAmount", dec(l.Total(), 2))
		w.close("ram:SpecifiedTradeSettlementLineMonetarySummation")
		w.close("ram:SpecifiedLineTradeSettlement")
		w.close("ram:IncludedSupplyChainTradeLineItem")
	}

	w.open("ram:ApplicableHeaderTradeAgreement")
	w.text("ram:BuyerReference", inv.BuyerRef)
	w.party("ram:SellerTradeParty", inv.Seller, true)
	w.party("ram:BuyerTradeParty", inv.Buyer, false)
	if inv.OrderRef != "" {
		w.open("ram:BuyerOrderReferencedDocument")
		w.text("ram:IssuerAssignedID", inv.OrderRef)
		w.close("ram:BuyerOrderReferencedDocument")
	}
	for _, a := range inv.Attachments {
		w.open("ram:AdditionalReferencedDocument")
		w.text("ram:IssuerAssignedID", a.Name)
		w.text("ram:TypeCode", "916") // related document
		w.text("ram:Name", a.Name)
		w.b.WriteString(w.indent() + `<ram:AttachmentBinaryObject mimeCode="application/pdf" filename="` + esc(a.Name) + `">` + base64.StdEncoding.EncodeToString(a.Data) + "</ram:AttachmentBinaryObject>\n")
		w.close("ram:AdditionalReferencedDocument")
	}
	w.close("ram:ApplicableHeaderTradeAgreement")

	w.open("ram:ApplicableHeaderTradeDelivery")
	w.open("ram:ActualDeliverySupplyChainEvent")
	w.date("ram:OccurrenceDateTime", inv.PeriodTo)
	w.close("ram:ActualDeliverySupplyChainEvent")
	w.close("ram:ApplicableHeaderTradeDelivery")

	w.open("ram:ApplicableHeaderTradeSettlement")
	w.text("ram:PaymentReference", inv.Number)
	w.text("ram:InvoiceCurrencyCode", "EUR")
	w.open("ram:SpecifiedTradeSettlementPaymentMeans")
	w.text("ram:TypeCode", "58") // SEPA credit transfer
	w.text("ram:Information", "SEPA credit transfer")
	w.open("ram:PayeePartyCreditorFinancialAccount")
	w.text("ram:IBANID", compact(inv.Bank.IBAN))
	w.close("ram:PayeePartyCreditorFinancialAccount")
	if inv.Bank.BIC != "" {
		w.open("ram:PayeeSpecifiedCreditorFinancialInstitution")
		w.text("ram:BICID", compact(inv.Bank.BIC))
		w.close("ram:PayeeSpecifiedCreditorFinancialInstitution")
	}
	w.close("ram:SpecifiedTradeSettlementPaymentMeans")
	w.tax(inv.VATPercent, inv.Net(), inv.VAT())
	w.open("ram:BillingSpecifiedPeriod")
	w.date("ram:StartDateTime", inv.PeriodFrom)
	w.date("ram:EndDateTime", inv.PeriodTo)
	w.close("ram:BillingSpecifiedPeriod")
	w.open("ram:SpecifiedTradePaymentTerms")
	w.text("ram:Description", "Zahlbar bis "+inv.Due.Format("02.01.2006")+" ohne Abzug")
	w.date("ram:DueDateDateTime", inv.Due)
	w.close("ram:SpecifiedTradePaymentTerms")
	w.open("ram:SpecifiedTradeSettlementHeaderMonetarySummation")
	w.text("ram:LineTotalAmount", dec(inv.Net(), 2))
	w.text("ram:ChargeTotalAmount", "0.00")
	w.text("ram:AllowanceTotalAmount", "0.00")
	w.text("ram:TaxBasisTotalAmount", dec(inv.Net(), 2))
	w.attr("ram:TaxTotalAmount", "currencyID", "EUR", dec(inv.VAT(), 2))
	w.text("ram:GrandTotalAmount", dec(inv.Gross(), 2))
	w.text("ram:TotalPrepaidAmount", "0.00")
	w.text("ram:DuePayableAmount", dec(inv.Gross(), 2))
	w.close("ram:SpecifiedTradeSettlementHeaderMonetarySummation")
	w.close("ram:ApplicableHeaderTradeSettlement")
	w.close("rsm:SupplyChainTradeTransaction")
	b.WriteString("</rsm:CrossIndustryInvoice>\n")
	return b.Bytes()
}

// ciiWriter writes the XML by hand, element by element, in the order the schema wants them.
type ciiWriter struct {
	b     *bytes.Buffer
	depth int
}

func (w *ciiWriter) indent() string { return strings.Repeat("  ", w.depth+1) }

func (w *ciiWriter) open(tag string) {
	w.b.WriteString(w.indent() + "<" + tag + ">\n")
	w.depth++
}

func (w *ciiWriter) close(tag string) {
	w.depth--
	w.b.WriteString(w.indent() + "</" + tag + ">\n")
}

func (w *ciiWriter) text(tag, value string) {
	w.b.WriteString(w.indent() + "<" + tag + ">" + esc(value) + "</" + tag + ">\n")
}

func (w *ciiWriter) textIf(tag, value string) {
	if strings.TrimSpace(value) != "" {
		w.text(tag, value)
	}
}

func (w *ciiWriter) attr(tag, name, value, text string) {
	w.b.WriteString(w.indent() + "<" + tag + " " + name + `="` + esc(value) + `">` + esc(text) + "</" + tag + ">\n")
}

func (w *ciiWriter) date(tag string, t time.Time) {
	w.open(tag)
	w.attr("udt:DateTimeString", "format", "102", t.Format("20060102"))
	w.close(tag)
}

// tax is the VAT: on a line only its rate, in the header with the sums (basis and tax).
func (w *ciiWriter) tax(percent, basis, amount int64) {
	w.open("ram:ApplicableTradeTax")
	if amount >= 0 {
		w.text("ram:CalculatedAmount", dec(amount, 2))
	}
	w.text("ram:TypeCode", "VAT")
	if basis >= 0 {
		w.text("ram:BasisAmount", dec(basis, 2))
	}
	w.text("ram:CategoryCode", "S") // standard rate
	w.text("ram:RateApplicablePercent", dec(percent*100, 2))
	w.close("ram:ApplicableTradeTax")
}

func (w *ciiWriter) party(tag string, p Party, seller bool) {
	w.open(tag)
	w.text("ram:Name", p.Name)
	if seller {
		var d []string
		if p.Managers != "" {
			d = append(d, "Geschäftsführer: "+p.Managers)
		}
		if p.Register != "" {
			d = append(d, p.Register)
		}
		if len(d) > 0 {
			w.text("ram:Description", strings.Join(d, "\n"))
		}
	}
	if p.Contact != "" || p.Phone != "" || p.Email != "" {
		w.open("ram:DefinedTradeContact")
		w.textIf("ram:PersonName", p.Contact)
		if p.Phone != "" {
			w.open("ram:TelephoneUniversalCommunication")
			w.text("ram:CompleteNumber", p.Phone)
			w.close("ram:TelephoneUniversalCommunication")
		}
		if p.Email != "" {
			w.open("ram:EmailURIUniversalCommunication")
			w.text("ram:URIID", p.Email)
			w.close("ram:EmailURIUniversalCommunication")
		}
		w.close("ram:DefinedTradeContact")
	}
	w.open("ram:PostalTradeAddress")
	w.text("ram:PostcodeCode", p.Zip)
	w.text("ram:LineOne", p.Street)
	w.text("ram:CityName", p.City)
	w.text("ram:CountryID", p.CountryOr())
	w.close("ram:PostalTradeAddress")
	if p.Email != "" {
		w.open("ram:URIUniversalCommunication")
		w.attr("ram:URIID", "schemeID", "EM", p.Email)
		w.close("ram:URIUniversalCommunication")
	}
	if p.VATID != "" {
		w.open("ram:SpecifiedTaxRegistration")
		w.attr("ram:ID", "schemeID", "VA", compact(p.VATID))
		w.close("ram:SpecifiedTaxRegistration")
	}
	if seller && p.TaxNo != "" {
		w.open("ram:SpecifiedTaxRegistration")
		w.attr("ram:ID", "schemeID", "FC", p.TaxNo)
		w.close("ram:SpecifiedTaxRegistration")
	}
	w.close(tag)
}

func esc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	// Line breaks stay line breaks, as in sevDesk's: EscapeText writes them as &#xA;.
	return strings.ReplaceAll(b.String(), "&#xA;", "\n")
}

// compact is an IBAN, a BIC or a VAT ID without its spaces.
func compact(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }
