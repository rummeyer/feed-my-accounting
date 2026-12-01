package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"feed-my-accounting/internal/closing"
	"feed-my-accounting/internal/jobs"
)

// advisorSend tells the tax adviser a month is booked: {month: "2026-11", zip: true}.
func (s *server) advisorSend(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Month string `json:"month"`
		Zip   bool   `json:"zip"`
	}
	if !read(w, r, &in) {
		return
	}
	month, err := time.ParseInLocation("2006-01", in.Month, time.Local)
	if err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("month %q: want YYYY-MM", in.Month))
		return
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if strings.TrimSpace(cfg.Advisor.To) == "" {
		fail(w, http.StatusBadRequest, errors.New(say(r, "keine Adresse für den Steuerberater: unter Einstellungen › Steuerberater eintragen", "no address for the tax adviser: enter it under Settings › Tax adviser")))
		return
	}
	s.start(w, "advisor", fmt.Sprintf("Steuerberater informieren %s", month.Format("01/2006")), func() ([]jobs.File, error) {
		return closing.InformAdvisor(cfg, month, in.Zip)
	})
}
