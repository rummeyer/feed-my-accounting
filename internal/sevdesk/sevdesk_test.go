package sevdesk

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/mailreceipts"
)

// As the PDF library reads Vodafone's invoices, numbers made up.
const (
	mobileText = "Ihre Vodafone-RechnungRechnungsnummerKundennummerSeite123456789987654321 von 4Rechnungsnummer: 123456789 Kundennummer: 987654321Vodafone KundenserviceFirmaMuster GmbHMax MustermannMusterweg 112345 Musterstadt" +
		"Guten Tag,hier ist Ihre Vodafone-Mobilfunkrechnung fürden Zeitraum vom 05.10.2026 bis 04.11.2026Ihr Rechnungsbetrag ist:30,05 €ZusammenfassungIhre Rechnung vom10.11.2026für den Rechnungszeitraum vom05.10.2026 - 04.11.2026" +
		"Zu Ihren Gunsten-35,00Zwischensumme20,06Nettorechnungs-betrag in EURUSt. Betragin EURBruttorechnungs-betrag in EUR19 %25,254,8030,05Gesamt25,254,8030,05Zu zahlender Rechnungsbetrag30,05 €"
	cableText = "Vodafone West GmbHVodafone KundenservicePostfach 10 13 00 Bochum Ust.ID: DE 000 000 000Verwendungszweck:111222333Kundennummer:444555666Rechnungsnummer:444555666/26/11Datum:09.11.2026Seite:Seite 1 von 2" +
		"IHRE RECHNUNG November 2026Zwischensumme Nettobetrag37,80davon Netto für Leistungen Vodafone zum Steuersatz 19%37,80Umsatzsteuer 19%7,18davon USt. 19% von Vodafone7,18Rechnungsbetrag44,98Forderung aus Vormonat(en) bis 08.11.20260,00Zu zahlender Betrag44,98"
)

// The mobile invoice's layout since December 2026, as the PDF library reads it; made up.
const mobile2Text = "    Vodafone GmbH KundenBetreuung 40000 MusterstadtKunden-Nr.:987654321Firma 2/123456789EI\n" +
	"Muster GmbHRechnungs-Nummer:Max Mustermann123456789012Musterweg 1Datum:09.12.202612345 Musterstadt\n" +
	"Ihre Vodafone-Rechnung für Dezember 2026 \nDie Summe Ihrer aktuellen Rechnung beträgt:    51,97 EUR\n" +
	"Seite:       2 von 3       USt.-SatzNettorechnungsbetragUSt.-BetragBruttorechnungsbetrag  19 %             43,67EUR              8,30EUR             51,97EUR" +
	"Summe             43,67EUR              8,30EUR             51,97EURDen zu zahlenden Betrag buchen wir ab."

func TestReadVodafoneSinceDecember2026(t *testing.T) {
	r, ok := readVodafone(mobile2Text)
	if !ok {
		t.Fatal("the mobile invoice not read")
	}
	want := Receipt{Kind: KindVodafoneMobile, Supplier: "Vodafone GmbH", Number: "123456789012", Date: time.Date(2026, 12, 9, 0, 0, 0, 0, time.Local), Net: 43.67, Tax: 8.30, Gross: 51.97, Rate: 19}
	if r != want {
		t.Errorf("%+v, want %+v", r, want)
	}
	if _, ok := readVodafone(strings.Replace(mobile2Text, "51,97EURDen", "52,97EURDen", 1)); ok {
		t.Error("read with sums that do not add up")
	}
}

func TestReadVodafone(t *testing.T) {
	r, ok := readVodafone(strings.ReplaceAll(mobileText, "25,254,8030,05", "\n25,25\n4,80\n30,05\n"))
	if !ok {
		t.Fatal("the mobile invoice not read")
	}
	want := Receipt{Kind: KindVodafoneMobile, Supplier: "Vodafone GmbH", Number: "123456789", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.Local), Net: 25.25, Tax: 4.80, Gross: 30.05, Rate: 19}
	if r != want {
		t.Errorf("mobile: %+v, want %+v", r, want)
	}
	r, ok = readVodafone(cableText)
	if !ok {
		t.Fatal("the cable invoice not read")
	}
	want = Receipt{Kind: KindVodafoneCable, Supplier: "Vodafone West GmbH", Number: "444555666/26/11", Date: time.Date(2026, 11, 9, 0, 0, 0, 0, time.Local), Net: 37.80, Tax: 7.18, Gross: 44.98, Rate: 19}
	if r != want {
		t.Errorf("cable: %+v, want %+v", r, want)
	}
	// Sums that do not add up, or no invoice at all: not read, mailed to the Autobox instead.
	if _, ok := readVodafone(strings.Replace(cableText, "Rechnungsbetrag44,98", "Rechnungsbetrag45,98", 1)); ok {
		t.Error("sums that do not add up were read")
	}
	if _, ok := readVodafone("Apple Rechnung Datum: 01.11.2026"); ok {
		t.Error("something that is no Vodafone invoice was read")
	}
}

// fakeSevdesk answers as sevDesk does, keeping what it was sent.
type fakeSevdesk struct {
	filed    []string // the descriptions of vouchers it has
	uploaded string
	saved    string
	legacy   bool // on bookkeeping system 1.0
	skr03    bool // its chart of accounts SKR03, not SKR04
	// The bank's: its transactions as sevDesk sends them, the vouchers paid by one — "5 by 77"
	// — and deleted, and whether paying fails.
	transactions string
	booked       []string
	deleted      []string
	bookFails    bool
	drafted      []string
	saves        []string
}

func (f *fakeSevdesk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "secret-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/Voucher":
		var objects []map[string]string
		for _, d := range f.filed {
			if strings.Contains(d, r.URL.Query().Get("descriptionLike")) {
				objects = append(objects, map[string]string{"id": "1", "description": d})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"objects": objects})
	case r.Method == http.MethodGet && r.URL.Path == "/Tools/bookkeepingSystemVersion":
		version := "2.0"
		if f.legacy {
			version = "1.0"
		}
		_, _ = io.WriteString(w, `{"objects":{"version":"`+version+`"}}`)
	case r.Method == http.MethodGet && r.URL.Path == "/SevClient":
		chart, system := "skr04", "2"
		if f.skr03 {
			chart, system = "skr03", "1"
		}
		_, _ = io.WriteString(w, `{"objects":[{"id":"1","chartOfAccounts":"`+chart+`","accountingSystem":{"id":"`+system+`","objectName":"AccountingSystem"}}]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/AccountingType":
		_, _ = io.WriteString(w, `{"objects":[{"id":"88","name":"Festnetz","skr03":"4920","skr04":"6805","active":"1"},{"id":"90","name":"Mobil","skr03":"4920","skr04":"6805","active":"1"},
			{"id":"91","name":"Alt","skr03":"4920","skr04":"6805","active":"0"},{"id":"72","name":"Bürobedarf","skr03":"4930","skr04":"6815","active":"1"},
			{"id":"25230","name":"Verbindlichkeiten aus Lohn- und Kirchensteuer","skr03":"1741","skr04":"3730","active":"1"},
			{"id":"1164580","name":"Verbindlichkeiten aus Lohn- und Kirchensteuer","skr04":null,"active":"1"},
			{"id":"1185022","name":"Körperschaftsteuer","skr04":null,"active":"1"},
			{"id":"25234","name":"Reisekosten Verpflegungsmehraufwand Arbeitnehmer","skr04":"6664","active":"1"}]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/AccountingSystemNumber":
		// A booking account made in sevDesk: its number here, SKR04's system 2 — the other
		// systems' the same number for something else.
		nums := map[string]string{"7600": `[{"number":"7600","accountingType":{"id":"72"},"accountingSystem":{"id":"3"}},
			{"number":"7600","accountingType":{"id":"1185022"},"accountingSystem":{"id":"2"}}]`,
			"2200": `[{"number":"2200","accountingType":{"id":"1185022"},"accountingSystem":{"id":"1"}}]`}[r.URL.Query().Get("number")]
		if nums == "" {
			nums = "[]"
		}
		_, _ = io.WriteString(w, `{"objects":`+nums+`}`)
	case r.Method == http.MethodGet && r.URL.Path == "/VoucherPos":
		// How often each category was booked on: Mobil most.
		total := map[string]string{"88": "0", "90": "25", "91": "99", "72": "39", "25230": "0", "1164580": "12", "1185022": "3", "25234": "23"}[r.URL.Query().Get("accountingType[id]")]
		_, _ = io.WriteString(w, `{"objects":[],"total":`+total+`}`)
	case r.Method == http.MethodGet && r.URL.Path == "/TaxSet":
		_, _ = io.WriteString(w, `{"objects":[{"id":"89399","text":"Steuerfreie Umsätze §4 UStG","showDebitVoucher":"1"},
			{"id":"89400","text":"Reverse Charge gem. §13b UStG","showDebitVoucher":"1"},{"id":"89402","text":"Innergemeinschaftliche Lieferungen 19%","showDebitVoucher":"1"},
			{"id":"114908","text":"innergemeinschaftliche Lieferungen 19%"}]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/ReceiptGuidance/forAccountNumber":
		// An object, as sevDesk sends it, not the list its API's description has.
		_, _ = io.WriteString(w, `{"objects":{"accountDatevId":4711,"accountNumber":"`+r.URL.Query().Get("accountNumber")+`","accountName":"Mobilfunk",
			"allowedTaxRules":[{"name":"VORST_ABZUGSF_AUFW","description":"Vorsteuerabziehbare Aufwendungen","id":9,"taxRates":["ZERO","SEVEN","NINETEEN"]},
				{"name":"INNERGEM_ERWERB","id":8,"taxRates":["ZERO"]},{"name":"REV_CHARGE_13B_EU_0","id":14,"taxRates":["ZERO"]}],"allowedReceiptTypes":["EXPENSE"]}}`)
	case r.Method == http.MethodPost && r.URL.Path == "/Voucher/Factory/uploadTempFile":
		file, header, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(file)
		f.uploaded = header.Filename + ":" + string(data)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"objects":{"pages":1,"filename":"f019bec36c65f5a0e7d2c63cc33f0681.pdf"}}`)
	case r.Method == http.MethodPost && r.URL.Path == "/Voucher/Factory/saveVoucher":
		data, _ := io.ReadAll(r.Body)
		f.saved = string(data)
		f.saves = append(f.saves, f.saved)
		var v struct {
			Voucher struct {
				Description string `json:"description"`
			} `json:"voucher"`
		}
		_ = json.Unmarshal(data, &v)
		f.filed = append(f.filed, v.Voucher.Description) // its number known from now on
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"objects":{"voucher":{"id":"5"}}}`)
	case r.Method == http.MethodGet && r.URL.Path == "/CheckAccountTransaction":
		_, _ = io.WriteString(w, `{"objects":`+f.transactions+`}`)
	case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/bookAmount"):
		if f.bookFails {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"no"}}`)
			return
		}
		var in struct {
			Amount                  float64 `json:"amount"`
			CheckAccountTransaction struct {
				ID any `json:"id"`
			} `json:"checkAccountTransaction"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.booked = append(f.booked, fmt.Sprintf("%s by %s %.2f", strings.Split(r.URL.Path, "/")[2], in.CheckAccountTransaction.ID, in.Amount))
		_, _ = io.WriteString(w, `{"objects":{}}`)
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/Voucher/"):
		// As sevDesk: only a draft deleted, so one made a draft first.
		data, _ := io.ReadAll(r.Body)
		if strings.Contains(string(data), `"status":50`) {
			f.drafted = append(f.drafted, strings.TrimPrefix(r.URL.Path, "/Voucher/"))
		}
		_, _ = io.WriteString(w, `{"objects":{}}`)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/Voucher/"):
		id := strings.TrimPrefix(r.URL.Path, "/Voucher/")
		if !slices.Contains(f.drafted, id) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.deleted = append(f.deleted, id)
		_, _ = io.WriteString(w, `{"objects":[null]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestFileDraft(t *testing.T) {
	fake := &fakeSevdesk{}
	server := httptest.NewServer(fake)
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	r := Receipt{Kind: KindVodafoneMobile, Supplier: "Vodafone GmbH", Number: "123456789", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.Local), Net: 25.25, Tax: 4.80, Gross: 30.05, Rate: 19}
	a := email.Attachment{Filename: "11_2026_Rechnung_Vodafone_Mobilfunk.pdf", Data: []byte("%PDF")}
	if err := File(client, r, "6805", a); err != nil {
		t.Fatal(err)
	}
	if fake.uploaded != a.Filename+":%PDF" {
		t.Errorf("uploaded %q", fake.uploaded)
	}
	var saved struct {
		Voucher        map[string]any   `json:"voucher"`
		VoucherPosSave []map[string]any `json:"voucherPosSave"`
		Filename       string           `json:"filename"`
	}
	if err := json.Unmarshal([]byte(fake.saved), &saved); err != nil {
		t.Fatal(err)
	}
	v, pos := saved.Voucher, saved.VoucherPosSave[0]
	if v["status"] != 100.0 || v["creditDebit"] != "C" || v["voucherDate"] != "10.11.2026" || v["description"] != "123456789" || v["supplierName"] != "Vodafone GmbH" {
		t.Errorf("voucher %v", v)
	}
	if rule := v["taxRule"].(map[string]any); rule["id"] != "9" || rule["objectName"] != "TaxRule" {
		t.Errorf("tax rule %v", rule)
	}
	if account := pos["accountDatev"].(map[string]any); account["id"] != 4711.0 || pos["sumGross"] != 30.05 || pos["sumNet"] != 25.25 || pos["taxRate"] != 19.0 || pos["net"] != false {
		t.Errorf("position %v", pos)
	}
	if saved.Filename != "f019bec36c65f5a0e7d2c63cc33f0681.pdf" || !strings.HasSuffix(fake.saved, `"voucherPosDelete":null,"filename":"f019bec36c65f5a0e7d2c63cc33f0681.pdf"}`) {
		t.Errorf("the file not attached last: %s", fake.saved)
	}

	// In sevDesk already: not filed again.
	fake.filed, fake.saved, fake.uploaded = []string{"123456789"}, "", ""
	if err := File(client, r, "6805", a); err != nil || fake.saved != "" || fake.uploaded != "" {
		t.Errorf("filed a second time: %v %q", err, fake.saved)
	}

	// A token not accepted is said plainly.
	client.Token = "wrong"
	if err := File(client, r, "6805", a); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("a wrong token: %v", err)
	}
}

func TestDeliverer(t *testing.T) {
	cfg := &config.Config{Accounting: config.AccountingConfig{Provider: config.ProviderSevdeskAPI,
		Sevdesk: config.SevdeskAPIConfig{Token: "secret-token", VodafoneMobile: "6805"}}}
	var mailed []string
	send := func(vendor string, a email.Attachment) error {
		mailed = append(mailed, vendor+" "+a.Filename)
		return nil
	}
	deliver := Deliverer(cfg, send)
	if deliver == nil {
		t.Fatal("no deliverer with a token and an account")
	}
	// What it cannot read goes by mail.
	if err := deliver("Apple", email.Attachment{Filename: "apple.pdf", Data: []byte("%PDF")}); err != nil || len(mailed) != 1 {
		t.Errorf("Apple's receipt not mailed: %v %v", err, mailed)
	}
	for _, c := range []config.AccountingConfig{
		{Provider: "sevdesk", Sevdesk: cfg.Accounting.Sevdesk},
		{Provider: config.ProviderSevdeskAPI, Sevdesk: config.SevdeskAPIConfig{VodafoneMobile: "6805"}},
		{Provider: config.ProviderSevdeskAPI, Sevdesk: config.SevdeskAPIConfig{Token: "secret-token"}},
	} {
		if Deliverer(&config.Config{Accounting: c}, send) != nil {
			t.Errorf("a deliverer for %+v", c)
		}
	}
}

// The accounts by vendor: Apple's, Amazon's and a rule's by its name, a rule off left out.
func TestAccounts(t *testing.T) {
	cfg := &config.Config{Accounting: config.AccountingConfig{Provider: config.ProviderSevdeskAPI,
		Sevdesk: config.SevdeskAPIConfig{Token: "secret-token", Apple: " 6837 "}}}
	cfg.MailReceipts.Rules = []mailreceipts.Rule{
		{Name: "Muster Hosting", From: "example.com", Account: "6810"},
		{Name: "Muster Steuer", From: "example.org", Account: "6827", Off: true},
		{Name: "Muster Ohne", From: "example.net"},
	}
	got := accounts(cfg)
	if len(got) != 2 || got["Apple"] != "6837" || got["Muster Hosting"] != "6810" {
		t.Errorf("accounts: %v", got)
	}
	if d := Drafts(cfg); d["apple"] != "all" || d["vodafone"] != "" || d["amazon"] != "" || d["mail-receipts"] != "some" {
		t.Errorf("drafts: %v", d)
	}
	cfg.Accounting.Sevdesk.VodafoneCable = "6810"
	cfg.MailReceipts.Rules[2].Account = "6815"
	if d := Drafts(cfg); d["vodafone"] != "all" || d["mail-receipts"] != "all" {
		t.Errorf("drafts with Vodafone's cable account and all rules': %v", d)
	}
}

// The tax rule by the receipt: the one named, else the first at its rate; none for a rule the
// account does not allow.
func TestGuideRule(t *testing.T) {
	server := httptest.NewServer(&fakeSevdesk{})
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	for _, c := range []struct {
		rate       int
		rule, want string
	}{{19, "", "9"}, {0, RuleIntraEU, "8"}, {0, RuleReverseEU, "14"}, {0, RuleTaxFree, "9"}, {0, "REV_CHARGE_13B_MIT_VORST_ABZUG_0", ""}} {
		account, err := client.Guide("6815", c.rate, c.rule)
		if account.TaxRule != c.want || (c.want == "") != (err != nil) {
			t.Errorf("%d %% %s: rule %q, %v", c.rate, c.rule, account.TaxRule, err)
		}
	}
}

// On bookkeeping system 1.0: the category booked on most with the number, the tax type
// default — and for a receipt without German VAT the rule's tax set, the latest so named.
func TestFileDraftLegacy(t *testing.T) {
	fake := &fakeSevdesk{legacy: true}
	server := httptest.NewServer(fake)
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	a := email.Attachment{Filename: "muster.pdf", Data: []byte("%PDF")}
	saved := func() (map[string]any, map[string]any) {
		var s struct {
			Voucher        map[string]any   `json:"voucher"`
			VoucherPosSave []map[string]any `json:"voucherPosSave"`
		}
		if err := json.Unmarshal([]byte(fake.saved), &s); err != nil {
			t.Fatal(err)
		}
		return s.Voucher, s.VoucherPosSave[0]
	}
	r := Receipt{Supplier: "Muster Mobil GmbH", Number: "M-1", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.Local), Net: 25.25, Tax: 4.80, Gross: 30.05, Rate: 19}
	if err := File(client, r, "6805", a); err != nil {
		t.Fatal(err)
	}
	v, pos := saved()
	if v["taxType"] != "default" || v["taxRule"] != nil || v["taxSet"] != nil {
		t.Errorf("voucher %v", v)
	}
	if c, _ := pos["accountingType"].(map[string]any); c == nil || c["id"] != "90" || pos["accountDatev"] != nil {
		t.Errorf("position %v: not on Mobil", pos)
	}
	r = Receipt{Supplier: "Muster EU", Number: "M-2", Date: r.Date, Net: 10.07, Gross: 10.07, Rule: RuleIntraEU}
	if err := File(client, r, "6815", a); err != nil {
		t.Fatal(err)
	}
	v, pos = saved()
	if set, _ := v["taxSet"].(map[string]any); v["taxType"] != "custom" || set == nil || set["id"] != "114908" || v["taxRule"] != nil {
		t.Errorf("voucher %v", v)
	}
	if c, _ := pos["accountingType"].(map[string]any); c == nil || c["id"] != "72" || pos["taxRate"] != 0.0 {
		t.Errorf("position %v", pos)
	}
}

// On 1.0 a booking account made in sevDesk — Körperschaftsteuer, its 7600 in SKR04's
// AccountingSystemNumber, not in itself — is found by its number too; one of another system's
// number, or none, not.
func TestCategoryByName(t *testing.T) {
	server := httptest.NewServer(&fakeSevdesk{legacy: true})
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	for number, want := range map[string]string{"7600": "1185022", "Körperschaftsteuer": "1185022", "3730": "1164580"} {
		if a, err := client.Category(number); err != nil || a.Category != want {
			t.Errorf("%s: %+v %v", number, a, err)
		}
	}
	if _, err := client.Category("7601"); err == nil {
		t.Error("7601: found")
	}
	// On SKR03 the same categories by SKR03's numbers, and SKR04's not.
	server3 := httptest.NewServer(&fakeSevdesk{legacy: true, skr03: true})
	defer server3.Close()
	client = &Client{Token: "secret-token", Base: server3.URL, HTTP: server3.Client()}
	for number, want := range map[string]string{"2200": "1185022", "4920": "90", "1741": "1164580"} {
		if a, err := client.Category(number); err != nil || a.Category != want {
			t.Errorf("SKR03 %s: %+v %v", number, a, err)
		}
	}
	for _, number := range []string{"7600", "6805"} {
		if a, err := client.Category(number); err == nil {
			t.Errorf("SKR03 %s: found %+v", number, a)
		}
	}
}

// The travel expenses made here: filed as they are known, not read — at 0 % on their kind's
// account, the PDF attached; without a total, or a kind without an account, not.
func TestFileKnown(t *testing.T) {
	cfg := &config.Config{Accounting: config.AccountingConfig{Provider: config.ProviderSevdeskAPI,
		Sevdesk: config.SevdeskAPIConfig{Token: "secret-token", Meals: "6664"}}}
	if d := Drafts(cfg); d["travel"] != "some" {
		t.Errorf("drafts: %v", d)
	}
	cfg.Accounting.Sevdesk.Mileage, cfg.Accounting.Sevdesk.Lodging = "6668", "6660"
	if d := Drafts(cfg); d["travel"] != "all" {
		t.Errorf("drafts with all three: %v", d)
	}
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local)
	a := email.Attachment{Filename: "11_2026_Reisekosten_Verpflegungsmehraufwand.pdf", Data: []byte("%PDF"),
		Known: &email.Known{Kind: email.KindMeals, Supplier: "Max Mustermann", Number: "RK-2026-11-AB12", Date: day, Gross: 196}}
	r, ok := Known(a)
	if !ok || r.Kind != email.KindMeals || r.Net != 196 || r.Gross != 196 || r.Rate != 0 || r.Rule != RuleTaxFree || !r.Date.Equal(day) {
		t.Fatalf("known: %+v %v", r, ok)
	}
	if _, ok := Known(email.Attachment{Known: &email.Known{Kind: email.KindMeals}}); ok {
		t.Error("known without a total")
	}
	if _, ok := Known(email.Attachment{Data: []byte("%PDF")}); ok {
		t.Error("known without being told")
	}
	fake := &fakeSevdesk{legacy: true}
	server := httptest.NewServer(fake)
	defer server.Close()
	client := &Client{Token: "secret-token", Base: server.URL, HTTP: server.Client()}
	if err := File(client, r, accounts(cfg)[r.Kind], a); err != nil {
		t.Fatal(err)
	}
	var s struct {
		Voucher        map[string]any   `json:"voucher"`
		VoucherPosSave []map[string]any `json:"voucherPosSave"`
	}
	if err := json.Unmarshal([]byte(fake.saved), &s); err != nil {
		t.Fatal(err)
	}
	v, pos := s.Voucher, s.VoucherPosSave[0]
	if v["supplierName"] != "Max Mustermann" || v["description"] != "RK-2026-11-AB12" || v["voucherDate"] != "27.11.2026" || v["status"] != 100.0 {
		t.Errorf("voucher %v", v)
	}
	if c, _ := pos["accountingType"].(map[string]any); c == nil || c["id"] != "25234" || pos["taxRate"] != 0.0 || pos["sumGross"] != 196.0 {
		t.Errorf("position %v", pos)
	}
}
