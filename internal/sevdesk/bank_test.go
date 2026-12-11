package sevdesk

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
)

func TestPeriod(t *testing.T) {
	paid := time.Date(2026, 12, 9, 0, 0, 0, 0, time.Local)
	for purpose, want := range map[string]string{
		"STEUERNR 99/123/45678 LOHNST OKT.26 379,08EUR":                "10/2026",
		"STEUERNR 99/123/45678 LOHNST MAI 26 379,08EUR":                "05/2026",
		"STEUERNR 99/123/45678 UMS.ST MRZ.26 1.234,56EUR":              "03/2026",
		"ERSTATT.12345/67890 UMS.ST SEP.26 27,16 EUR":                  "09/2026",
		"STEUERNR 99/123/45678 KOERPST 3VJ.26 4.170,41EUR":             "Q3/2026",
		"STEUERNR 99/123/45678 KOERPST 2025 4.145,16EUR":               "2025",
		"ERSTATT.12345/67890 UMS.ST 2025 2,87 EUR":                     "2025",
		"1234567890 OB-12345678 EUR 209,66. BEITRAG 1126 - 1126":       "11/2026",
		"Lohn - Gehalt Abrechnung 11/2026":                             "11/2026",
		"STEUERNR 99/123/45678 SKAPST 011226 8.000,00EUR SOLSKAP 0112": "01.12.2026",
		"123456789012/Gewerbesteuer VZ 2026":                           "2026",
		"Beitrag ohne Zeitraum":                                        "12/2026",
	} {
		if got := Period(purpose, paid); got != want {
			t.Errorf("Period(%q) = %q, want %q", purpose, got, want)
		}
	}
}

func TestBankRuleFor(t *testing.T) {
	rules := []config.BankRule{
		{Name: "LSt", Match: "LOHNST", Account: "3730"},
		{Name: "Aus", Match: "Gehalt", Account: "3720", Off: true},
		{Name: "Ohne", Match: "Abrechnung"}, // no account: not applied
		{Name: "SV", Match: "Knappschaft, Rentenversicherung", Account: "3759"},
	}
	for _, c := range []struct {
		payee, purpose, want string
	}{
		{"Finanzamt Musterstadt", "STEUERNR 1 LOHNST OKT.26", "LSt"},
		{"Deutsche Rentenversicherung Knappschaft-Bahn-See", "BEITRAG 1126", "SV"},
		{"Max Mustermann", "Lohn - Gehalt Abrechnung 11/2026", ""},
	} {
		r, ok := BankRuleFor(rules, Transaction{Payee: c.payee, Purpose: c.purpose})
		if got := map[bool]string{true: r.Name}[ok]; got != c.want {
			t.Errorf("%s / %s: rule %q, want %q", c.payee, c.purpose, got, c.want)
		}
	}
}

func TestBankNumber(t *testing.T) {
	tx := Transaction{Payee: "Erika Mustermann", Purpose: "Lohn - Gehalt Abrechnung 11/2026", Date: time.Date(2026, 11, 24, 0, 0, 0, 0, time.Local)}
	taken := map[string]bool{"20261124-1": true}
	got, err := BankNumber(tx, func(n string) (bool, error) { return taken[n], nil })
	if err != nil || got != "20261124-2" {
		t.Errorf("number %q, %v", got, err)
	}
	if what := BankWhat(config.BankRule{Name: "Gehalt"}, tx); what != "Gehalt 11/2026" {
		t.Errorf("what %q", what)
	}
}

func TestBookOpen(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)
	fake := &fakeSevdesk{legacy: true, filed: []string{"20261116-1"}, transactions: `[
		{"id":"77","valueDate":"2026-11-16T00:00:00+01:00","amount":"-379.08","payeePayerName":"Finanzamt Musterstadt","paymtPurpose":"STEUERNR 99/123/45678  LOHNST OKT.26 379,08EUR","status":"100","checkAccount":{"id":"5860330","objectName":"CheckAccount"}},
		{"id":"78","valueDate":"2026-11-16T00:00:00+01:00","amount":"27.16","payeePayerName":"Finanzamt Musterstadt","paymtPurpose":"ERSTATT.1/2 KOERPST 3VJ.26 27,16 EUR","status":"100","checkAccount":{"id":"5860330","objectName":"CheckAccount"}},
		{"id":"79","valueDate":"2026-11-20T00:00:00+01:00","amount":"-12.00","payeePayerName":"Bäckerei","paymtPurpose":"Brötchen","status":"100","checkAccount":{"id":"5860330","objectName":"CheckAccount"}},
		{"id":"80","valueDate":"2024-11-18T00:00:00+01:00","amount":"-500.00","payeePayerName":"Finanzamt Musterstadt","paymtPurpose":"LOHNST OKT.24","status":"100","checkAccount":{"id":"5839460","objectName":"CheckAccount"}},
		{"id":"81","valueDate":"2026-11-25T00:00:00+01:00","amount":"-379.08","payeePayerName":"Finanzamt Musterstadt","paymtPurpose":"LOHNST NOV.26","status":"400","checkAccount":{"id":"5860330","objectName":"CheckAccount"}}]`}
	server := httptest.NewServer(fake)
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	rules := []config.BankRule{{Name: "LSt", Match: "LOHNST", Account: "3730"}, {Name: "KSt", Match: "KOERPST", Account: "Körperschaftsteuer"}}
	if err := BookOpen(client, rules, now); err != nil {
		t.Fatal(err)
	}
	// The two open ones of the last weeks with a rule: the bakery's has none, the one of 2024 is
	// too old, the booked one booked.
	// Each by its amount as the bank has it: paid out negative, a refund positive.
	if got := strings.Join(fake.booked, ", "); got != "5 by 77 -379.08, 5 by 78 27.16" {
		t.Errorf("booked %q", got)
	}
	if len(fake.saves) != 2 {
		t.Fatalf("%d vouchers saved", len(fake.saves))
	}
	// 3730 means the category of that name booked on most — the one sevDesk made, without a number.
	for _, want := range []string{`"description":"20261116-2"`, `"comment":"LSt 10/2026 · STEUERNR 99/123/45678 LOHNST OKT.26 379,08EUR"`, `"creditDebit":"C"`, `"status":100`, `"sumGross":379.08`, `"id":"1164580"`, `"taxType":"default"`, `"taxRate":0`, `"supplierName":"Finanzamt Musterstadt"`, `"paymentDeadline":"16.11.2026"`} {
		if !strings.Contains(fake.saves[0], want) {
			t.Errorf("first voucher without %s: %s", want, fake.saves[0])
		}
	}
	for _, want := range []string{`"description":"20261116-3"`, `"creditDebit":"D"`, `"sumGross":27.16`, `"id":"1185022"`} {
		if !strings.Contains(fake.saves[1], want) {
			t.Errorf("refund without %s: %s", want, fake.saves[1])
		}
	}
	if strings.Contains(fake.saves[0], "filename") {
		t.Error("a file name sent without a file")
	}

	// Paying fails: the voucher deleted again, the error told.
	fake.bookFails, fake.booked, fake.saves = true, nil, nil
	if err := BookOpen(client, rules[:1], now); err == nil || !strings.Contains(err.Error(), "no") {
		t.Errorf("err %v", err)
	}
	if strings.Join(fake.deleted, ",") != "5" {
		t.Errorf("deleted %v", fake.deleted)
	}
}
