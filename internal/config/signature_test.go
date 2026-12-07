package config

import "testing"

// sevDesk's signature by default, every line there with all set.
func TestSignatureDefault(t *testing.T) {
	co := CompanyConfig{Name: "Muster Consulting GmbH", Street: "Musterweg 1", Zip: "70173", City: "Stuttgart",
		Contact: "Max Mustermann", Phone: "+49 711 1234567", MailPhone: "+49 711 7654321", Mobile: "+49 170 1234567",
		Email: "max@example.com", Register: "Amtsgericht Stuttgart, HRB 123456", VATID: "DE123456789", Managers: "Max Mustermann"}
	want := `—
Gruß / Kind regards
Max Mustermann

Telefon: +49 711 7654321
Mobil: +49 170 1234567
E-Mail: max@example.com

Anschrift:
Muster Consulting GmbH
Musterweg 1, 70173 Stuttgart

Registergericht: Amtsgericht Stuttgart, HRB 123456
USt-IdNr.: DE123456789
Geschäftsführer: Max Mustermann`
	if got := co.Signature(); got != want {
		t.Errorf("\n%s\nwant\n%s", got, want)
	}
}

// What is not set goes: its line, its paragraph with the heading, a dangling comma.
func TestSignatureGaps(t *testing.T) {
	co := CompanyConfig{Name: "Muster GmbH", Street: "Musterweg 1", City: "Stuttgart"}
	want := "—\nGruß / Kind regards\nMuster GmbH\n\nAnschrift:\nMuster GmbH\nMusterweg 1, Stuttgart"
	if got := co.Signature(); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := (CompanyConfig{}).Signature(); got != "—\nGruß / Kind regards" {
		t.Errorf("bare: %q", got)
	}
}

// One's own: placeholders filled, [brackets] dropped with an empty one, unknown ones kept.
func TestSignatureOwn(t *testing.T) {
	co := CompanyConfig{Name: "Muster GmbH", Contact: "Erika Muster", Phone: "+49 1", Web: "https://example.com",
		SignatureText: "Viele Grüße\n{Ansprechpartner}\n\n{Firma}[ · {Web}][ · Mobil {Mobil}]\nTel. {Telefon}\n{Gruß}"}
	want := "Viele Grüße\nErika Muster\n\nMuster GmbH · https://example.com\nTel. +49 1\n{Gruß}"
	if got := co.Signature(); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
