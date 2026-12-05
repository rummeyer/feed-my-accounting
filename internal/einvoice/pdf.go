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
	light  = 245   // the net sum's band
	muted  = 90    // grey text: the sender's line, the footer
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
			w := 42.0
			h := w * info.Height() / info.Width()
			if h > 30 {
				h, w = 30, 30*info.Width()/info.Height()
			}
			f.ImageOptions("logo", right-w, 10, w, h, false, opt, 0, "")
		}
	}

	s, b := inv.Seller, inv.Buyer
	// The sender's line, above the window of the envelope.
	f.SetFont("OpenSans", "", 6.5)
	f.SetTextColor(muted, muted, muted)
	f.SetXY(left, 47)
	f.CellFormat(100, 4, strings.Join(nonEmpty(s.Name, s.Street, strings.TrimSpace(s.Zip+" "+s.City)), "  -  "), "", 0, "L", false, 0, "")
	f.SetTextColor(0, 0, 0)

	// The address.
	f.SetFont("OpenSans", "", 10)
	y := 59.0
	for _, line := range nonEmpty(b.Name, b.Street, strings.TrimSpace(b.Zip+" "+b.City), countryName(b.CountryOr())) {
		f.SetXY(left, y)
		f.CellFormat(95, 4.2, line, "", 0, "L", false, 0, "")
		y += 4.2
	}

	// The facts, on the right.
	const fx, fw = 128.0, right - 128.0
	f.SetFont("OpenSans", "", 12)
	f.SetXY(fx, 52)
	f.CellFormat(fw/2, 6, "Rechnungs-Nr.", "", 0, "L", false, 0, "")
	f.CellFormat(fw/2, 6, number, "", 0, "R", false, 0, "")
	f.SetFont("OpenSans", "", 7.5)
	fact := func(y float64, k, v string) {
		if v == "" {
			return
		}
		f.SetXY(fx, y)
		f.CellFormat(fw/2, 3.8, k, "", 0, "L", false, 0, "")
		f.CellFormat(fw/2, 3.8, v, "", 0, "R", false, 0, "")
	}
	fact(58.5, "Rechnungsdatum", inv.Issued.Format("02.01.2006"))
	ref := inv.BuyerRef
	if ref == "" {
		ref = inv.OrderRef
	}
	fact(62.3, "Referenz", ref)
	fact(66.1, "Leistungszeitraum", inv.PeriodFrom.Format("02.01.2006")+" - "+inv.PeriodTo.Format("02.01.2006"))
	fact(72.5, "Ihre USt-Id.", b.VATID)
	fact(76.3, "Ihr Ansprechpartner", s.Contact)

	// The title.
	f.SetFont("OpenSans", "B", 13)
	f.SetXY(left+1, 91)
	f.CellFormat(150, 8, "Rechnungs Nr. "+number, "", 0, "L", false, 0, "")

	// The table: its head, the positions.
	cols := []struct {
		w     float64
		align string
	}{{10, "L"}, {75, "L"}, {28, "R"}, {28, "R"}, {29, "R"}}
	head := []string{"Pos.", "Beschreibung", "Menge", "Einzelpreis", "Gesamtpreis"}
	f.SetXY(left+1, 106)
	f.SetFillColor(grey, grey, grey)
	f.SetFont("OpenSans", "B", 9.5)
	for i, c := range cols {
		f.CellFormat(c.w, 6, pad(head[i], c.align), "", 0, c.align, true, 0, "")
	}
	f.SetY(113.5)
	for i, l := range inv.Lines {
		y := f.GetY()
		f.SetX(left + 1)
		f.SetFont("OpenSans", "", 9.5)
		f.CellFormat(cols[0].w, 5, pad(fmt.Sprintf("%d.", i+1), "L"), "", 0, "L", false, 0, "")
		f.SetFont("OpenSans", "B", 9.5)
		f.CellFormat(cols[1].w, 5, l.Name, "", 0, "L", false, 0, "")
		f.SetFont("OpenSans", "", 9.5)
		unit := unitNames[l.Unit]
		if unit == "" {
			unit = l.Unit
		}
		f.CellFormat(cols[2].w, 5, German(l.Quantity, 2)+" "+unit, "", 0, "R", false, 0, "")
		f.CellFormat(cols[3].w, 5, Euro(l.Price), "", 0, "R", false, 0, "")
		f.CellFormat(cols[4].w, 5, pad(Euro(l.Total()), "R"), "", 0, "R", false, 0, "")
		f.SetY(y + 6)
		for _, d := range strings.Split(l.Description, "\n") {
			if strings.TrimSpace(d) == "" {
				continue
			}
			f.SetX(left + 1 + cols[0].w)
			f.MultiCell(cols[1].w+cols[2].w, 5, d, "", "L", false)
		}
		f.SetY(f.GetY() + 2)
	}
	y = f.GetY() + 1
	f.SetDrawColor(grey, grey, grey)
	f.Line(left+1, y, right, y)

	// The sums.
	sum := func(y float64, k, v string, bold bool, fill int) {
		f.SetFillColor(fill, fill, fill)
		f.SetXY(left+1, y)
		style := ""
		if bold {
			style = "B"
		}
		f.SetFont("OpenSans", style, 9.5)
		f.CellFormat(cols[0].w, 6, "", "", 0, "L", fill < 255, 0, "")
		f.CellFormat(cols[1].w+cols[2].w+cols[3].w, 6, k, "", 0, "L", fill < 255, 0, "")
		f.CellFormat(cols[4].w, 6, pad(v, "R"), "", 0, "R", fill < 255, 0, "")
	}
	y += 1.5
	sum(y, "Gesamtbetrag netto", Euro(inv.Net()), false, light)
	sum(y+6, fmt.Sprintf("zzgl. Umsatzsteuer %d%%", inv.VATPercent), Euro(inv.VAT()), false, 255)
	sum(y+12, "Gesamtbetrag brutto", Euro(inv.Gross()), true, grey)

	// The terms and the rest.
	f.SetFont("OpenSans", "", 10)
	f.SetY(y + 25)
	for _, t := range inv.Texts {
		f.SetX(left + 1)
		f.MultiCell(right-left-1, 5, t, "", "L", false)
		f.SetY(f.GetY() + 2.5)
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
	f.SetTextColor(muted+10, muted+10, muted+10)
	widths := []float64{41, 41, 41, 47} // the bank's wider: an IBAN on one line
	for i, col := range columns {
		x := 20 + float64(i)*43
		f.SetXY(x, 264)
		for _, line := range col {
			f.SetX(x)
			f.MultiCell(widths[i], 3.6, line, "", "L", false)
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

// pad keeps a cell's text off the band's edge, as the table has it.
func pad(s, align string) string {
	if align == "R" {
		return s + "  "
	}
	return "  " + s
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
