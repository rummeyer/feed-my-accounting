// Package naming is how the files made here are named — receipts, travel expenses, invoices, work
// logs — by templates set on the page, and how a name is read back: its month, its number. The
// storage's folders, the number scan for the next invoice, the check for receipts filed by hand
// and Paperless read the names; so each template keeps the month and the year in it, and a name
// of the former fixed scheme is still read as one.
package naming

import (
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Templates are the four kinds' names, without .pdf. Empty: the default.
type Templates struct {
	Receipt string `yaml:"receipt,omitempty"` // Belege: {MM} {YYYY} {Quelle} {Nr}
	Travel  string `yaml:"travel,omitempty"`  // Reisekosten: {MM} {YYYY} {Art}
	Invoice string `yaml:"invoice,omitempty"` // Kundenrechnung: {MM} {YYYY} {Nr}
	WorkLog string `yaml:"workLog,omitempty"` // Zeitnachweis: {MM} {YYYY} {Nr}
}

// The defaults: the names as they always were.
const (
	DefaultReceipt = "{MM}_{YYYY}_Rechnung_{Quelle}_{Nr}"
	DefaultTravel  = "{MM}_{YYYY}_Reisekosten_{Art}"
	DefaultInvoice = "{MM}_{YYYY}_Rechnung_{Nr}"
	DefaultWorkLog = "{MM}_{YYYY}_Rechnung_{Nr}_Zeitnachweis"

	// formerWorkLog is the work log's name before 1.39: still read.
	formerWorkLog = "{MM}_{YYYY}_Rechnung_{Nr}_WorkLog"
)

// Defaults are the default templates.
var Defaults = Templates{DefaultReceipt, DefaultTravel, DefaultInvoice, DefaultWorkLog}

// WithDefaults is t with each empty template its default.
func (t Templates) WithDefaults() Templates {
	or := func(s, d string) string {
		if strings.TrimSpace(s) == "" {
			return d
		}
		return strings.TrimSpace(s)
	}
	return Templates{or(t.Receipt, DefaultReceipt), or(t.Travel, DefaultTravel), or(t.Invoice, DefaultInvoice), or(t.WorkLog, DefaultWorkLog)}
}

var placeholder = regexp.MustCompile(`\{[A-Za-z]+\}`)

// allowed are the characters a name may have besides its placeholders: none a folder or a
// command line would take for something else.
var allowed = regexp.MustCompile(`^[A-Za-z0-9ÄÖÜäöüß_.\- ]*$`)

// Check says what is wrong with the templates, if anything: each with month and year, each kind
// with what tells its files apart, the invoice and the work log not alike.
func (t Templates) Check() error {
	t = t.WithDefaults()
	var errs []error
	kind := func(name, tpl string, need []string) {
		for _, p := range need {
			if !strings.Contains(tpl, p) {
				errs = append(errs, fmt.Errorf("%s: %s fehlt", name, p))
			}
		}
		for _, p := range placeholder.FindAllString(tpl, -1) {
			if !slices.Contains(need, p) {
				errs = append(errs, fmt.Errorf("%s: %s gibt es hier nicht", name, p))
			}
		}
		if !allowed.MatchString(placeholder.ReplaceAllString(tpl, "")) {
			errs = append(errs, fmt.Errorf("%s: nur Buchstaben, Ziffern, _ - . und Leerzeichen", name))
		}
		if strings.HasSuffix(strings.ToLower(tpl), ".pdf") {
			errs = append(errs, fmt.Errorf("%s: ohne .pdf", name))
		}
	}
	kind("Belege", t.Receipt, []string{"{MM}", "{YYYY}", "{Quelle}", "{Nr}"})
	kind("Reisekosten", t.Travel, []string{"{MM}", "{YYYY}", "{Art}"})
	kind("Kundenrechnung", t.Invoice, []string{"{MM}", "{YYYY}", "{Nr}"})
	kind("Zeitnachweis", t.WorkLog, []string{"{MM}", "{YYYY}", "{Nr}"})
	if t.Invoice == t.WorkLog {
		errs = append(errs, errors.New("Kundenrechnung und Zeitnachweis brauchen verschiedene Namen"))
	}
	return errors.Join(errs...)
}

// The templates in use: set from the configuration each time it is read.
var (
	mu      sync.RWMutex
	current = compile(Defaults)
	// rejected are the templates last refused: told once, not on each request.
	rejected Templates
)

// Use makes t the templates in use — those that do not pass Check, the defaults instead, and
// said in the log. The same as in use already — as on each request — nothing to do.
func Use(t Templates) {
	t = t.WithDefaults()
	mu.RLock()
	same := current.t == t || rejected == t
	mu.RUnlock()
	if same {
		return
	}
	bad := t
	if err := t.Check(); err != nil {
		log.Printf("WARNING: file names: %v — the defaults used", err)
		t = Defaults
	} else {
		bad = Templates{}
	}
	c := compile(t)
	mu.Lock()
	current, rejected = c, bad
	mu.Unlock()
}

func now() *compiled {
	mu.RLock()
	defer mu.RUnlock()
	return current
}

// compiled are the templates in use with their patterns, and the defaults' beside them: a name
// made before the templates changed is still read.
type compiled struct {
	t                                 Templates
	receipt, travel, invoice, workLog []*pattern
}

func compile(t Templates) *compiled {
	both := func(tpl, def string, nr string) []*pattern {
		ps := []*pattern{newPattern(tpl, nr)}
		if tpl != def {
			ps = append(ps, newPattern(def, nr))
		}
		return ps
	}
	return &compiled{t: t,
		receipt: both(t.Receipt, DefaultReceipt, `[A-Za-z0-9-]+`),
		travel:  both(t.Travel, DefaultTravel, ``),
		invoice: both(t.Invoice, DefaultInvoice, `\d+`),
		workLog: append(both(t.WorkLog, DefaultWorkLog, `[A-Za-z0-9-]*\d[A-Za-z0-9-]*`), newPattern(formerWorkLog, `[A-Za-z0-9-]*\d[A-Za-z0-9-]*`)),
	}
}

// pattern is a template as a regular expression over a whole name with .pdf, each placeholder a
// named group; and for a glob, the template with its other placeholders as *.
type pattern struct {
	tpl string
	re  *regexp.Regexp
}

func newPattern(tpl, nr string) *pattern {
	var b strings.Builder
	b.WriteString("^")
	last := 0
	for _, loc := range placeholder.FindAllStringIndex(tpl, -1) {
		b.WriteString(regexp.QuoteMeta(tpl[last:loc[0]]))
		switch tpl[loc[0]:loc[1]] {
		case "{MM}":
			b.WriteString(`(?P<MM>\d{2})`)
		case "{YYYY}":
			b.WriteString(`(?P<YYYY>\d{4})`)
		case "{Nr}":
			b.WriteString(`(?P<Nr>` + nr + `)`)
		case "{Quelle}":
			b.WriteString(`(?P<Quelle>.+?)`)
		case "{Art}":
			b.WriteString(`(?P<Art>.+?)`)
		}
		last = loc[1]
	}
	b.WriteString(regexp.QuoteMeta(tpl[last:]))
	b.WriteString(`(?:_\d+)?\.pdf$`) // a second of the same name: _2
	return &pattern{tpl: tpl, re: regexp.MustCompile(b.String())}
}

// match is the name's parts by placeholder, if it is one of the pattern's.
func (p *pattern) match(name string) (map[string]string, bool) {
	m := p.re.FindStringSubmatch(name)
	if m == nil {
		return nil, false
	}
	parts := map[string]string{}
	for i, n := range p.re.SubexpNames() {
		if n != "" {
			parts[n] = m[i]
		}
	}
	return parts, true
}

// emptied is a placeholder left empty, with the separator before it.
var emptied = regexp.MustCompile(`[_\- .]?\x00`)

// render fills a template: an empty value goes with the separator before it, so that no "__"
// is left — the work log without its invoice's number, say.
func render(tpl string, values map[string]string) string {
	out := placeholder.ReplaceAllStringFunc(tpl, func(p string) string {
		if v, ok := values[p]; ok && v != "" {
			return v
		}
		return "\x00"
	})
	out = emptied.ReplaceAllString(out, "")
	return strings.Trim(out, "_- .") + ".pdf"
}

func month(mm, yyyy int) map[string]string {
	return map[string]string{"{MM}": fmt.Sprintf("%02d", mm), "{YYYY}": fmt.Sprintf("%04d", yyyy)}
}

// Receipt is a receipt's name: of its month, from source, told apart by nr — Apple's order, a
// day 17112026, Vodafone's contract.
func Receipt(mm, yyyy int, source, nr string) string {
	v := month(mm, yyyy)
	v["{Quelle}"], v["{Nr}"] = source, nr
	return render(now().t.Receipt, v)
}

// Travel is a travel expense document's name: of its month, of its kind.
func Travel(mm, yyyy int, kind string) string {
	v := month(mm, yyyy)
	v["{Art}"] = kind
	return render(now().t.Travel, v)
}

// Invoice is a customer invoice's name: of its service's month, by its number.
func Invoice(mm, yyyy int, number string) string {
	v := month(mm, yyyy)
	v["{Nr}"] = number
	return render(now().t.Invoice, v)
}

// WorkLog is a work log's name: of its month, by the number of the invoice it goes with — none
// yet, without.
func WorkLog(mm, yyyy int, number string) string {
	v := month(mm, yyyy)
	v["{Nr}"] = number
	return render(now().t.WorkLog, v)
}

// legacyMonth is the month as names began before the templates: 11_2026_….
var legacyMonth = regexp.MustCompile(`^(\d{2})_(\d{4})_`)

// Month is the month a name says, "11" and "2026", by any template in use or of the former
// scheme; ok false if it says none.
func Month(name string) (mm, yyyy string, ok bool) {
	c := now()
	for _, ps := range [][]*pattern{c.invoice, c.workLog, c.travel, c.receipt} {
		for _, p := range ps {
			if parts, ok := p.match(name); ok {
				return parts["MM"], parts["YYYY"], true
			}
		}
	}
	if m := legacyMonth.FindStringSubmatch(name); m != nil {
		return m[1], m[2], true
	}
	return "", "", false
}

// InvoiceNumber is the number of a customer invoice's name — not its work log's; ok false if the
// name is none.
func InvoiceNumber(name string) (number string, ok bool) {
	for _, p := range now().invoice {
		if parts, ok := p.match(name); ok {
			return parts["Nr"], true
		}
	}
	return "", false
}

// WorkLogNumber is the number of the invoice a work log's name goes with; ok false if the name
// is no work log's, or one without its number.
func WorkLogNumber(name string) (number string, ok bool) {
	for _, p := range now().workLog {
		if parts, ok := p.match(name); ok && parts["Nr"] != "" {
			return parts["Nr"], true
		}
	}
	return "", false
}

// IsNumbered says whether a name is a customer invoice's or its work log's, by its number.
func IsNumbered(name string) bool {
	if _, ok := InvoiceNumber(name); ok {
		return true
	}
	_, ok := WorkLogNumber(name)
	return ok
}

// ReceiptParts are a receipt's source and number by its name, if it is one.
func ReceiptParts(name string) (source, nr string, ok bool) {
	for _, p := range now().receipt {
		if parts, ok := p.match(name); ok {
			return parts["Quelle"], parts["Nr"], true
		}
	}
	return "", "", false
}

// MonthGlobs are rclone --include patterns for a month's receipts and travel expenses in a
// folder: each template up to its first placeholder other than the month's, then anything — and
// the former names' 11_2026_*, a file filed there by hand named as the month only.
func MonthGlobs(mm, yyyy int) []string {
	c := now()
	globs := []string{fmt.Sprintf("%02d_%04d_*", mm, yyyy)}
	esc := strings.NewReplacer("*", "\\*", "?", "\\?", "[", "\\[", "]", "\\]", "{", "\\{", "}", "\\}")
	for _, ps := range [][]*pattern{c.receipt, c.travel} {
		for _, p := range ps {
			var b strings.Builder
			last := 0
			for _, loc := range placeholder.FindAllStringIndex(p.tpl, -1) {
				b.WriteString(esc.Replace(p.tpl[last:loc[0]]))
				ph := p.tpl[loc[0]:loc[1]]
				if ph != "{MM}" && ph != "{YYYY}" {
					break
				}
				if ph == "{MM}" {
					fmt.Fprintf(&b, "%02d", mm)
				} else {
					fmt.Fprintf(&b, "%04d", yyyy)
				}
				last = loc[1]
			}
			g := b.String() + "*"
			if !slices.Contains(globs, g) {
				globs = append(globs, g)
			}
		}
	}
	return globs
}
