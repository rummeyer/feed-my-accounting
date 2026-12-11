package invoices

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"

	"feed-my-accounting/internal/harvest"
)

// The work log as it is written now — its fonts embedded — still found behind an invoice of
// sevDesk's by its head, and its pages taken.
func TestSplitFindsTheEmbeddedWorkLog(t *testing.T) {
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	entries := []harvest.Entry{{Date: from.AddDate(0, 0, 2), Client: "Acme GmbH", Project: "Beratung", Task: "Architektur", Person: "Max Mustermann", Notes: "Prüfung, Größe €", Hours: 8, Billable: true}}
	wl, err := harvest.WorkLog("Muster Consulting GmbH", "", from, from.AddDate(0, 1, -1), entries, nil)
	if err != nil {
		t.Fatal(err)
	}
	var both bytes.Buffer
	if err := api.MergeRaw(context.Background(), []io.ReadSeeker{bytes.NewReader(combinedPDF(t, "Rechnung 0203")), bytes.NewReader(wl)}, &both, false, nil); err != nil {
		t.Fatal(err)
	}
	r, err := pdf.NewReader(bytes.NewReader(both.Bytes()), int64(both.Len()))
	if err != nil {
		t.Fatal(err)
	}
	text, err := r.Page(2).GetPlainText(nil)
	if m := workLogHead.FindStringSubmatch(strings.TrimSpace(text)); err != nil || m == nil || m[1] != "11" || m[2] != "2026" {
		t.Fatalf("its head not read: %q %v", text[:min(len(text), 80)], err)
	}
	if rest, err := pagesFrom(both.Bytes(), 2); err != nil || len(rest) == 0 {
		t.Fatalf("its pages: %v", err)
	}
}
