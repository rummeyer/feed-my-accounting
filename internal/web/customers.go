package web

import (
	"errors"
	"net/http"
	"time"

	"feed-my-accounting/internal/archive"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/einvoice"
)

// The Kunden tab: the clients, for the travel expenses and the customer invoices alike, and the
// number the next invoice gets.

// invoicesNext is what the storage says of the numbers: the highest written, the next after it.
func (s *server) invoicesNext(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	iv, err := archive.ScanInvoices(cfg.Archive, time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, map[string]string{"highest": iv.Highest, "next": iv.Next(), "latest": iv.Latest})
}

// customersTemplate reads the latest invoice in the storage — sevDesk's, or one of ours — for
// the company's and the client's data the next invoice takes over.
func (s *server) customersTemplate(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	iv, err := archive.ScanInvoices(cfg.Archive, time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if iv.Latest == "" {
		fail(w, http.StatusNotFound, errNoInvoice)
		return
	}
	pdf, err := archive.ReadRemote(cfg.Archive, iv.Latest)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	x, err := einvoice.XMLFromPDF(pdf)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	t, err := einvoice.ReadTemplate(x)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	reply(w, map[string]any{"template": t, "file": iv.Latest, "next": iv.Next()})
}

var errNoInvoice = errors.New("keine Rechnung in der Ablage gefunden, dieses Jahr und letztes")
