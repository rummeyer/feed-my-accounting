// Package main is the feed-my-accounting orchestrator.
// It combines travel expense reports, Apple invoice processing,
// and Vodafone invoice downloading into a single tool.
//
// Usage:
//
//	feed-my-accounting [--config path] [command] [args...]
//
// Commands:
//
//	all [M/YYYY]              Run all modules (default when no command given)
//	travel-expense [M/YYYY]   Generate and send monthly travel expense PDFs
//	amazon-invoice            Download a month's Amazon Business invoices (on its last day the current, else the previous) and send via email
//	apple-invoice             Fetch Apple invoice emails and send as PDFs
//	vodafone-invoice          Download Vodafone invoices and send via email
//	mail-receipts             Fetch the further senders' PDFs, by the rules set, and send them
//	harvest-invoice           Create sevDesk invoice from Harvest monthly report
//	serve                     Web interface on web.listen (default :8595)
package jobs

import (
	"io"
	"log"

	amazon "feed-my-accounting/internal/amazon"
	apple "feed-my-accounting/internal/apple"
	"feed-my-accounting/internal/billing"
	"feed-my-accounting/internal/email"
	harvest "feed-my-accounting/internal/harvest"
	"feed-my-accounting/internal/invoices"
	"feed-my-accounting/internal/ledger"
	mailreceipts "feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/paperless"
	"feed-my-accounting/internal/sevdesk"
	travelexpense "feed-my-accounting/internal/travelexpense"
	vodafone "feed-my-accounting/internal/vodafone"
)

// setModuleLogs routes every module's log output to w.
func SetModuleLogs(w io.Writer) {
	amazon.SetLogOutput(w)
	apple.SetLogOutput(w)
	vodafone.SetLogOutput(w)
	harvest.SetLogOutput(w)
	travelexpense.SetLogOutput(w)
	email.SetLogOutput(w)
	mailreceipts.SetLogOutput(w)
	sevdesk.SetLogOutput(w)
	ledger.ArchiveLog.SetOutput(w)
	paperless.PaperlessLog.SetOutput(w)
	invoices.InvoiceLog.SetOutput(w)
	billing.Log.SetOutput(w)
	log.SetOutput(w)
}
