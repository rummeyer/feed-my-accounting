package einvoice

import (
	"strings"
	"testing"
	"time"
)

func sample() Invoice {
	d := func(day, month int) time.Time { return time.Date(2026, time.Month(month), day, 0, 0, 0, 0, time.Local) }
	return Invoice{
		Number: "0204", Issued: d(31, 12), PeriodFrom: d(1, 12), PeriodTo: d(31, 12), Due: time.Date(2027, 1, 30, 0, 0, 0, 0, time.Local),
		Seller: Party{Name: "Muster Consulting GmbH", Street: "Musterweg 1", Zip: "12345", City: "Musterstadt", Contact: "Max Mustermann",
			Phone: "+49 30 1234567", Email: "max@example.com", VATID: "DE 123 456 789", TaxNo: "12/345/67890", Managers: "Max Mustermann", Register: "Amtsgericht Musterstadt, HRB 1234"},
		Buyer:    Party{Name: "Acme GmbH", Street: "Hauptstraße 5", Zip: "54321", City: "Beispielstadt", Email: "rechnung@acme.example", VATID: "DE987654321"},
		BuyerRef: "4500012345", OrderRef: "4500012345",
		Lines:      []Line{{ArticleNo: "0102", Name: "Beratung", Description: "Software-Architektur & Projektleitung\nAbrechnung in Stunden gemäß Zeitnachweis", Quantity: 15400, Unit: "HUR", Price: 15000}},
		VATPercent: 19,
		Bank:       Bank{Name: "Musterbank", IBAN: "DE02 1203 0000 0000 2020 51", BIC: "BYLADEM1001"},
		Title:      "Rechnungs Nr. 0204",
		Texts: []string{"Zahlungsbedingungen: Zahlung innerhalb von 30 Tagen ab Rechnungseingang ohne Abzüge.",
			"Den Betrag erlauben wir uns für die erbrachte Dienstleistung im Rahmen Ihrer Bestellung Nr. 4500012345 zu berechnen.",
			"Der Leistungsnachweis befindet sich im Anhang.", "Vielen Dank."},
		Attachments: []Attachment{{Name: "0204_WorkLog.pdf", Data: []byte("%PDF-1.4 work log")}},
	}
}

// The sums as the tax office counts them: net, 19 %, gross; and in German.
func TestSums(t *testing.T) {
	inv := sample()
	if inv.Net() != 2310000 || inv.VAT() != 438900 || inv.Gross() != 2748900 {
		t.Fatalf("sums: %d %d %d", inv.Net(), inv.VAT(), inv.Gross())
	}
	if Euro(inv.Gross()) != "27.489,00 EUR" || German(15400, 2) != "154,00" || German(5, 2) != "0,05" {
		t.Fatalf("german: %s %s", Euro(inv.Gross()), German(15400, 2))
	}
	// Rounded half away from zero: 7,5 h at 33,33 € is 249,975 €, 249,98 €.
	if l := (Line{Quantity: 750, Price: 3333}); l.Total() != 24998 {
		t.Fatalf("rounding: %d", l.Total())
	}
}

// What the XRechnung must hold is said before it is made.
func TestCheckNamesWhatIsMissing(t *testing.T) {
	inv := sample()
	if err := inv.Check(); err != nil {
		t.Fatal(err)
	}
	inv.Buyer.Email, inv.Bank.IBAN, inv.BuyerRef = "", "", ""
	err := inv.Check()
	if err == nil || !strings.Contains(err.Error(), "E-Mail des Kunden") || !strings.Contains(err.Error(), "IBAN") || !strings.Contains(err.Error(), "Käuferreferenz") {
		t.Fatalf("check: %v", err)
	}
}

// The XRechnung has what sevDesk's had, in its places — and reads back as the template of the next.
func TestCIIRoundTrip(t *testing.T) {
	x := string(CII(sample()))
	for _, want := range []string{
		"urn:cen.eu:en16931:2017#compliant#urn:xeinkauf.de:kosit:xrechnung_3.0",
		"<ram:ID>0204</ram:ID>", "<ram:TypeCode>380</ram:TypeCode>",
		`<ram:BilledQuantity unitCode="HUR">154.0000</ram:BilledQuantity>`,
		"<ram:ChargeAmount>150.0000</ram:ChargeAmount>",
		"<ram:LineTotalAmount>23100.00</ram:LineTotalAmount>",
		`<ram:TaxTotalAmount currencyID="EUR">4389.00</ram:TaxTotalAmount>`,
		"<ram:GrandTotalAmount>27489.00</ram:GrandTotalAmount>",
		"<ram:IBANID>DE02120300000000202051</ram:IBANID>",
		`<ram:ID schemeID="VA">DE123456789</ram:ID>`, `<ram:ID schemeID="FC">12/345/67890</ram:ID>`,
		"Software-Architektur &amp; Projektleitung\nAbrechnung",
		`<ram:AttachmentBinaryObject mimeCode="application/pdf" filename="0204_WorkLog.pdf">`,
	} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %q", want)
		}
	}
	tpl, err := ReadTemplate([]byte(x))
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Number != "0204" || tpl.Seller.Name != "Muster Consulting GmbH" || tpl.Seller.TaxNo != "12/345/67890" || tpl.Seller.VATID != "DE123456789" ||
		tpl.Seller.Managers != "Max Mustermann" || tpl.Buyer.City != "Beispielstadt" || tpl.Buyer.Email != "rechnung@acme.example" ||
		tpl.BuyerRef != "4500012345" || tpl.OrderRef != "4500012345" || tpl.ArticleNo != "0102" || tpl.ItemName != "Beratung" ||
		tpl.Unit != "HUR" || tpl.Price != 15000 || tpl.VATPercent != 19 || tpl.Bank.BIC != "BYLADEM1001" || tpl.PaymentDays != 30 {
		t.Fatalf("template: %+v", tpl)
	}
}
