// Package sevdesk files receipts in sevDesk by its API: a receipt whose figures can be read
// becomes an open voucher on the booking account set for it, the PDF attached. sevDesk's
// Autobox reads receipts by itself, but leaves the booking to be done by hand.
package sevdesk

import (
	"math"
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
	Credit   bool      // a credit note, its sums positive: money back, booked as income
	Due      time.Time // when it is paid: the day it names — the debit's, say — else its own
}

// Kinds of receipts read, one booking account each.
const (
	KindVodafoneMobile = "vodafone-mobile"
	KindVodafoneCable  = "vodafone-cable"
)

// credited is a receipt with a negative total as the credit note it is: its sums positive.
func credited(r Receipt) Receipt {
	if r.Gross < 0 {
		r.Credit = true
		r.Net, r.Tax, r.Gross = math.Abs(r.Net), math.Abs(r.Tax), math.Abs(r.Gross)
	}
	return r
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
