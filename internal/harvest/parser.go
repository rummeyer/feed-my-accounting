// Package harvest reads a month's hours from the Harvest API — or an uploaded Harvest report
// PDF — and creates a matching draft invoice in sevDesk via browser automation.
package harvest

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"feed-my-accounting/internal/pdfdoc"
)

// ReportData holds the extracted information from a Harvest report.
type ReportData struct {
	TotalHours float64
	PeriodFrom time.Time // first day of reported period
	PeriodTo   time.Time // last day of reported period
	ClientName string    // client in sevDesk
	// Reference is the client's order number the invoice is for; Shared says the client has more
	// than one invoice this month — one per order number —: one there counts only with the same.
	Reference string
	Shared    bool
	// Positions are the invoice's lines, a project's hours each; none: one, of all the hours.
	Positions []Position
}

// Position is a line of the invoice: a project's hours, by its article.
type Position struct {
	Project   string // its name: beside the article's text, with more than one line
	ArticleNo string // sevDesk's article; empty: the invoice's
	Hours     float64
}

// date pattern dd.mm.yyyy
var datePattern = regexp.MustCompile(`(\d{2})\.(\d{2})\.(\d{4})`)

// totalHoursPattern matches "157,00 Hours" or "157.00 Hours", and "157,00 Stunden" as the work
// log feed-my-accounting makes has it.
var totalHoursPattern = regexp.MustCompile(`([\d.,]+)\s+(?:Hours|Stunden)`)

// ParsePDFHours extracts the total hours from a Harvest PDF report.
// Looks for the pattern "157,00 Hours" near the top of the document.
func ParsePDFHours(pdfData []byte) (float64, error) {
	text, err := pdfText(pdfData)
	if err != nil {
		return 0, err
	}
	return hoursIn(text)
}

// ParseReportPDF reads an uploaded Harvest report: its total hours and, where it states them as
// dd.mm.yyyy, the first and last day of its period. The period is left
// zero if the PDF does not state it; the caller then has to give it.
func ParseReportPDF(pdfData []byte) (*ReportData, error) {
	text, err := pdfText(pdfData)
	if err != nil {
		return nil, err
	}
	hours, err := hoursIn(text)
	if err != nil {
		return nil, err
	}
	report := &ReportData{TotalHours: hours}
	if dates := datePattern.FindAllStringSubmatch(text, 2); len(dates) == 2 {
		report.PeriodFrom, _ = parseDate(dates[0])
		report.PeriodTo, _ = parseDate(dates[1])
	}
	return report, nil
}

// pdfText is the plain text of a report's first two pages, where the total and period are.
func pdfText(pdfData []byte) (string, error) {
	return pdfdoc.Text(pdfData, 2)
}

// billablePattern is the work log's line when hours are beyond the budget: "120,00 Stunden
// abrechenbar, 34,00 Stunden nicht abrechenbar" — the billable ones are what is invoiced.
var billablePattern = regexp.MustCompile(`([\d.,]+)\s+Stunden abrechenbar,\s*[\d.,]+\s+Stunden nicht abrechenbar`)

// hoursIn is the hours a work log's text says: the billable ones, else the total.
func hoursIn(pdfText string) (float64, error) {
	if matches := billablePattern.FindStringSubmatch(pdfText); len(matches) >= 2 {
		return parseFloat(matches[1])
	}
	if matches := totalHoursPattern.FindStringSubmatch(pdfText); len(matches) >= 2 {
		return parseFloat(matches[1])
	}
	return 0, fmt.Errorf("could not find total hours in PDF text")
}

// parseDate is the date of a match of day, month and year.
func parseDate(match []string) (time.Time, error) {
	if len(match) < 4 {
		return time.Time{}, fmt.Errorf("invalid date match")
	}
	day, _ := strconv.Atoi(match[1])
	month, _ := strconv.Atoi(match[2])
	year, _ := strconv.Atoi(match[3])
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC), nil
}

// parseFloat handles both "160.5" and "160,5" formats.
func parseFloat(s string) (float64, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, ",", ".")
	return strconv.ParseFloat(s, 64)
}
