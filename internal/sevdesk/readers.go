package sevdesk

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"feed-my-accounting/internal/einvoice"
	"feed-my-accounting/internal/pdfdoc"
)

// Tax rules in sevDesk for receipts without German VAT, by their names there. Empty: the
// ordinary one, input tax deductible, at the receipt's rate.
const (
	RuleIntraEU   = "INNERGEM_ERWERB"     // goods from another EU country: Amazon's sellers abroad
	RuleReverseEU = "REV_CHARGE_13B_EU_0" // a service from another EU country: Anthropic Ireland
	RuleTaxFree   = "VORST_ABZUGSF_AUFW"  // no VAT at all, at 0 %: a service from outside the EU, Anthropic, PBC
)

// money is a German amount as invoices print it: 1.234,56.
const money = `\d{1,3}(?:\.\d{3})*,\d\d`

// readers are the layouts read, each telling by the text whether it is its own. The sender's
// rule or source does not matter: a layout is known wherever the PDF comes from.
var readers = []func(string) (Receipt, bool){readVodafone, readStrato, readStBVV, readAppStore, readAppleStore, readAnthropicRefund, readAnthropic, readAmazon, readSevDesk, readBundesanzeiger}

// ReadText reads a receipt's text by the first layout that knows it: false if none does, or the
// receipt's figures do not add up. One with a negative total is a credit note.
func ReadText(text string) (Receipt, bool) {
	text = strings.NewReplacer("\u00a0", " ", "\x00", " ", "\t", " ").Replace(text)
	for _, read := range readers {
		if r, ok := read(text); ok {
			if r.Due.IsZero() {
				r.Due = due(text, r.Date)
			}
			return credited(r), true
		}
	}
	return Receipt{}, false
}

// sound says whether a receipt read is complete and adds up: its number and date, net and tax
// making its gross, at 7 or 19 % — or 0 % with a rule saying why.
func sound(r Receipt) bool {
	rate := r.Rate == 7 || r.Rate == 19 || (r.Rate == 0 && r.Rule != "" && r.Tax == 0)
	return r.Number != "" && !r.Date.IsZero() && rate && r.Gross != 0 && math.Abs(r.Net+r.Tax-r.Gross) <= 0.011 &&
		(r.Net == 0 || r.Rate == 0 || math.Abs(r.Net*float64(r.Rate)/100-r.Tax) <= 0.02)
}

func checked(r Receipt) (Receipt, bool) {
	if !sound(r) {
		return Receipt{}, false
	}
	return r, true
}

var (
	// A mobile invoice: "Ihre Rechnung vom 10.11.2026", the totals "Gesamt 25,25 4,80 30,05".
	mobileDate   = regexp.MustCompile(`Ihre Rechnung vom\s*(\d\d\.\d\d\.\d{4})`)
	mobileNumber = regexp.MustCompile(`Rechnungsnummer:\s*(\d+)`)
	mobileTotal  = regexp.MustCompile(`Gesamt\s*(-?` + money + `)\s*(-?` + money + `)\s*(-?` + money + `)`)
	// A cable invoice: "Datum:09.11.2026", "Zwischensumme Nettobetrag37,80", "Umsatzsteuer
	// 19%7,18", "Rechnungsbetrag44,98".
	cableDate   = regexp.MustCompile(`Datum:\s*(\d\d\.\d\d\.\d{4})`)
	cableNumber = regexp.MustCompile(`Rechnungsnummer:\s*(\d[\d/]*)`)
	cableNet    = regexp.MustCompile(`Zwischensumme Nettobetrag\s*(-?` + money + `)`)
	cableTax    = regexp.MustCompile(`Umsatzsteuer (\d+)\s*%\s*(-?` + money + `)`)
	cableGross  = regexp.MustCompile(`Rechnungsbetrag\s*(-?` + money + `)`)
	// A mobile invoice as from December 2026: "Ihre Vodafone-Rechnung für Dezember 2026", the
	// number after the addressee's name ("Rechnungs-Nummer:Max Mustermann123456789012"), the
	// date with the postcode run into it ("Datum:09.12.202612345"), the totals "Summe 43,67EUR
	// 8,30EUR 51,97EUR".
	mobile2Head   = "Ihre Vodafone-Rechnung für"
	mobile2Number = regexp.MustCompile(`Rechnungs-Nummer:\D{0,80}?(\d{6,})`)
	mobile2Date   = regexp.MustCompile(`Datum:\s*(\d\d\.\d\d\.\d{4})`)
	mobile2Total  = regexp.MustCompile(`Summe\s*(-?` + money + `)\s*EUR\s*(-?` + money + `)\s*EUR\s*(-?` + money + `)\s*EUR`)
)

// readVodafone reads a Vodafone invoice's text, mobile or cable: false if it is not one, or its
// sums do not add up — then it goes to the Autobox as before.
func readVodafone(text string) (Receipt, bool) {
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

var (
	stratoNumber = regexp.MustCompile(`Rechnungsnummer:\s*(DRP\d+)`)
	stratoDate   = regexp.MustCompile(`\s{2}(\d\d\.\d\d\.\d{4})\s{2}`)
	stratoTax    = regexp.MustCompile(`Umsatzsteuer \((\d+),\d\d%\)\s*EUR\s*(` + money + `)`)
	stratoNet    = regexp.MustCompile(`Summe netto\s*EUR\s*(` + money + `)`)
	stratoGross  = regexp.MustCompile(`Summe Rechnungsbetrag\s*EUR\s*(` + money + `)`)
)

// readStrato reads STRATO's invoice: "Rechnungsnummer: DRP…", "Umsatzsteuer (19,00%) EUR 4,79",
// "Summe netto EUR 25,21", "Summe Rechnungsbetrag EUR 30,00".
func readStrato(text string) (Receipt, bool) {
	if !strings.Contains(text, "STRATO") {
		return Receipt{}, false
	}
	number, date, tax, net, gross := stratoNumber.FindStringSubmatch(text), stratoDate.FindStringSubmatch(text),
		stratoTax.FindStringSubmatch(text), stratoNet.FindStringSubmatch(text), stratoGross.FindStringSubmatch(text)
	if number == nil || date == nil || tax == nil || net == nil || gross == nil {
		return Receipt{}, false
	}
	rate, _ := strconv.Atoi(tax[1])
	return checked(Receipt{Supplier: "STRATO GmbH", Number: number[1], Date: day(date[1]),
		Net: amount(net[1]), Tax: amount(tax[2]), Gross: amount(gross[1]), Rate: rate})
}

var (
	sevdeskHead  = regexp.MustCompile(`Rechnungsnummer\s+Zahlungsziel[^\n]*\n\s*(\d[\d-]{4,})\s+(\d\d\.\d\d\.\d{4})`)
	sevdeskDate  = regexp.MustCompile(`Rechnungsdatum\s*\n\s*(\d\d\.\d\d\.\d{4})`)
	sevdeskNet   = regexp.MustCompile(`Gesamt Netto\s+(-?` + money + `)`)
	sevdeskTax   = regexp.MustCompile(`MwSt\. (\d{1,2})% von -?` + money + ` EUR\s+(-?` + money + `)`)
	sevdeskGross = regexp.MustCompile(`Gesamtbetrag EUR\s+(-?` + money + `)`)
)

// readSevDesk reads sevDesk's own invoice, its subscription's, as billwerk writes it — its text by
// pdftotext's layout: "Rechnungsnummer  Zahlungsziel …" over "92026-1  21.12.2026 …",
// "Gesamt Netto 486,88", "MwSt. 19% von 486,88 EUR 92,50", "Gesamtbetrag EUR 579,38". Its
// Zahlungsziel is the due day.
func readSevDesk(text string) (Receipt, bool) {
	if !strings.Contains(text, "sevDesk GmbH") || !strings.Contains(text, "Im Unteren Angel") {
		return Receipt{}, false
	}
	head, date, net, tax, gross := sevdeskHead.FindStringSubmatch(text), sevdeskDate.FindStringSubmatch(text),
		sevdeskNet.FindStringSubmatch(text), sevdeskTax.FindStringSubmatch(text), sevdeskGross.FindStringSubmatch(text)
	if head == nil || date == nil || net == nil || tax == nil || gross == nil {
		return Receipt{}, false
	}
	rate, _ := strconv.Atoi(tax[1])
	r := Receipt{Supplier: "sevDesk GmbH", Number: head[1], Date: day(date[1]),
		Net: amount(net[1]), Tax: amount(tax[2]), Gross: amount(gross[1]), Rate: rate}
	if d := day(head[2]); !d.Before(r.Date) {
		r.Due = d
	}
	return checked(r)
}

var (
	banzHead  = regexp.MustCompile(`Rechnungsnummer\s+Kundennummer\s+Rechnungsdatum\s*\n\s*(\d{5,})\s+\d+\s+(\d\d\.\d\d\.\d{4})`)
	banzNet   = regexp.MustCompile(`Netto-Rechnungsbetrag\s+(-?` + money + `)`)
	banzTax   = regexp.MustCompile(`MwSt-Schlüssel\s*:\s*\d+\s+(\d{1,2}),\d\d %\s+(-?` + money + `)`)
	banzGross = regexp.MustCompile(`Brutto-Rechnungsbetrag\s+(-?` + money + `)`)
	banzDays  = regexp.MustCompile(`Zahlbar ohne Abzüge innerhalb von (\d{1,3}) Tagen`)
)

// readBundesanzeiger reads the Bundesanzeiger Verlag's invoice — disclosure, the registers' yearly
// fees — by pdftotext's layout: "Rechnungsnummer  Kundennummer  Rechnungsdatum" over
// "98000001  100000001  07.09.2026", "Netto-Rechnungsbetrag 41,30", "MwSt-Schlüssel : 3 19,00 %
// 7,85", "Brutto-Rechnungsbetrag 49,15"; due "innerhalb von 14 Tagen". One rate only.
func readBundesanzeiger(text string) (Receipt, bool) {
	if !strings.Contains(text, "Bundesanzeiger Verlag GmbH") {
		return Receipt{}, false
	}
	head, net, gross := banzHead.FindStringSubmatch(text), banzNet.FindStringSubmatch(text), banzGross.FindStringSubmatch(text)
	taxes := banzTax.FindAllStringSubmatch(text, -1)
	if head == nil || net == nil || gross == nil || len(taxes) != 1 {
		return Receipt{}, false
	}
	rate, _ := strconv.Atoi(taxes[0][1])
	r := Receipt{Supplier: "Bundesanzeiger Verlag GmbH", Number: head[1], Date: day(head[2]),
		Net: amount(net[1]), Tax: amount(taxes[0][2]), Gross: amount(gross[1]), Rate: rate}
	if d := banzDays.FindStringSubmatch(text); d != nil && !r.Date.IsZero() {
		n, _ := strconv.Atoi(d[1])
		r.Due = r.Date.AddDate(0, 0, n)
	}
	return checked(r)
}

var (
	stbvvNumber   = regexp.MustCompile(`(\d{3,8})Rechnungsdatum:`)
	stbvvDate     = regexp.MustCompile(`Rechnungsdatum:\s*(\d\d\.\d\d\.\d{4})`)
	stbvvTax      = regexp.MustCompile(`(` + money + `)(\d{1,2}),\d\d % Umsatzsteuer \(§ 15 StBVV\) von (` + money + `) (` + money + `)(` + money + `)Rechnungssumme`)
	stbvvSupplier = regexp.MustCompile(`Leistungsdatum:\s*([^\d:]{3,80}?Steuerberater)`)
)

// readStBVV reads a tax adviser's invoice as DATEV writes it, by the fee regulation (StBVV):
// the text runs together, "66,5019,00 % Umsatzsteuer (§ 15 StBVV) von 350,00 350,00416,50
// Rechnungssumme netto" — tax, rate, net, net again, gross.
func readStBVV(text string) (Receipt, bool) {
	if !strings.Contains(text, "StBVV") {
		return Receipt{}, false
	}
	number, date, tax := stbvvNumber.FindStringSubmatch(text), stbvvDate.FindStringSubmatch(text), stbvvTax.FindStringSubmatch(text)
	if number == nil || date == nil || tax == nil || tax[3] != tax[4] {
		return Receipt{}, false
	}
	supplier := "Steuerberater"
	if s := stbvvSupplier.FindStringSubmatch(text); s != nil {
		supplier = strings.TrimSpace(s[1])
	}
	rate, _ := strconv.Atoi(tax[2])
	return checked(Receipt{Supplier: supplier, Number: number[1], Date: day(date[1]),
		Net: amount(tax[3]), Tax: amount(tax[1]), Gross: amount(tax[5]), Rate: rate})
}

const appleSupplier = "Apple Distribution International Ltd."

var (
	appStoreNumber = regexp.MustCompile(`Bestellnummer:\s*([A-Z0-9]+(?:-\d+)?)`)
	appStoreDate   = regexp.MustCompile(`(?:Rechnung|Guthaben)\s*\n\s*(\d{1,2}\.? \p{L}+ \d{4})`)
	appStoreSums   = regexp.MustCompile(`Zwischensumme\s*(-?` + money + `)\s*€\s*Mehrwertsteuer in Höhe\s*von\s*(\d+)\s*%\s*(-?` + money + `)\s*€`)
	appStorePaid   = regexp.MustCompile(`•+\s*\d{4}\s*(?:\(Rückerstattung\)\s*)?(-?` + money + `)\s*€`)
)

// readAppStore reads Apple's invoice from its mail, made a PDF here: "Bestellnummer: MNM…",
// "Zwischensumme 29,37 €", "Mehrwertsteuer in Höhe von 19 % 5,58 €", paid "•••• 1234 34,95 €".
// Money back is headed "Guthaben", its sums negative, "•••• 1234 (Rückerstattung) -0,33 €".
func readAppStore(text string) (Receipt, bool) {
	if !strings.Contains(text, "Apple Distribution International") {
		return Receipt{}, false
	}
	number, date, sums, paid := appStoreNumber.FindStringSubmatch(text), appStoreDate.FindStringSubmatch(text),
		appStoreSums.FindStringSubmatch(text), appStorePaid.FindStringSubmatch(text)
	if number == nil || date == nil || sums == nil || paid == nil {
		return Receipt{}, false
	}
	rate, _ := strconv.Atoi(sums[2])
	return checked(Receipt{Supplier: appleSupplier, Number: number[1], Date: longDate(date[1]),
		Net: amount(sums[1]), Tax: amount(sums[3]), Gross: amount(paid[1]), Rate: rate})
}

var (
	appleStoreNumber = regexp.MustCompile(`Rechnungsnummer:\s*(UA\d+)`)
	appleStoreDate   = regexp.MustCompile(`Rechnungsdatum:\s*(\d\d\.\d\d\.\d{4})`)
	appleStoreSums   = regexp.MustCompile(`Netto\s*MwSt\.\s*MwSt\.-Satz\s*(` + money + `)\s*(` + money + `)\s*(\d+),\d\d\s*%\s*Gesamtpreis \(inkl\. MwSt\.\)\s*EUR\s*(` + money + `)`)
)

// readAppleStore reads the Apple Store's invoice: "Rechnungsnummer: UA…", "Netto MwSt.
// MwSt.-Satz 83,19 15,81 19,00 %", "Gesamtpreis (inkl. MwSt.) EUR 99,00" — one rate only.
func readAppleStore(text string) (Receipt, bool) {
	if !strings.Contains(text, "Apple Distribution International") {
		return Receipt{}, false
	}
	number, date, sums := appleStoreNumber.FindStringSubmatch(text), appleStoreDate.FindStringSubmatch(text), appleStoreSums.FindStringSubmatch(text)
	if number == nil || date == nil || sums == nil {
		return Receipt{}, false
	}
	rate, _ := strconv.Atoi(sums[3])
	return checked(Receipt{Supplier: appleSupplier, Number: number[1], Date: day(date[1]),
		Net: amount(sums[1]), Tax: amount(sums[2]), Gross: amount(sums[4]), Rate: rate})
}

var (
	anthropicNumber = regexp.MustCompile(`Invoice number\s*\n\s*([^\n]+)`)
	anthropicDate   = regexp.MustCompile(`Date (?:paid|of issue)\s*\n\s*(\p{L}+ \d{1,2}, \d{4})`)
	anthropicName   = regexp.MustCompile(`Anthropic(?: Ireland, Limited|, PBC)`)
	anthropicTotal  = regexp.MustCompile(`\nTotal\s*\n\s*(-?)€([\d,]*\d\.\d\d)`)
	anthropicRates  = regexp.MustCompile(`(\d+(?:\.\d+)?)%`)
)

// readAnthropic reads Anthropic's receipt or invoice, in English and without VAT: "Invoice
// number", "Date paid December 5, 2026" or "Date of issue", the company — Anthropic Ireland,
// reverse charge in the EU; Anthropic, PBC in the US, as it billed before, free of VAT — and
// "Total €61.40". With any tax rate but 0 % it is left alone.
func readAnthropic(text string) (Receipt, bool) {
	if !strings.Contains(text, "Anthropic") {
		return Receipt{}, false
	}
	number, date, name, total := anthropicNumber.FindStringSubmatch(text), anthropicDate.FindStringSubmatch(text),
		anthropicName.FindString(text), anthropicTotal.FindStringSubmatch(text)
	if number == nil || date == nil || name == "" || total == nil {
		return Receipt{}, false
	}
	for _, rate := range anthropicRates.FindAllStringSubmatch(text, -1) {
		if v, _ := strconv.ParseFloat(rate[1], 64); v != 0 {
			return Receipt{}, false
		}
	}
	rule := RuleTaxFree
	if strings.Contains(name, "Ireland") {
		rule = RuleReverseEU
	}
	gross, err := strconv.ParseFloat(strings.ReplaceAll(total[2], ",", ""), 64)
	if err != nil {
		return Receipt{}, false
	}
	if total[1] == "-" {
		gross = -gross
	}
	paid, _ := time.Parse("January 2, 2006", date[1])
	return checked(Receipt{Supplier: name, Number: strings.Join(strings.Fields(number[1]), " "), Date: paid,
		Net: gross, Gross: gross, Rule: rule})
}

var (
	anthropicCredit   = regexp.MustCompile(`\(([A-Z0-9]+(?:-[A-Z0-9]+)*-CN-\d+)\)`)
	anthropicCredited = regexp.MustCompile(`Credited total\s*\n\s*-€([\d,]*\d\.\d\d)`)
	anthropicRefunded = regexp.MustCompile(`€([\d,]*\d\.\d\d) refunded on (\p{L}+ \d{1,2}, \d{4})`)
)

// readAnthropicRefund reads Anthropic's refund: the invoice once more, "Total" its own, then the
// credit note, "(AAAA0000-0001-CN-01)", "Credited total -€6.10", and "€6.10 refunded on December
// 19, 2026". By the credit note's number, as the invoice's is the expense's; one of them only.
func readAnthropicRefund(text string) (Receipt, bool) {
	number, total, refunded := anthropicCredit.FindAllStringSubmatch(text, -1), anthropicCredited.FindStringSubmatch(text), anthropicRefunded.FindStringSubmatch(text)
	if len(number) != 1 || total == nil || refunded == nil || total[1] != refunded[1] {
		return Receipt{}, false
	}
	// Read as the invoice it repeats, with the credit note's number, day and sum.
	text = strings.Replace(text, "Date issued", "Date of issue", 1)
	r, ok := readAnthropic(text)
	gross, err := strconv.ParseFloat(strings.ReplaceAll(total[1], ",", ""), 64)
	if !ok || err != nil {
		return Receipt{}, false
	}
	r.Number, r.Net, r.Gross = number[0][1], -gross, -gross
	r.Date, _ = time.Parse("January 2, 2006", refunded[2])
	return checked(r)
}

var (
	// A credit note names the invoice it is for first, then its own number.
	amazonFor    = regexp.MustCompile(`für die\s*Rechnungsnummer\s*\n\s*[A-Z0-9]+`)
	amazonNumber = regexp.MustCompile(`Rechnungsnummer\s*\n\s*([A-Z0-9]+)`)
	amazonDate   = regexp.MustCompile(`/Lieferdatum\s*\n\s*(\d{1,2}\.? \p{L}+ \d{4})`)
	amazonSeller = regexp.MustCompile(`Verkauft von\s*\n\s*([^\n]+?)\s*\n`)
	amazonRows   = regexp.MustCompile(`USt\.\s*\n((?:\s*\d+%\s*\n\s*-?` + money + ` €\s*\n\s*-?` + money + ` €\s*\n)+)\s*USt\. Gesamt`)
	amazonRow    = regexp.MustCompile(`(\d+)%\s*\n\s*(-?` + money + `) €\s*\n\s*(-?` + money + `) €`)
	amazonGross  = regexp.MustCompile(`Gesamtpreis\s*\n\s*(-?` + money + `) €`)
	amazonIntra  = regexp.MustCompile(`(?i)innergemeinschaftliche Lieferung`)
)

// readAmazon reads an invoice of Amazon's — by Amazon or a seller there: "Rechnungsnummer",
// "Rechnungsdatum /Lieferdatum 17 November 2026", "Verkauft von", the totals by rate, "USt. %
// Zwischensumme (ohne USt.) USt. 19% 42,30 € 8,04 € USt. Gesamt", and "Gesamtpreis 50,34 €".
// A credit note, "Rechnungskorrektur", is the same with negative sums.
// One rate only; at 0 % a delivery from another EU country, tax free there: bought in, here.
func readAmazon(text string) (Receipt, bool) {
	if !strings.Contains(strings.ToLower(text), "amazon") {
		return Receipt{}, false
	}
	text = amazonFor.ReplaceAllString(text, "")
	number, date, seller, rows, gross := amazonNumber.FindStringSubmatch(text), amazonDate.FindStringSubmatch(text),
		amazonSeller.FindStringSubmatch(text), amazonRows.FindStringSubmatch(text), amazonGross.FindStringSubmatch(text)
	if number == nil || date == nil || seller == nil || rows == nil || gross == nil {
		return Receipt{}, false
	}
	all := amazonRow.FindAllStringSubmatch(rows[1], -1)
	if len(all) != 1 {
		return Receipt{}, false
	}
	rate, _ := strconv.Atoi(all[0][1])
	r := Receipt{Supplier: seller[1], Number: number[1], Date: longDate(date[1]),
		Net: amount(all[0][2]), Tax: amount(all[0][3]), Gross: amount(gross[1]), Rate: rate}
	if rate == 0 {
		if !amazonIntra.MatchString(text) {
			return Receipt{}, false
		}
		r.Rule = RuleIntraEU
	}
	return checked(r)
}

// AmazonNumber is the invoice number an Amazon invoice's PDF prints — the portal's downloads come
// without XML —, whether or not its sums are read: empty if none is found. A credit note's is its
// own, not that of the invoice it is for.
func AmazonNumber(data []byte) string {
	for _, text := range []func() string{
		func() string { t, _ := pdfdoc.Text(data, 4); return t },
		func() string { return pdfdoc.LayoutText(data, 4) },
	} {
		if m := amazonNumber.FindStringSubmatch(amazonFor.ReplaceAllString(text(), "")); m != nil {
			return m[1]
		}
	}
	return ""
}

var months = map[string]time.Month{"januar": 1, "februar": 2, "märz": 3, "april": 4, "mai": 5, "juni": 6,
	"juli": 7, "august": 8, "september": 9, "oktober": 10, "november": 11, "dezember": 12}

// longDate is a German date with the month's name, "6. Dezember 2026" or "17 November 2026";
// zero if it is none.
func longDate(s string) time.Time {
	f := strings.Fields(strings.ReplaceAll(s, ".", " "))
	if len(f) != 3 {
		return time.Time{}
	}
	d, err1 := strconv.Atoi(f[0])
	y, err2 := strconv.Atoi(f[2])
	m, ok := months[strings.ToLower(f[1])]
	if err1 != nil || err2 != nil || !ok {
		return time.Time{}
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// dueDay is the day a receipt is paid, as the receipts say it (10.12.2026): Apple's
// "Fälligkeitsdatum: 27.10.2026", the tax adviser's "zum Fälligkeitstag 18.11.2026 abgebucht",
// Vodafone's mobile "buchen wir am 17.12.2026" and cable "wird am 20.11.2026 von dem Konto …
// eingezogen".
var dueDay = regexp.MustCompile(`(?:Fälligkeitsdatum:?|Fälligkeitstag|fällig am|zahlbar bis(?: zum)?|buchen wir am|wird am)\s*(\d\d\.\d\d\.\d{4})`)

// due is when a receipt is paid: the day it names, not before its own; else its own day —
// Amazon's and Anthropic's, paid already, or Strato's, debited "entsprechend der Prenotification".
func due(text string, date time.Time) time.Time {
	if m := dueDay.FindStringSubmatch(text); m != nil {
		if d := day(m[1]); !d.IsZero() && !d.Before(date) {
			return d
		}
	}
	return date
}

// fromFacts is the receipt an e-invoice's XML makes: an invoice or credit note in euros at one rate — the
// ordinary one at 7 or 19 %, or at 0 % a delivery from another EU country, or a service from one
// by reverse charge. Else false, and the text is read instead.
func fromFacts(f einvoice.Facts) (Receipt, bool) {
	if (f.TypeCode != "380" && f.TypeCode != "381") || (f.Currency != "" && f.Currency != "EUR") || len(f.Taxes) != 1 {
		return Receipt{}, false
	}
	t := f.Taxes[0]
	r := Receipt{Supplier: f.Seller, Number: f.Number, Date: f.Date, Due: f.Due,
		Net: f.Net, Tax: f.Tax, Gross: f.Gross, Rate: int(math.Round(t.Rate))}
	switch {
	case t.Category == "S":
	case t.Category == "K" && r.Tax == 0:
		r.Rule = RuleIntraEU
	case t.Category == "AE" && r.Tax == 0 && f.SellerVAT != "" && !strings.HasPrefix(f.SellerVAT, "DE"):
		r.Rule = RuleReverseEU
	default:
		return Receipt{}, false
	}
	if r.Due.Before(r.Date) {
		r.Due = r.Date
	}
	r, ok := checked(r)
	r = credited(r)
	r.Credit = r.Credit || ok && f.TypeCode == "381" // a credit note's sums are positive by rights
	return r, ok
}
