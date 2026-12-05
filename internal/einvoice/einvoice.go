// Package einvoice is the customer invoice as feed-my-accounting writes it itself: its data,
// the XRechnung (UN/CEFACT CII, XRechnung 3.0) every German business invoice has to be, and the
// sums, in cents, as the tax office counts them.
package einvoice

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Party is the seller or the buyer: who, where, how reached, and their tax numbers.
type Party struct {
	Name     string `yaml:"name" json:"name"`
	Street   string `yaml:"street" json:"street"`
	Zip      string `yaml:"zip" json:"zip"`
	City     string `yaml:"city" json:"city"`
	Country  string `yaml:"country" json:"country"` // ISO 3166 alpha-2, DE by default
	Contact  string `yaml:"contact,omitempty" json:"contact"`
	Phone    string `yaml:"phone,omitempty" json:"phone"`
	Email    string `yaml:"email,omitempty" json:"email"`
	VATID    string `yaml:"vatId,omitempty" json:"vatId"`       // USt-IdNr., DE…
	TaxNo    string `yaml:"taxNo,omitempty" json:"taxNo"`       // Steuernummer, the seller's
	Register string `yaml:"register,omitempty" json:"register"` // "Amtsgericht Stuttgart, HRB 1234"
	Managers string `yaml:"managers,omitempty" json:"managers"` // Geschäftsführung
	Web      string `yaml:"web,omitempty" json:"web"`
}

// CountryOr is the party's country, DE when none is given.
func (p Party) CountryOr() string {
	if c := strings.ToUpper(strings.TrimSpace(p.Country)); c != "" {
		return c
	}
	return "DE"
}

// Line is one position: what, how much of it at what net price per unit.
type Line struct {
	ArticleNo   string
	Name        string
	Description string // more lines, beneath the name
	Quantity    int64  // in hundredths: 154,00 Std is 15400
	Unit        string // UN/ECE rec. 20: HUR hours, DAY days, C62 pieces
	Price       int64  // net per unit, in cents
}

// Total is the line's net amount in cents, rounded half away from zero.
func (l Line) Total() int64 { return roundDiv(l.Quantity*l.Price, 100) }

// Bank is where the money goes: SEPA credit transfer.
type Bank struct {
	Name string `yaml:"name" json:"name"`
	IBAN string `yaml:"iban" json:"iban"`
	BIC  string `yaml:"bic" json:"bic"`
}

// Attachment is a document sent along inside the XRechnung — the work log.
type Attachment struct {
	Name string
	Data []byte
}

// Invoice is one customer invoice.
type Invoice struct {
	Number      string // "0204"; empty for a draft, shown as such
	Issued      time.Time
	PeriodFrom  time.Time // the service's period
	PeriodTo    time.Time
	Due         time.Time
	Seller      Party
	Buyer       Party
	BuyerRef    string // Leitweg-ID or the buyer's reference (BT-10)
	OrderRef    string // the buyer's order number (BT-13)
	Lines       []Line
	VATPercent  int64 // whole percent: 19
	Bank        Bank
	Title       string   // "Rechnungs Nr. 0204"
	Texts       []string // beneath the sums: payment terms, the order, thanks
	Attachments []Attachment
}

// Net, VAT and Gross are the invoice's sums in cents: the tax on the net sum, rounded.
func (inv Invoice) Net() int64 {
	var n int64
	for _, l := range inv.Lines {
		n += l.Total()
	}
	return n
}

func (inv Invoice) VAT() int64   { return roundDiv(inv.Net()*inv.VATPercent, 100) }
func (inv Invoice) Gross() int64 { return inv.Net() + inv.VAT() }

// Check says what the invoice lacks to be one: what §14 UStG and XRechnung ask for.
func (inv Invoice) Check() error {
	var miss []string
	need := func(ok bool, what string) {
		if !ok {
			miss = append(miss, what)
		}
	}
	s, b := inv.Seller, inv.Buyer
	need(strings.TrimSpace(s.Name) != "" && s.Street != "" && s.Zip != "" && s.City != "", "Anschrift des Verkäufers")
	need(s.VATID != "" || s.TaxNo != "", "USt-IdNr. oder Steuernummer des Verkäufers")
	need(s.Contact != "" && s.Email != "" && s.Phone != "", "Ansprechpartner, Telefon und E-Mail des Verkäufers")
	need(strings.TrimSpace(b.Name) != "" && b.Street != "" && b.Zip != "" && b.City != "", "Anschrift des Kunden")
	need(b.Email != "", "E-Mail des Kunden")
	need(inv.BuyerRef != "", "Käuferreferenz (Leitweg-ID oder Referenz des Kunden)")
	need(len(inv.Lines) > 0, "eine Position")
	for _, l := range inv.Lines {
		need(l.Name != "" && l.Quantity > 0 && l.Unit != "", "Bezeichnung, Menge und Einheit jeder Position")
	}
	need(inv.Bank.IBAN != "", "IBAN")
	need(!inv.Issued.IsZero() && !inv.PeriodFrom.IsZero() && !inv.PeriodTo.IsZero() && !inv.Due.IsZero(), "Rechnungsdatum, Leistungszeitraum und Fälligkeit")
	if len(miss) > 0 {
		return fmt.Errorf("für die Rechnung fehlt: %s", strings.Join(dedupe(miss), ", "))
	}
	return nil
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// roundDiv is a/b rounded half away from zero.
func roundDiv(a, b int64) int64 {
	return int64(math.Round(float64(a) / float64(b)))
}

// Euro is cents as German money: 23.100,00 EUR.
func Euro(cents int64) string { return German(cents, 2) + " EUR" }

// German is a fixed-point number of so many decimals the German way: 23.100,00.
func German(v int64, decimals int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	p := int64(math.Pow10(decimals))
	whole, frac := v/p, v%p
	digits := fmt.Sprint(whole)
	var b strings.Builder
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if decimals > 0 {
		out += fmt.Sprintf(",%0*d", decimals, frac)
	}
	if neg {
		out = "-" + out
	}
	return out
}

// dec is a fixed-point number as XML has it: 23100.00.
func dec(v int64, decimals int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	p := int64(math.Pow10(decimals))
	out := fmt.Sprintf("%d.%0*d", v/p, decimals, v%p)
	if neg {
		out = "-" + out
	}
	return out
}
