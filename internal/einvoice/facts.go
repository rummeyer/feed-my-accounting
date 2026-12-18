package einvoice

import (
	"encoding/xml"
	"errors"
	"strings"
	"time"
)

// Facts is what an e-invoice received says for the books, read from its XML rather than its
// page: exact where the page's text is a guess. ZUGFeRD and Factur-X carry it inside the PDF.
type Facts struct {
	Number    string
	TypeCode  string // 380 an invoice, 381 a credit note, …
	Date      time.Time
	Due       time.Time // the day it is due, if it says one
	Seller    string
	SellerVAT string
	Order     string // the order it is for, as the seller numbers it: Amazon's 304-1234567-1234567
	Currency  string
	Net       float64
	Tax       float64
	Gross     float64
	Taxes     []TaxPart // by category and rate
}

// TaxPart is an e-invoice's tax at one rate: its category (S standard, K delivery within the EU,
// AE reverse charge, Z, E, O …), rate, basis and amount.
type TaxPart struct {
	Category string
	Rate     float64
	Basis    float64
	Amount   float64
}

// ID is the invoice as no other is: its seller, by VAT number or else by name, and its number.
// Empty without a number.
func (f Facts) ID() string {
	if f.Number == "" {
		return ""
	}
	seller := f.SellerVAT
	if seller == "" {
		seller = strings.ToLower(f.Seller)
	}
	return strings.ReplaceAll(seller, " ", "") + "/" + f.Number
}

// FactsFromPDF is what the e-invoice inside a PDF says: false if it has none, or one not read.
func FactsFromPDF(pdf []byte) (Facts, bool) {
	if len(pdf) < 5 || string(pdf[:5]) != "%PDF-" {
		return Facts{}, false
	}
	data, err := XMLFromPDF(pdf)
	if err != nil {
		return Facts{}, false
	}
	f, err := ReadFacts(data)
	return f, err == nil
}

// ReadFacts reads an e-invoice in CII syntax — ZUGFeRD, Factur-X, XRechnung — for the books.
func ReadFacts(data []byte) (Facts, error) {
	var root node
	if err := xml.Unmarshal(data, &root); err != nil {
		return Facts{}, err
	}
	if root.XMLName.Local != "CrossIndustryInvoice" {
		return Facts{}, errors.New("not an e-invoice in CII syntax")
	}
	f := Facts{
		Number:   root.str("ExchangedDocument", "ID"),
		TypeCode: root.str("ExchangedDocument", "TypeCode"),
		Date:     day(root.str("ExchangedDocument", "IssueDateTime", "DateTimeString")),
	}
	tx := root.at("SupplyChainTradeTransaction")
	if tx == nil || f.Number == "" {
		return f, errors.New("e-invoice without number or content")
	}
	if agree := tx.at("ApplicableHeaderTradeAgreement"); agree != nil {
		if s := agree.at("SellerTradeParty"); s != nil {
			p := readParty(s)
			f.Seller, f.SellerVAT = p.Name, p.VATID
		}
		f.Order = agree.str("SellerOrderReferencedDocument", "IssuerAssignedID")
		if f.Order == "" {
			f.Order = agree.str("BuyerOrderReferencedDocument", "IssuerAssignedID")
		}
	}
	set := tx.at("ApplicableHeaderTradeSettlement")
	if set == nil {
		return f, errors.New("e-invoice without sums")
	}
	f.Currency = set.str("InvoiceCurrencyCode")
	f.Due = day(set.str("SpecifiedTradePaymentTerms", "DueDateDateTime", "DateTimeString"))
	for _, t := range set.all("ApplicableTradeTax") {
		f.Taxes = append(f.Taxes, TaxPart{
			Category: t.str("CategoryCode"),
			Rate:     amount(t.str("RateApplicablePercent")),
			Basis:    amount(t.str("BasisAmount")),
			Amount:   amount(t.str("CalculatedAmount")),
		})
	}
	sum := set.at("SpecifiedTradeSettlementHeaderMonetarySummation")
	if sum == nil {
		return f, errors.New("e-invoice without sums")
	}
	f.Net = amount(sum.str("TaxBasisTotalAmount"))
	f.Gross = amount(sum.str("GrandTotalAmount"))
	// The tax total may come twice, in the invoice's currency and the tax's: the invoice's.
	for _, t := range sum.all("TaxTotalAmount") {
		if c := t.attr("currencyID"); c == "" || c == f.Currency {
			f.Tax = amount(t.Text)
			break
		}
	}
	return f, nil
}
