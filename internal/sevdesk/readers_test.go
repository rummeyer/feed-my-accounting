package sevdesk

import (
	"testing"
	"time"

	"feed-my-accounting/internal/einvoice"
)

// Texts as the PDF reader gives them, made up in the layouts of the real ones.
func TestReadText(t *testing.T) {
	cases := []struct {
		name, text string
		want       Receipt
	}{
		{"Strato", "   Kundennummer: 11111111     Rechnungsnummer: DRP100000001Muster GmbH  Musterweg 1  12345 Musterstadt    24.07.2026    Auftragsbestätigung / Rechnung  Auftragsnr. 1 vom 01.01.2016STRATO Hosting  EUR 30,00 USt.: 19,00% ======Umsatzsteuer (19,00%)      EUR     4,79Entspricht der Summe netto      EUR    25,21=====Summe Rechnungsbetrag     EUR    30,00 Der Rechnungsbetrag",
			Receipt{Supplier: "STRATO GmbH", Number: "DRP100000001", Date: date(2026, 7, 24), Net: 25.21, Tax: 4.79, Gross: 30, Rate: 19}},
		{"tax adviser", "Muster GmbHMusterweg 112345 MusterstadtRECHNUNGRechnungsnummer:Mandantennummer: 1Ansprechpartner: Muster, Max12345Rechnungsdatum:09.11.202609.11.2026Leistungsdatum:Max Muster Steuerberater Musterstraße 1 12345 Musterstadt Buchführung19,00240,00 § 33 StBVV abgebucht. 488,8619,00 % Umsatzsteuer (§ 15 StBVV) von 2.572,96 2.572,963.061,82Rechnungssumme nettoZu zahlender Betrag",
			Receipt{Supplier: "Max Muster Steuerberater", Number: "12345", Date: date(2026, 11, 9), Net: 2572.96, Tax: 488.86, Gross: 3061.82, Rate: 19}},
		{"App Store", "Rechnung\n1. September 2026\nSequenz:\n1-1\nBestellnummer:\nMNM0000001\nApple One\n34,95 €\nZwischensumme\n29,37 €\nMehrwertsteuer in Höhe von\n19 %\n5,58 €\nMastercard •••• 0000\n34,95 €\nTM und © 2026 Apple Distribution International Ltd., Cork",
			Receipt{Supplier: appleSupplier, Number: "MNM0000001", Date: date(2026, 9, 1), Net: 29.37, Tax: 5.58, Gross: 34.95, Rate: 19}},
		{"Apple Store", "Rechnung\nApple Distribution International Ltd.\nRechnungsnummer:  \n \nUA10000001\nRechnungsdatum: \n \n27.10.2026\nNetto\nMwSt.\nMwSt.-Satz\n83,19\n15,81\n19,00 %\nGesamtpreis (inkl. MwSt.)\n    \nEUR\n \n 99,00\nPage 1 of 1",
			Receipt{Supplier: appleSupplier, Number: "UA10000001", Date: date(2026, 10, 27), Net: 83.19, Tax: 15.81, Gross: 99, Rate: 19}},
		{"Anthropic Ireland", "Receipt\nInvoice number\nAAAA0000 00000001\nReceipt number\n1\nDate paid\nDecember 5, 2026\nAnthropic Ireland, Limited\nDublin\nClaude Max\n1\n€90.00\n0%\n€90.00\nSubtotal\n€61.40\nTotal\n€61.40\nAmount paid\n€61.40",
			Receipt{Supplier: "Anthropic Ireland, Limited", Number: "AAAA0000 00000001", Date: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), Net: 61.4, Gross: 61.4, Rule: RuleReverseEU, Due: date(2026, 12, 5)}},
		{"Anthropic, PBC", "Invoice\nInvoice number\nAAAA0000\x000007\nDate of issue\nAugust 11, 2026\nDate due\nAugust 11, 2026\nAnthropic, PBC\n \nPrepaid extra usage\n1\n€1,170.00\n0%\n€1,170.00\n\u00a0\nSubtotal\n€1,170.00\nTotal\n€1,170.00\nAmount due",
			Receipt{Supplier: "Anthropic, PBC", Number: "AAAA0000 0007", Date: time.Date(2026, 8, 11, 0, 0, 0, 0, time.UTC), Net: 1170, Gross: 1170, Rule: RuleTaxFree}},
		{"Amazon in Germany", "Rechnung\nUSt.\u00a0%\n \nZwischensumme\n(ohne\u00a0USt.)\nUSt.\n19%\n42,30 €\n8,04 €\nUSt. Gesamt\n42,30 €\n8,04 €\nGesamtpreis\n50,34 €\nRechnungsdetails\nVerkauft von \nMuster Handel GmbH \nUSt-IDNr. DE000000000\nRechnungsdatum \n/Lieferdatum\n19 Oktober 2026\nRechnungsnummer\nDE0000AAAA\nwww.amazon.de/contact-us",
			Receipt{Supplier: "Muster Handel GmbH", Number: "DE0000AAAA", Date: date(2026, 10, 19), Net: 42.3, Tax: 8.04, Gross: 50.34, Rate: 19}},
		{"Amazon from Poland", "Rechnung\nVerkauft von \nAmazon EU S.à r.l. \nRechnungsdatum \n/Lieferdatum\n17 November 2026\nRechnungsnummer\nPL0000AAAA\nSeite \n2\n von \n2\nUSt.\u00a0%\n \nZwischensumme\n(ohne\u00a0USt.)\nUSt.\n0%\n10,07 €\n0,00 €\nUSt. Gesamt\n10,07 €\n \n0,00 €\nPLN0.00\nGesamtpreis\n10,07 €\n(1) Steuerfreie innergemeinschaftliche Lieferung - Artikel 138",
			Receipt{Supplier: "Amazon EU S.à r.l.", Number: "PL0000AAAA", Date: date(2026, 11, 17), Net: 10.07, Gross: 10.07, Rule: RuleIntraEU}},
		{"sevDesk", "sevDesk GmbH · Im Unteren Angel 1 · 77652 Offenburg\nMuster GmbH\nRechnung\nRechnungsnummer          Zahlungsziel      Leistungszeitraum      Kundennummer\n12345-678901             21.11.2026        11.11.2026 - 11.11.2027    100000\nRechnungsdatum\n11.11.2026\n Buchhaltung    1 x 1   100,00   19   19,00   100,00\n                    Gesamt Netto                100,00\n          MwSt. 19% von 100,00 EUR                    19,00\n                    Gesamtbetrag EUR                119,00\n",
			Receipt{Supplier: "sevDesk GmbH", Number: "12345-678901", Date: date(2026, 11, 11), Net: 100, Tax: 19, Gross: 119, Rate: 19, Due: date(2026, 11, 21)}},
		{"Bundesanzeiger", "          Bundesanzeiger Verlag GmbH - Postfach 1 - 50000 Köln\n          Muster GmbH\n        Rechnungsnummer              Kundennummer                  Rechnungsdatum\n        98000001                      100000001                       07.09.2026        Rechnung\n         1000001      Einstellungs- und Prüfungsgebühr      pauschal 20,00 €     3      20,00\n                  Netto-Rechnungsbetrag                                     20,00\n                  MwSt-Schlüssel :  3   19,00 %                              3,80\n                                  Brutto-Rechnungsbetrag                    23,80\n                                  Zahlbar ohne Abzüge innerhalb von 14 Tagen      23,80\n",
			Receipt{Supplier: "Bundesanzeiger Verlag GmbH", Number: "98000001", Date: date(2026, 9, 7), Net: 20, Tax: 3.8, Gross: 23.8, Rate: 19, Due: date(2026, 9, 21)}},
	}
	for _, c := range cases {
		got, ok := ReadText(c.text)
		if !ok {
			t.Errorf("%s: not read", c.name)
			continue
		}
		if got.Date.Format("2006-01-02") != c.want.Date.Format("2006-01-02") {
			t.Errorf("%s: date %v, want %v", c.name, got.Date, c.want.Date)
		}
		if c.want.Due.IsZero() {
			c.want.Due = c.want.Date // none named: the receipt's own day
		}
		if got.Due.Format("2006-01-02") != c.want.Due.Format("2006-01-02") {
			t.Errorf("%s: due %v, want %v", c.name, got.Due, c.want.Due)
		}
		got.Date, c.want.Date, got.Due, c.want.Due = time.Time{}, time.Time{}, time.Time{}, time.Time{}
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// Left to the Autobox: two rates on one Amazon invoice, 0 % without a reason, sums not adding up,
// an Anthropic invoice with VAT, and what is no invoice known.
func TestReadTextNot(t *testing.T) {
	for name, text := range map[string]string{
		"two rates":     "amazon\nRechnungsnummer\nDE1\n/Lieferdatum\n1 Mai 2026\nVerkauft von\nMuster\nUSt.\n19%\n10,00 €\n1,90 €\n7%\n10,00 €\n0,70 €\nUSt. Gesamt\nGesamtpreis\n22,60 €",
		"0 % no reason": "amazon\nRechnungsnummer\nDE1\n/Lieferdatum\n1 Mai 2026\nVerkauft von\nMuster\nUSt.\n0%\n10,00 €\n0,00 €\nUSt. Gesamt\nGesamtpreis\n10,00 €",
		"not adding up": "STRATO   Rechnungsnummer: DRP1  01.01.2026  Umsatzsteuer (19,00%) EUR 4,79 Summe netto EUR 25,21 Summe Rechnungsbetrag EUR 31,00",
		"VAT":           "Receipt\nInvoice number\nA 1\nDate paid\nMay 1, 2026\nAnthropic Ireland, Limited\nVAT 23%\nTotal\n€10.00",
		"unknown":       "Rechnung Nr. 1 vom 01.01.2026 Summe 10,00 EUR",
	} {
		if r, ok := ReadText(text); ok {
			t.Errorf("%s: read as %+v", name, r)
		}
	}
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }

// The due day as the receipts say it; made up around their wording.
func TestDue(t *testing.T) {
	issued := date(2026, 11, 9)
	for _, c := range []struct {
		text string
		want time.Time
	}{
		{"Rechnungsdatum: 27.10.2026 Fälligkeitsdatum: \n \n27.11.2026", date(2026, 11, 27)},
		{"Per SEPA-Lastschrift wird der Rechnungsbetrag zum Fälligkeitstag 18.11.2026 abgebucht.", date(2026, 11, 18)},
		{"Den zu zahlenden Betrag buchen wir am 17.11.2026 von Ihrem Konto ab", date(2026, 11, 17)},
		{"Der Betrag von 44,98 € wird am 20.11.2026 von dem Konto eingezogen.", date(2026, 11, 20)},
		{"Auftraggeber\nMax Mustermann\nBezahlt \n \nZahlungsreferenznummer", issued},
		{"Receipt\nDate paid\nNovember 9, 2026", issued},
		{"Der Rechnungsbetrag wird entsprechend der Prenotification abgebucht.", issued}, // none named
		{"Fälligkeitsdatum: 01.11.2026", issued},                                         // before the receipt itself: not taken
	} {
		if got := due(c.text, issued); !got.Equal(c.want) {
			t.Errorf("%q: due %v, want %v", c.text, got, c.want)
		}
	}
}

// An e-invoice's XML makes a receipt at one rate: the ordinary one, or 0 % delivered from
// another EU country; a credit note, two rates or another currency are left to the text.
func TestFromFacts(t *testing.T) {
	d := time.Date(2026, 12, 17, 0, 0, 0, 0, time.Local)
	base := einvoice.Facts{Number: "INV-1", TypeCode: "380", Date: d, Seller: "Beispiel Versand", SellerVAT: "DE000000001",
		Currency: "EUR", Net: 9.32, Tax: 1.77, Gross: 11.09, Taxes: []einvoice.TaxPart{{Category: "S", Rate: 19, Basis: 9.32, Amount: 1.77}}}
	r, ok := fromFacts(base)
	want := Receipt{Supplier: "Beispiel Versand", Number: "INV-1", Date: d, Due: d, Net: 9.32, Tax: 1.77, Gross: 11.09, Rate: 19}
	if !ok || r != want {
		t.Errorf("read %+v %v, want %+v", r, ok, want)
	}
	intra := base
	intra.SellerVAT, intra.Tax, intra.Gross = "LU00000001", 0, 9.32
	intra.Taxes = []einvoice.TaxPart{{Category: "K", Rate: 0, Basis: 9.32}}
	if r, ok := fromFacts(intra); !ok || r.Rule != RuleIntraEU || r.Rate != 0 {
		t.Errorf("delivered from the EU: %+v %v", r, ok)
	}
	credit := base
	credit.TypeCode = "381"
	two := base
	two.Taxes = append(two.Taxes, einvoice.TaxPart{Category: "S", Rate: 7})
	wrong := base
	wrong.Gross = 12
	for name, f := range map[string]einvoice.Facts{"credit note": credit, "two rates": two, "sums not adding up": wrong} {
		if _, ok := fromFacts(f); ok {
			t.Errorf("%s: read", name)
		}
	}
}
