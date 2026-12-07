package config

import (
	"regexp"
	"strings"
)

// DefaultSignature is the mails' signature when none is set: sevDesk's, as the customers know it.
const DefaultSignature = `—
Gruß / Kind regards
{Ansprechpartner}

Telefon: {Telefon}
Mobil: {Mobil}
E-Mail: {E-Mail}

Anschrift:
{Firma}
{Straße}, {PLZ} {Ort}

Registergericht: {Registergericht}
USt-IdNr.: {USt-IdNr}
Geschäftsführer: {Geschäftsführer}`

// signaturePlaceholder is one of the signature's placeholders: letters, umlauts and hyphens.
var signaturePlaceholder = regexp.MustCompile(`\{[^{}\s]+\}`)

// signatureOptional is a part in [brackets]: left out if a placeholder in it is empty.
var signatureOptional = regexp.MustCompile(`\[([^\[\]]*)\]`)

// Signature is the mails' signature — the invoice mail's {Signatur}, the tax adviser's — from
// Settings › Company: the one set there, else sevDesk's, its placeholders filled from the
// company's fields. A line whose placeholders are all empty goes; a paragraph too, its headings
// with it — "Anschrift:" without an address —; and a part in [brackets] with an empty
// placeholder in it.
func (co CompanyConfig) Signature() string {
	tpl := co.SignatureText
	if strings.TrimSpace(tpl) == "" {
		tpl = DefaultSignature
	}
	trim := strings.TrimSpace
	values := map[string]string{
		"{Ansprechpartner}": firstSet(co.Contact, co.Name),
		"{Firma}":           trim(co.Name),
		"{Telefon}":         firstSet(co.MailPhone, co.Phone),
		"{Mobil}":           trim(co.Mobile),
		"{E-Mail}":          trim(co.Email),
		"{Web}":             trim(co.Web),
		"{Straße}":          trim(co.Street),
		"{PLZ}":             trim(co.Zip),
		"{Ort}":             trim(co.City),
		"{Registergericht}": trim(co.Register),
		"{USt-IdNr}":        trim(co.VATID),
		"{Steuernummer}":    trim(co.TaxNo),
		"{Geschäftsführer}": trim(co.Managers),
		"{Bank}":            trim(co.BankName),
		"{IBAN}":            trim(co.IBAN),
		"{BIC}":             trim(co.BIC),
	}
	// empty says a text has placeholders, every one of them empty; unknown ones stay as typed.
	empty := func(s string) bool {
		found := signaturePlaceholder.FindAllString(s, -1)
		for _, p := range found {
			if v, known := values[p]; !known || v != "" {
				return false
			}
		}
		return len(found) > 0
	}
	fill := func(s string) string {
		return signaturePlaceholder.ReplaceAllStringFunc(s, func(p string) string {
			if v, known := values[p]; known {
				return v
			}
			return p
		})
	}
	tpl = strings.ReplaceAll(tpl, "\r\n", "\n")
	var paragraphs []string
	for _, para := range strings.Split(tpl, "\n\n") {
		if empty(para) && onlyHeadings(para) {
			continue
		}
		var lines []string
		for _, line := range strings.Split(para, "\n") {
			line = signatureOptional.ReplaceAllStringFunc(line, func(part string) string {
				part = part[1 : len(part)-1]
				for _, p := range signaturePlaceholder.FindAllString(part, -1) {
					if v, known := values[p]; known && v == "" {
						return ""
					}
				}
				return part
			})
			if empty(line) {
				continue
			}
			filled := strings.TrimRight(fill(line), " ")
			if signaturePlaceholder.MatchString(line) {
				// "{Straße}, {PLZ} {Ort}" with one of them empty: no comma left hanging, no
				// double space.
				filled = strings.Trim(strings.Join(strings.Fields(filled), " "), " ,")
			}
			lines = append(lines, filled)
		}
		if len(lines) > 0 {
			paragraphs = append(paragraphs, strings.Join(lines, "\n"))
		}
	}
	return strings.Join(paragraphs, "\n\n")
}

// onlyHeadings says a paragraph's lines without placeholders are headings — "Anschrift:" —,
// none of its own text: with its placeholders all empty, it has nothing to say.
func onlyHeadings(para string) bool {
	for _, line := range strings.Split(para, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !signaturePlaceholder.MatchString(line) && !strings.HasSuffix(line, ":") {
			return false
		}
	}
	return true
}

// firstSet is the first of the values that is set, trimmed.
func firstSet(s ...string) string {
	for _, v := range s {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
