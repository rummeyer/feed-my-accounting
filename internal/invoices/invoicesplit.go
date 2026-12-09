package invoices

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// workLogHead is the first line of a work log's first page, as harvest-invoice makes it:
// "Zeitnachweis 11/2026", its month and year.
var workLogHead = regexp.MustCompile(`^Zeitnachweis\s+(\d{1,2})/(\d{4})`)

// splitWorkLog takes apart an invoice sevDesk sends with its work log behind it in one PDF —
// the work log attached to the draft, as harvest-invoice does, since 0203 (30.11.2026): the
// invoice's pages, still an e-invoice with its xrechnung.xml and its metadata, and the work
// log's, from the page that begins "Zeitnachweis 11/2026", with its month, "11_2026". ok false:
// no such page after the first, or a PDF not taken apart — the PDF is then the invoice as it is.
func splitWorkLog(data []byte) (invoice, workLog []byte, month string, ok bool) {
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, "", false
	}
	at := 0
	for i := 2; i <= r.NumPage() && at == 0; i++ {
		text, err := r.Page(i).GetPlainText(nil)
		if err != nil {
			continue
		}
		if m := workLogHead.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
			at, month = i, fmt.Sprintf("%02s_%s", m[1], m[2])
		}
	}
	if at == 0 {
		return nil, nil, "", false
	}
	if invoice, err = firstPages(data, at-1); err != nil {
		return nil, nil, "", false
	}
	if workLog, err = pagesFrom(data, at); err != nil {
		return nil, nil, "", false
	}
	return invoice, workLog, month, true
}

// workLogMonth is the month of a PDF that is a work log by its content — its first page begins
// "Zeitnachweis 11/2026" — whatever its name: "11_2026". ok false for any other.
func workLogMonth(data []byte) (month string, ok bool) {
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || r.NumPage() < 1 {
		return "", false
	}
	text, err := r.Page(1).GetPlainText(nil)
	if err != nil {
		return "", false
	}
	if m := workLogHead.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		return fmt.Sprintf("%02s_%s", m[1], m[2]), true
	}
	return "", false
}

// readPDF reads a PDF for pdfcpu, leniently: sevDesk's are not always to the letter.
func readPDF(data []byte) (*model.Context, error) {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	return api.ReadAndValidate(context.Background(), bytes.NewReader(data), conf)
}

// firstPages is the PDF with its first n pages only, and all else it has kept — attachments, an
// e-invoice's xrechnung.xml, its metadata: the pages cut from its page tree, the document left
// as it is. pdfcpu's own page removal makes a new document of the pages, without those.
func firstPages(data []byte, n int) ([]byte, error) {
	ctx, err := readPDF(data)
	if err != nil {
		return nil, err
	}
	rootRef, err := ctx.Pages()
	if err != nil {
		return nil, err
	}
	root, err := ctx.DereferenceDict(*rootRef)
	if err != nil {
		return nil, err
	}
	kids, err := ctx.DereferenceArray(root["Kids"])
	if err != nil {
		return nil, err
	}
	// A flat page tree, as sevDesk's is: pages inheriting from a node between would lose it.
	if len(kids) < n {
		return nil, errors.New("fewer pages than to keep")
	}
	for _, kid := range kids[:n] {
		d, err := ctx.DereferenceDict(kid)
		if err != nil {
			return nil, err
		}
		if t := d.NameEntry("Type"); t == nil || *t != "Page" {
			return nil, errors.New("a page tree of more than one level")
		}
	}
	ctx.PreserveInfoDict = true // sevDesk's producer and dates, as its XMP metadata has them too
	root["Kids"] = append(types.Array{}, kids[:n]...)
	root["Count"] = types.Integer(n)
	var out bytes.Buffer
	if err := api.WriteContext(context.Background(), ctx, &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// pagesFrom is a new PDF of the pages from the nth on: the work log, which has no more to keep.
func pagesFrom(data []byte, n int) ([]byte, error) {
	ctx, err := readPDF(data)
	if err != nil {
		return nil, err
	}
	var nrs []int
	for i := n; i <= ctx.PageCount; i++ {
		nrs = append(nrs, i)
	}
	dest, err := pdfcpu.ExtractPages(context.Background(), ctx, nrs, false)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := api.WriteContext(context.Background(), dest, &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
