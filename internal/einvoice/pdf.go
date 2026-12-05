package einvoice

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
)

// The invoice as people read it, in the look of the invoices sevDesk made: the logo top right,
// the sender's line above the address, the facts on the right, the position in a table, the sums
// beneath, the terms, and the company in four columns at the foot. Open Sans, embedded — as PDF/A
// wants every font.

//go:embed fonts/OpenSans-Regular.ttf
var fontRegular []byte

//go:embed fonts/OpenSans-Bold.ttf
var fontBold []byte

// Logo is the company's logo for the top right: PNG or JPEG.
type Logo struct {
	Data []byte
	Type string // "PNG" or "JPG"
}

// unitNames are the units as the invoice says them.
var unitNames = map[string]string{"HUR": "Std", "DAY": "Tage", "C62": "Stk", "MON": "Monate"}

const (
	left   = 21.0  // mm, the text's left edge
	right  = 191.0 // its right edge
	grey   = 236   // the table's header and the gross sum
	light  = 240   // the net sum's band
	muted  = 70    // grey text: the sender's line, the footer
	draftW = "ENTWURF"
)

// Render is the invoice as PDF — a draft, without a number yet, says so across the page. Not yet
// PDF/A: Hybrid makes it that, with the XRechnung inside.
func Render(inv Invoice, logo *Logo, at time.Time) ([]byte, error) {
	f := fpdf.New("P", "mm", "A4", "")
	f.SetAutoPageBreak(true, 40)
	f.SetMargins(left, 15, 210-right)
	f.AddUTF8FontFromBytes("OpenSans", "", fontRegular)
	f.AddUTF8FontFromBytes("OpenSans", "B", fontBold)
	f.SetCreationDate(at)
	f.SetModificationDate(at)
	title := inv.Title
	if title == "" {
		title = "Rechnung " + inv.Number
	}
	f.SetTitle(title, true)
	f.SetAuthor(inv.Seller.Name, true)
	f.SetCreator("feed-my-accounting", true)
	f.SetProducer(Producer, true)
	f.SetFooterFunc(func() { footer(f, inv.Seller, inv.Bank) })
	f.AddPage()

	draft := inv.Number == ""
	number := inv.Number
	if draft {
		number = draftW
		f.SetTextColor(225, 225, 225)
		f.SetFont("OpenSans", "B", 72)
		f.TransformBegin()
		f.TransformRotate(35, 105, 160)
		f.Text(40, 170, draftW)
		f.TransformEnd()
		f.SetTextColor(0, 0, 0)
	}

	if logo != nil && len(logo.Data) > 0 {
		opt := fpdf.ImageOptions{ImageType: logo.Type, ReadDpi: false}
		f.RegisterImageOptionsReader("logo", opt, bytes.NewReader(logo.Data))
		if info := f.GetImageInfo("logo"); info != nil {
			// As on sevDesk's, measured there: 41.7 mm across, from 141.5 mm, 11.1 mm from the top.
			w := 41.7
			h := w * info.Height() / info.Width()
			if h > 32 {
				h, w = 32, 32*info.Width()/info.Height()
			}
			f.ImageOptions("logo", 141.5, 11.1, w, h, false, opt, 0, "")
		}
	}

	// Every line set on its baseline, where sevDesk's invoices have it (in mm from the top), in
	// their sizes.
	text := func(x, y float64, style string, size float64, s string) {
		f.SetFont("OpenSans", style, size)
		f.Text(x, y, s)
	}
	textR := func(xr, y float64, style string, size float64, s string) {
		f.SetFont("OpenSans", style, size)
		f.Text(xr-f.GetStringWidth(s), y, s)
	}
	const body, small, tiny = 9.0, 7.0, 6.0

	s, b := inv.Seller, inv.Buyer
	// The sender's line, above the window of the envelope.
	f.SetTextColor(muted, muted, muted)
	text(21, 50.3, "", tiny, strings.Join(nonEmpty(s.Name, s.Street, strings.TrimSpace(s.Zip+" "+s.City)), "  -  "))
	f.SetTextColor(0, 0, 0)

	// The address.
	for i, line := range nonEmpty(b.Name, b.Street, strings.TrimSpace(b.Zip+" "+b.City), countryName(b.CountryOr())) {
		text(21, 63.2+float64(i)*3.8, "", body, line)
	}

	// The facts, on the right.
	const fx, fr = 128.0, 192.2
	text(fx, 57.3, "", 11, "Rechnungs-Nr.")
	textR(fr, 57.3, "", 11, number)
	fact := func(y float64, k, v string) {
		if v == "" {
			return
		}
		text(fx, y, "", small, k)
		textR(fr, y, "", small, v)
	}
	fact(61.3, "Rechnungsdatum", inv.Issued.Format("02.01.2006"))
	ref := inv.BuyerRef
	if ref == "" {
		ref = inv.OrderRef
	}
	fact(65.1, "Referenz", ref)
	fact(68.9, "Leistungszeitraum", inv.PeriodFrom.Format("02.01.2006")+" - "+inv.PeriodTo.Format("02.01.2006"))
	fact(75.6, "Ihre USt-Id.", compact(b.VATID))
	fact(79.4, "Ihr Ansprechpartner", s.Contact)

	// The title.
	text(22.1, 97.3, "B", 12, "Rechnungs Nr. "+number)

	// The table: the head on its grey band, the positions; the amounts' right edges at 135, 162
	// and 190 mm.
	const band0, band1 = 22.2, 191.0
	const qtyR, priceR, totalR = 135.0, 162.0, 190.0
	f.SetFillColor(grey, grey, grey)
	f.Rect(band0, 106.4, band1-band0, 6, "F")
	text(23.1, 110.8, "B", body, "Pos.")
	text(33.1, 110.8, "B", body, "Beschreibung")
	textR(qtyR, 110.8, "B", body, "Menge")
	textR(priceR, 110.8, "B", body, "Einzelpreis")
	textR(totalR, 110.8, "B", body, "Gesamtpreis")
	y := 116.8
	for i, l := range inv.Lines {
		text(23.1, y, "", body, fmt.Sprintf("%d.", i+1))
		text(33.1, y, "B", body, l.Name)
		unit := unitNames[l.Unit]
		if unit == "" {
			unit = l.Unit
		}
		textR(qtyR, y, "", body, German(l.Quantity, 2)+" "+unit)
		textR(priceR, y, "", body, Euro(l.Price))
		textR(totalR, y, "", body, Euro(l.Total()))
		y += 5.6
		for _, d := range strings.Split(l.Description, "\n") {
			if strings.TrimSpace(d) == "" {
				continue
			}
			text(33.1, y, "", body, d)
			y += 5
		}
		y += 1
	}
	// A hairline beneath the positions, then the sums: net on a light band, the tax, the gross
	// on the grey one.
	line := y - 3.2
	f.SetDrawColor(grey, grey, grey)
	f.SetLineWidth(0.3)
	f.Line(band0, line, band1, line)
	f.SetFillColor(light, light, light)
	f.Rect(band0, line+1.4, band1-band0, 5.1, "F")
	f.SetFillColor(grey, grey, grey)
	f.Rect(band0, line+12.9, band1-band0, 5.8, "F")
	sy := line + 5.2
	text(33.1, sy, "", body, "Gesamtbetrag netto")
	textR(totalR, sy, "", body, Euro(inv.Net()))
	text(33.1, sy+6, "", body, fmt.Sprintf("zzgl. Umsatzsteuer %d%%", inv.VATPercent))
	textR(totalR, sy+6, "", body, Euro(inv.VAT()))
	text(33.1, sy+12, "B", body, "Gesamtbetrag brutto")
	textR(totalR, sy+12, "B", body, Euro(inv.Gross()))

	// The terms and the rest: each its paragraph, wrapped at the text's width.
	f.SetFont("OpenSans", "", body)
	ty := sy + 24.9
	for _, t := range inv.Texts {
		for _, part := range f.SplitText(t, band1-22.1) {
			text(22.1, ty, "", body, part)
			ty += 3.8
		}
		ty += 3.2
	}

	var out bytes.Buffer
	if err := f.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// footer is the company at the foot of the page, in four columns: address, how reached, the
// register and the tax numbers, the bank.
func footer(f *fpdf.Fpdf, s Party, bank Bank) {
	court, reg := splitRegister(s.Register)
	columns := [][]string{
		nonEmpty(s.Name, s.Street, strings.TrimSpace(s.Zip+" "+s.City), countryName(s.CountryOr())),
		nonEmpty(prefix("Tel. ", s.Phone), prefix("E-Mail ", s.Email), prefix("Web ", s.Web)),
		nonEmpty(court, prefix("HR-Nr. ", reg), prefix("USt.-ID ", compact(s.VATID)), prefix("Steuer-Nr. ", s.TaxNo), prefix("Geschäftsführung ", s.Managers)),
		nonEmpty(prefix("Bank ", bank.Name), prefix("IBAN ", spaced(bank.IBAN)), prefix("BIC ", compact(bank.BIC))),
	}
	f.SetFont("OpenSans", "", 7)
	f.SetTextColor(muted, muted, muted)
	// As on sevDesk's: the address a little closer, the others 4 mm a line; a line too long
	// for its column wrapped.
	for i, col := range columns {
		x, y, step := 20+float64(i)*43, 268.7, 4.05
		if i == 0 {
			y, step = 268.4, 3.55
		}
		for _, line := range col {
			width := 42.0
			if i == 3 {
				width = 48 // the bank's: an IBAN on one line
			}
			for _, part := range f.SplitText(line, width) {
				f.Text(x, y, part)
				y += step
			}
		}
	}
	f.SetTextColor(0, 0, 0)
}

// splitRegister is "Amtsgericht Stuttgart, HRB 744506" as the court and the number.
func splitRegister(r string) (court, number string) {
	court, number, ok := strings.Cut(r, ",")
	if !ok {
		return strings.TrimSpace(r), ""
	}
	return strings.TrimSpace(court), strings.TrimSpace(number)
}

func prefix(p, v string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return p + strings.TrimSpace(v)
}

func nonEmpty(in ...string) []string {
	var out []string
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// spaced is an IBAN in groups of four, as people read it.
func spaced(iban string) string {
	c := compact(iban)
	var parts []string
	for len(c) > 4 {
		parts = append(parts, c[:4])
		c = c[4:]
	}
	return strings.Join(append(parts, c), " ")
}

var countries = map[string]string{"DE": "Deutschland", "AT": "Österreich", "CH": "Schweiz", "NL": "Niederlande", "FR": "Frankreich", "US": "USA"}

func countryName(code string) string {
	if n, ok := countries[code]; ok {
		return n
	}
	return code
}
