package archive

import (
	"context"
	"errors"
	"feed-my-accounting/internal/naming"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/ledger"
)

// invoiceFile is an invoice as the storage keeps it: 11_2026_Rechnung_0203.pdf — not its work log.
var invoiceFile = regexp.MustCompile(`^(\d{2})_(\d{4})_Rechnung_(\d+)\.pdf$`)

// invoiceNumber is an invoice's number by its name in the storage: as the template in use names
// it, or as before.
func invoiceNumber(name string) (string, bool) {
	if n, ok := naming.InvoiceNumber(name); ok {
		return n, true
	}
	if m := invoiceFile.FindStringSubmatch(name); m != nil {
		return m[3], true
	}
	return "", false
}

// Invoices is what the storage says of the invoices written: the highest number, and where the
// latest of them is — a template for the next.
type Invoices struct {
	Highest string // "0203"; empty without any
	Latest  string // its path in the storage, folder and name
}

// Next is the number after the highest, as wide as it: 0203 → 0204; 1 without any.
func (iv Invoices) Next() string { return NextNumber(iv.Highest) }

// NextNumber is the number after n, zero-padded to n's width: "0203" → "0204", "" → "0001".
func NextNumber(n string) string {
	if n == "" {
		return "0001"
	}
	v, err := strconv.Atoi(n)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%0*d", len(n), v+1)
}

// ScanInvoices looks through the storage's folders for invoices of this year and the last — the
// numbers run on over the years — for the highest number written.
func ScanInvoices(ac config.ArchiveConfig, now time.Time) (Invoices, error) {
	var iv Invoices
	if !ac.Enabled || ac.Remote == "" || strings.TrimSpace(ac.InvoiceFolder) == "" {
		return iv, errors.New("keine Ablage mit Ordner für Rechnungen eingerichtet (Einstellungen › Ablage)")
	}
	best := -1
	seen := map[string]bool{}
	for _, year := range []int{now.Year(), now.Year() - 1} {
		folder := ledger.ArchiveFolder(ac.InvoiceFolder, fmt.Sprintf("01_%d_Rechnung_0.pdf", year), now)
		if seen[folder] {
			continue
		}
		seen[folder] = true
		names, err := remoteNames(ac.Remote + ":" + folder)
		if err != nil {
			return iv, err
		}
		for name := range names {
			number, ok := invoiceNumber(name)
			if !ok {
				continue
			}
			n, _ := strconv.Atoi(number)
			if n > best {
				best, iv.Highest, iv.Latest = n, number, folder+"/"+name
			}
		}
		if best >= 0 {
			break // this year's are the newest; the last year's only when there are none yet
		}
	}
	return iv, nil
}

// InvoiceTaken says whether the storage has an invoice of this number already, in any month of
// this year or the last.
func InvoiceTaken(ac config.ArchiveConfig, number string, now time.Time) (bool, error) {
	for _, year := range []int{now.Year(), now.Year() - 1} {
		folder := ledger.ArchiveFolder(ac.InvoiceFolder, fmt.Sprintf("01_%d_Rechnung_0.pdf", year), now)
		names, err := remoteNames(ac.Remote + ":" + folder)
		if err != nil {
			return false, err
		}
		for name := range names {
			if n, ok := invoiceNumber(name); ok && n == number {
				return true, nil
			}
		}
	}
	return false, nil
}

// ReadRemote is a file of the storage, by its path there.
func ReadRemote(ac config.ArchiveConfig, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rclone", "cat", ac.Remote+":"+path).Output()
	if err != nil {
		return nil, fmt.Errorf("rclone cat %s: %v", path, err)
	}
	return out, nil
}
