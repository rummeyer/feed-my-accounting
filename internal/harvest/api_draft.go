package harvest

import (
	"fmt"

	"feed-my-accounting/internal/pdfdoc"
)

// runAPI is RunNew by sevDesk's API: the draft found or made there — no browser, no login — and
// the work log named after its number.
func runAPI(cfg Config, report *ReportData, log *pdfdoc.Document) (*pdfdoc.Document, bool, error) {
	var invoice *APIInvoice
	if cfg.SkipExisting {
		logger.Println("Checking sevDesk's API for an invoice there already...")
		existing, err := cfg.API.Find(report.ClientName, report.PeriodFrom, report.PeriodTo)
		if err != nil {
			return log, false, fmt.Errorf("checking sevDesk for an invoice there already, so none is made twice: %w", err)
		}
		if existing != nil {
			logger.Printf("Skipping: sevDesk already has invoice %s for %s (%s – %s)", existing.Number, report.ClientName,
				report.PeriodFrom.Format("02.01.2006"), report.PeriodTo.Format("02.01.2006"))
			return named(log, report, existing.Number), false, nil
		}
	}
	created := false
	if invoice == nil {
		logger.Println("Creating the sevDesk invoice by its API...")
		made, err := cfg.API.Create(cfg.SevDesk, report)
		if err != nil {
			return log, false, fmt.Errorf("creating sevDesk invoice: %w", err)
		}
		logger.Printf("Draft %s made", made.Number)
		invoice, created = made, true
	}
	// The API attaches nothing to an invoice: the work log, offered and filed, is attached by hand
	// on sending it from sevDesk.
	logger.Printf("Work log not attached: the API cannot — attach it on sending draft %s", invoice.Number)
	return named(log, report, invoice.Number), created, nil
}

// named is the work log named after the invoice's number, if it has one.
func named(log *pdfdoc.Document, report *ReportData, number string) *pdfdoc.Document {
	if number == "" {
		return log
	}
	out := *log
	out.Filename = WorkLogName(report.PeriodFrom, number)
	return &out
}
