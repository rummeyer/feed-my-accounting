// Package sevdesk files receipts in sevDesk by its API: a receipt whose figures can be read
// becomes an open voucher on the booking account set for it, the PDF attached. sevDesk's
// Autobox reads receipts by itself, but leaves the booking to be done by hand.
package sevdesk

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Receipt is what a receipt says: who it is from, its number and date, and its sums.
type Receipt struct {
	Kind     string // which of Vodafone's accounts it goes to; the others' by their sender
	Supplier string
	Number   string
	Date     time.Time
	Net      float64
	Tax      float64
	Gross    float64
	Rate     int       // the VAT rate in per cent
	Rule     string    // sevDesk's tax rule, when not the ordinary one: RuleIntraEU and the like
	Due      time.Time // when it is paid: the day it names — the debit's, say — else its own
}

// Kinds of receipts read, one booking account each.
const (
	KindVodafoneMobile = "vodafone-mobile"
	KindVodafoneCable  = "vodafone-cable"
)

var (
	// A mobile invoice: "Ihre Rechnung vom 10.11.2026", the totals "Gesamt 25,25 4,80 30,05".
	mobileDate   = regexp.MustCompile(`Ihre Rechnung vom\s*(\d\d\.\d\d\.\d{4})`)
	mobileNumber = regexp.MustCompile(`Rechnungsnummer:\s*(\d+)`)
	mobileTotal  = regexp.MustCompile(`Gesamt\s*(-?[\d.]+,\d\d)\s*(-?[\d.]+,\d\d)\s*(-?[\d.]+,\d\d)`)
	// A cable invoice: "Datum:09.11.2026", "Zwischensumme Nettobetrag37,80", "Umsatzsteuer
	// 19%7,18", "Rechnungsbetrag44,98".
	cableDate   = regexp.MustCompile(`Datum:\s*(\d\d\.\d\d\.\d{4})`)
	cableNumber = regexp.MustCompile(`Rechnungsnummer:\s*(\d[\d/]*)`)
	cableNet    = regexp.MustCompile(`Zwischensumme Nettobetrag\s*(-?[\d.]+,\d\d)`)
	cableTax    = regexp.MustCompile(`Umsatzsteuer (\d+)\s*%\s*(-?[\d.]+,\d\d)`)
	cableGross  = regexp.MustCompile(`Rechnungsbetrag\s*(-?[\d.]+,\d\d)`)
	// A mobile invoice as from December 2026: "Ihre Vodafone-Rechnung für Dezember 2026", the
	// number after the addressee's name ("Rechnungs-Nummer:Max Mustermann123456789012"), the
	// date with the postcode run into it ("Datum:09.12.202612345"), the totals "Summe 43,67EUR
	// 8,30EUR 51,97EUR".
	mobile2Head   = "Ihre Vodafone-Rechnung für"
	mobile2Number = regexp.MustCompile(`Rechnungs-Nummer:\D{0,80}?(\d{6,})`)
	mobile2Date   = regexp.MustCompile(`Datum:\s*(\d\d\.\d\d\.\d{4})`)
	mobile2Total  = regexp.MustCompile(`Summe\s*(-?[\d.]+,\d\d)\s*EUR\s*(-?[\d.]+,\d\d)\s*EUR\s*(-?[\d.]+,\d\d)\s*EUR`)
)

// ReadVodafone reads a Vodafone invoice's text, mobile or cable: false if it is not one, or its
// sums do not add up — then it goes to the Autobox as before.
func ReadVodafone(text string) (Receipt, bool) {
	var r Receipt
	if strings.Contains(text, "Mobilfunkrechnung") {
		date, number, total := mobileDate.FindStringSubmatch(text), mobileNumber.FindStringSubmatch(text), mobileTotal.FindStringSubmatch(text)
		if date == nil || number == nil || total == nil {
			return Receipt{}, false
		}
		r = Receipt{Kind: KindVodafoneMobile, Supplier: "Vodafone GmbH", Number: number[1],
			Date: day(date[1]), Net: amount(total[1]), Tax: amount(total[2]), Gross: amount(total[3])}
		if r.Net != 0 {
			r.Rate = int(math.Round(r.Tax / r.Net * 100))
		}
	} else if strings.Contains(text, mobile2Head) && !strings.Contains(text, "Vodafone West") {
		// The mobile invoice's layout since December 2026; the cable one's, Vodafone West's, not
		// seen in it yet.
		date, number, total := mobile2Date.FindStringSubmatch(text), mobile2Number.FindStringSubmatch(text), mobile2Total.FindStringSubmatch(text)
		if date == nil || number == nil || total == nil {
			return Receipt{}, false
		}
		r = Receipt{Kind: KindVodafoneMobile, Supplier: "Vodafone GmbH", Number: number[1],
			Date: day(date[1]), Net: amount(total[1]), Tax: amount(total[2]), Gross: amount(total[3])}
		if r.Net != 0 {
			r.Rate = int(math.Round(r.Tax / r.Net * 100))
		}
	} else {
		date, number, net, tax, gross := cableDate.FindStringSubmatch(text), cableNumber.FindStringSubmatch(text),
			cableNet.FindStringSubmatch(text), cableTax.FindStringSubmatch(text), cableGross.FindStringSubmatch(text)
		if date == nil || number == nil || net == nil || tax == nil || gross == nil || !strings.Contains(text, "Vodafone") {
			return Receipt{}, false
		}
		rate, _ := strconv.Atoi(tax[1])
		r = Receipt{Kind: KindVodafoneCable, Supplier: "Vodafone West GmbH", Number: number[1],
			Date: day(date[1]), Net: amount(net[1]), Tax: amount(tax[2]), Gross: amount(gross[1]), Rate: rate}
	}
	if r.Date.IsZero() || (r.Rate != 19 && r.Rate != 7) || !(math.Abs(r.Net+r.Tax-r.Gross) <= 0.011) {
		return Receipt{}, false
	}
	return r, true
}

// amount is a German amount, "1.234,56".
func amount(s string) float64 {
	v, err := strconv.ParseFloat(strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", "."), 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

// day is a German date, "10.11.2026"; zero if it is none.
func day(s string) time.Time {
	t, _ := time.ParseInLocation("02.01.2006", s, time.Local)
	return t
}
