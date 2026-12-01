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
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/invoices"
	"feed-my-accounting/internal/jobs"
	"feed-my-accounting/internal/modules"
	"feed-my-accounting/internal/web"
)

// setupLogging opens <exe-name>.log next to the executable and routes all
// module loggers to tee output to both stderr and the file. On failure,
// logs a warning to stderr and continues with stderr-only output.
func setupLogging() (io.Closer, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(exe)
	base := strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	path := filepath.Join(dir, base+".log")

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	config.LogOut = io.MultiWriter(os.Stderr, f)
	jobs.SetModuleLogs(config.LogOut)
	return f, nil
}

// main runs the command given — a module, all of them, or the web interface — with the
// configuration found.
func main() {
	args := os.Args[1:]

	for _, arg := range args {
		if arg == "--version" || arg == "-v" {
			fmt.Printf("feed-my-accounting v%s\n", config.Version)
			return
		}
	}

	if closer, err := setupLogging(); err != nil {
		fmt.Fprintf(config.LogOut, "WARNING: could not open log file: %v\n", err)
	} else {
		defer closer.Close()
	}

	// Parse --config flag
	var configPath string
	for i := 0; i < len(args); i++ {
		if args[i] == "--config" && i+1 < len(args) {
			configPath = args[i+1]
			args = append(args[:i], args[i+2:]...)
			break
		}
	}

	if configPath == "" {
		found, err := config.FindConfigFile("config.yaml")
		if err != nil {
			fmt.Fprintf(config.LogOut, "Error loading config: %v\n", err)
			os.Exit(1)
		}
		configPath = found
	}
	if abs, err := filepath.Abs(configPath); err == nil {
		configPath = abs
	}
	cfg, err := config.LoadConfig("config.yaml", configPath)
	if err != nil {
		fmt.Fprintf(config.LogOut, "Error loading config: %v\n", err)
		os.Exit(1)
	}

	var subcommand string
	var remaining []string
	if len(args) == 0 {
		subcommand = "all"
	} else {
		subcommand = args[0]
		remaining = args[1:]
	}

	switch subcommand {
	case "all":
		year, month := modules.ParseMonthArg(remaining)
		modules.Must("travel-expense", modules.RunTravelExpense(cfg, year, month))
		modules.Must("apple-invoice", modules.RunAppleInvoice(cfg))
		modules.Must("mail-receipts", modules.RunMailReceipts(cfg))
		modules.Must("vodafone-invoice", modules.RunVodafoneInvoice(cfg))
		modules.Must("harvest-invoice", modules.HarvestFromCommandLine(cfg, year, month))

	case "travel-expense":
		year, month := modules.ParseMonthArg(remaining)
		modules.Must("travel-expense", modules.RunTravelExpense(cfg, year, month))

	case "amazon-invoice":
		modules.Must("amazon-invoice", modules.RunAmazonInvoice(cfg))

	case "anthropic-invoice": // a rule of mail-receipts since 1.25
		fmt.Fprintln(config.LogOut, "anthropic-invoice is a rule of mail-receipts now: running mail-receipts")
		modules.Must("mail-receipts", modules.RunMailReceipts(cfg))

	case "apple-invoice":
		modules.Must("apple-invoice", modules.RunAppleInvoice(cfg))

	case "mail-receipts":
		modules.Must("mail-receipts", modules.RunMailReceipts(cfg))

	case "invoice-mails":
		modules.Must("invoice-mails", invoices.RunInvoiceMails(cfg))

	case "vodafone-invoice":
		modules.Must("vodafone-invoice", modules.RunVodafoneInvoice(cfg))

	case "harvest-invoice":
		year, month := modules.ParseMonthArg(remaining)
		modules.Must("harvest-invoice", modules.HarvestFromCommandLine(cfg, year, month))

	case "serve":
		modules.Must("serve", web.RunServe(configPath))

	default:
		fmt.Fprintf(config.LogOut, "Unknown command: %q\n\n", subcommand)
		printUsage()
		os.Exit(1)
	}
}

// printUsage prints the commands and flags.
func printUsage() {
	fmt.Print(`feed-my-accounting - accounting orchestrator

Usage:
  feed-my-accounting [--config path] [command] [args...]

Commands:
  all [M/YYYY]              Run all modules (default when no command given)
  travel-expense [M/YYYY]   Generate and send monthly travel expense PDFs
  amazon-invoice            Download a month's Amazon Business invoices: on a month's last day the current one, else the previous
  apple-invoice             Fetch Apple invoice emails and send as PDFs
  vodafone-invoice          Download Vodafone invoices and send via email
  mail-receipts             Fetch the further senders' PDFs, by the rules set, and send them
  harvest-invoice [M/YYYY]  Create sevDesk draft invoice from the month's Harvest hours
  invoice-mails             Store the customers' invoices from the mailboxes (sevDesk's copies), by the rules set
  serve                     Web interface on web.listen (default :8595)

Flags:
  --config path             Path to config.yaml (default: auto-detect)
  --version, -v             Print version
`)
}
