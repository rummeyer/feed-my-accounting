package web

import (
	"errors"
	"net/http"
	"time"

	"feed-my-accounting/internal/billing"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/einvoice"
	"feed-my-accounting/internal/modules"
)

// The customer invoice written here, with DATEV: the draft from Harvest, its preview, and —
// only at a press — issuing and sending it.

var errNotDatev = errors.New("die eigene Kundenrechnung gibt es nur mit DATEV als Anbieter – mit sevDesk wie bisher")

// withDatev lets the calls through only with DATEV chosen.
func (s *server) withDatev(next func(http.ResponseWriter, *http.Request, *config.Config)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg, err := config.ReadConfig(s.configPath)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		if !cfg.InvoicesOff() {
			fail(w, http.StatusConflict, errNotDatev)
			return
		}
		next(w, r, cfg)
	}
}

// billingSummary is what the page shows of the draft: whose, how much, where it goes.
type billingSummary struct {
	Month   string  `json:"month"`
	Client  string  `json:"client"`
	Hours   float64 `json:"hours"`
	From    string  `json:"from"`
	To      string  `json:"to"`
	Net     string  `json:"net"`
	Gross   string  `json:"gross"`
	Mail    string  `json:"mail"`
	CC      string  `json:"cc"`
	Problem string  `json:"problem,omitempty"` // what keeps it from being issued
}

func (s *server) billingState(w http.ResponseWriter, r *http.Request, cfg *config.Config) {
	st, err := billing.Load(cfg)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := map[string]any{"issued": billing.Recent(st)}
	if st.Draft != nil {
		d := st.Draft
		sum := billingSummary{Month: d.Month, Client: d.Client, Hours: d.Hours, From: d.From.Format("02.01.2006"), To: d.To.Format("02.01.2006")}
		inv, err := billing.Build(cfg, d, "0000", time.Now())
		if err == nil {
			err = inv.Check()
		}
		sum.Net, sum.Gross = einvoice.Euro(inv.Net()), einvoice.Euro(inv.Gross())
		if c, cerr := billing.Client(cfg, d.Client); cerr == nil {
			sum.Mail, sum.CC = c.Email, c.CC
		}
		if err != nil {
			sum.Problem = err.Error()
		}
		out["draft"] = sum
		if next, err := billing.Next(cfg, st, time.Now()); err == nil {
			out["next"] = next
		} else {
			out["nextError"] = err.Error()
		}
	}
	reply(w, out)
}

func (s *server) billingDraft(w http.ResponseWriter, r *http.Request, cfg *config.Config) {
	var in struct {
		Month string `json:"month"`
	}
	if !read(w, r, &in) {
		return
	}
	year, month, err := modules.SlashMonth(in.Month)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if _, err := billing.Prepare(cfg, time.Date(year, month, 1, 0, 0, 0, 0, time.Local)); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.billingState(w, r, cfg)
}

func (s *server) billingPreview(w http.ResponseWriter, r *http.Request, cfg *config.Config) {
	pdf, _, err := billing.Preview(cfg)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="Rechnung_Entwurf.pdf"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(pdf)
}

// billingIssue issues the draft and sends it — the press on the page, after "Sure?".
func (s *server) billingIssue(w http.ResponseWriter, r *http.Request, cfg *config.Config) {
	is, err := billing.Issue(cfg, s.configPath)
	if err != nil && is.Number == "" {
		fail(w, http.StatusBadRequest, err)
		return
	}
	out := map[string]any{"issued": is}
	if err != nil {
		out["error"] = err.Error()
	}
	reply(w, out)
}

// billingSend sends an invoice issued its ways not gone yet.
func (s *server) billingSend(w http.ResponseWriter, r *http.Request, cfg *config.Config) {
	var in struct {
		Number string `json:"number"`
	}
	if !read(w, r, &in) {
		return
	}
	is, err := billing.Send(cfg, in.Number)
	out := map[string]any{"issued": is}
	if err != nil {
		out["error"] = err.Error()
	}
	reply(w, out)
}
