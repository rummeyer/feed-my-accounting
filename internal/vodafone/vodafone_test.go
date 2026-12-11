package vodafone

import (
	"fmt"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// parseInvoiceInfo
// ---------------------------------------------------------------------------

func TestParseInvoiceInfo(t *testing.T) {
	tests := []struct {
		name      string
		text      string
		wantMonth string
		wantYear  string
		wantNil   bool
	}{
		{
			"Aktuelle Rechnung format",
			"Aktuelle Rechnung Februar 2026\nRechnung vom 10.02.2026",
			"02", "2026", false,
		},
		{
			"Rechnungsdatum format",
			"Rechnungsdatum: 01. Januar 2026\nKosten: 24,98€",
			"01", "2026", false,
		},
		{
			"März with umlaut",
			"Aktuelle Rechnung März 2026",
			"03", "2026", false,
		},
		{
			"Dezember end of year",
			"Aktuelle Rechnung Dezember 2025\nRechnung vom 10.12.2025",
			"12", "2025", false,
		},
		{"no match", "Willkommen bei Vodafone. Keine Rechnung.", "", "", true},
		{"empty text", "", "", "", true},
		{"unknown month name", "Aktuelle Rechnung January 2026", "", "", true},
		{
			"picks first match",
			"Aktuelle Rechnung Februar 2026\nRechnungsdatum: 15. Januar 2025",
			"02", "2026", false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info := parseInvoiceInfo(tc.text)
			if tc.wantNil {
				if info != nil {
					t.Errorf("expected nil, got month=%s year=%s", info.Month, info.Year)
				}
				return
			}
			if info == nil {
				t.Fatal("expected invoice info, got nil")
			}
			if info.Month != tc.wantMonth {
				t.Errorf("Month = %q, want %q", info.Month, tc.wantMonth)
			}
			if info.Year != tc.wantYear {
				t.Errorf("Year = %q, want %q", info.Year, tc.wantYear)
			}
		})
	}
}

func TestParseInvoiceInfoAllMonths(t *testing.T) {
	for monthName, monthNum := range months {
		t.Run(monthName, func(t *testing.T) {
			info := parseInvoiceInfo("Aktuelle Rechnung " + monthName + " 2026")
			if info == nil {
				t.Fatalf("expected InvoiceInfo for %s, got nil", monthName)
			}
			if info.Month != monthNum {
				t.Errorf("Month = %q, want %q", info.Month, monthNum)
			}
			if info.Year != "2026" {
				t.Errorf("Year = %q, want 2026", info.Year)
			}
			if info.MonthName != monthName {
				t.Errorf("MonthName = %q, want %q", info.MonthName, monthName)
			}
		})
	}
}

func TestParseInvoiceInfoRechnungsdatumAllMonths(t *testing.T) {
	for monthName, monthNum := range months {
		t.Run(monthName, func(t *testing.T) {
			info := parseInvoiceInfo("Rechnungsdatum: 15. " + monthName + " 2025")
			if info == nil {
				t.Fatalf("expected InvoiceInfo for %s, got nil", monthName)
			}
			if info.Month != monthNum {
				t.Errorf("Month = %q, want %q", info.Month, monthNum)
			}
			if info.Year != "2025" {
				t.Errorf("Year = %q, want 2025", info.Year)
			}
		})
	}
}

func TestParseInvoiceInfoEdgeCases(t *testing.T) {
	tests := []struct {
		name      string
		text      string
		wantMonth string
		wantYear  string
		wantNil   bool
	}{
		{"lowercase month", "Aktuelle Rechnung februar 2026", "", "", true},
		{"year too short", "Aktuelle Rechnung Februar 26", "", "", true},
		{
			"extra whitespace in Rechnungsdatum",
			"Rechnungsdatum:  01.  März  2026",
			"03", "2026", false,
		},
		{
			"Rechnungsdatum without colon",
			"Rechnungsdatum 01. April 2026",
			"04", "2026", false,
		},
		{
			"lots of surrounding content",
			"Hallo Nutzer\nDein Vertrag\nDetails\nAktuelle Rechnung Oktober 2025\nBetrag: 39,99€",
			"10", "2025", false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info := parseInvoiceInfo(tc.text)
			if tc.wantNil {
				if info != nil {
					t.Errorf("expected nil, got month=%s year=%s", info.Month, info.Year)
				}
				return
			}
			if info == nil {
				t.Fatal("expected invoice info, got nil")
			}
			if info.Month != tc.wantMonth {
				t.Errorf("Month = %q, want %q", info.Month, tc.wantMonth)
			}
			if info.Year != tc.wantYear {
				t.Errorf("Year = %q, want %q", info.Year, tc.wantYear)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Data structure consistency
// ---------------------------------------------------------------------------

func TestMonthsMapCompleteness(t *testing.T) {
	expected := map[string]string{
		"Januar": "01", "Februar": "02", "März": "03", "April": "04",
		"Mai": "05", "Juni": "06", "Juli": "07", "August": "08",
		"September": "09", "Oktober": "10", "November": "11", "Dezember": "12",
	}
	if len(months) != 12 {
		t.Errorf("months map has %d entries, want 12", len(months))
	}
	for name, num := range expected {
		if got, ok := months[name]; !ok {
			t.Errorf("months map missing %q", name)
		} else if got != num {
			t.Errorf("months[%q] = %q, want %q", name, got, num)
		}
	}
}

func TestMonthNamesCompleteness(t *testing.T) {
	if len(monthNames) != 13 {
		t.Fatalf("monthNames has %d entries, want 13 (index 0 is empty)", len(monthNames))
	}
	if monthNames[0] != "" {
		t.Errorf("monthNames[0] = %q, want empty string", monthNames[0])
	}
	expected := []string{"", "Januar", "Februar", "März", "April", "Mai", "Juni",
		"Juli", "August", "September", "Oktober", "November", "Dezember"}
	for i, want := range expected {
		if monthNames[i] != want {
			t.Errorf("monthNames[%d] = %q, want %q", i, monthNames[i], want)
		}
	}
}

func TestContractTypes(t *testing.T) {
	// Mobilfunk first, then Kabel: the same order every run.
	want := []string{"Mobilfunk", "Kabel"}
	if len(contractTypes) != len(want) {
		t.Fatalf("contractTypes has %d entries, want %d", len(contractTypes), len(want))
	}
	for i, w := range want {
		if contractTypes[i] != w {
			t.Errorf("contractTypes[%d] = %v, want %v", i, contractTypes[i], w)
		}
	}
}

func TestLoginOutcome(t *testing.T) {
	const login = "https://www.vodafone.de/meinvodafone/account/login"
	// As MeinVodafone answered a wrong password (14.11.2026).
	wrong := "Login - MeinVodafone Dein persönliches Serviceportal. Fehlermeldung. Das hat leider nicht geklappt. " +
		"Prüf bitte Deine Daten. Dein Benutzername oder Passwort sind nicht korrekt. Versuch es bitte nochmal. Benutzername* Passwort*"
	if err := loginOutcome(login, wrong); err == nil || err == errStillOnLogin || !strings.Contains(err.Error(), "wrong username or password") {
		t.Errorf("wrong password: %v", err)
	}
	locked := "Fehlermeldung. Dein Zugang ist vorübergehend gesperrt. Zu viele Versuche."
	if err := loginOutcome(login, locked); err == nil || !strings.Contains(err.Error(), "login blocked") {
		t.Errorf("locked: %v", err)
	}
	if err := loginOutcome(login, "Benutzername* Passwort* Eingeloggt bleiben Anmelden"); err != errStillOnLogin {
		t.Errorf("no answer yet: %v, want errStillOnLogin", err)
	}
	// Its security code, on a page of its own (14.11.2026): not logged in, whatever the address.
	code := "Login - Sicherheitscode Sicherheitscode eingeben Zum Schutz Deiner Benutzerdaten benötigen wir für den Login die Eingabe des unten gezeigten Sicherheitscodes. Sicherheitscode* Weiter"
	for _, url := range []string{login, "https://www.vodafone.de/cprx/captcha"} {
		if err := loginOutcome(url, code); err != errCaptcha {
			t.Errorf("security code at %s: %v, want errCaptcha", url, err)
		}
	}
	if err := loginOutcome("https://www.vodafone.de/cprx/captcha", "still loading"); err != errCaptcha {
		t.Errorf("security code page by its address alone: %v, want errCaptcha", err)
	}
	if err := loginOutcome("https://www.vodafone.de/meinvodafone/services/", "Meine Verträge"); err != nil {
		t.Errorf("logged in: %v", err)
	}
}

func TestMonthsAndMonthNamesConsistency(t *testing.T) {
	for i := 1; i < len(monthNames); i++ {
		name := monthNames[i]
		num, ok := months[name]
		if !ok {
			t.Errorf("monthNames[%d] = %q has no entry in months map", i, name)
			continue
		}
		expected := fmt.Sprintf("%02d", i)
		if num != expected {
			t.Errorf("months[%q] = %q, want %q (index %d)", name, num, expected, i)
		}
	}
}
