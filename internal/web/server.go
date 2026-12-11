package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // logos
	_ "image/png"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/mail"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"feed-my-accounting/internal/amazon"
	"feed-my-accounting/internal/apple"
	"feed-my-accounting/internal/archive"
	"feed-my-accounting/internal/billing"
	"feed-my-accounting/internal/browser"
	"feed-my-accounting/internal/closing"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/datev"
	"feed-my-accounting/internal/email"
	"feed-my-accounting/internal/harvest"
	"feed-my-accounting/internal/invoices"
	"feed-my-accounting/internal/jobs"
	"feed-my-accounting/internal/jsonfile"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/logins"
	"feed-my-accounting/internal/mailreceipts"
	"feed-my-accounting/internal/modules"
	"feed-my-accounting/internal/notify"
	"feed-my-accounting/internal/paperless"
	"feed-my-accounting/internal/sevdesk"
	"feed-my-accounting/internal/travelexpense"
	receipt "feed-my-accounting/internal/upload"
	"feed-my-accounting/internal/vodafone"
)

//go:embed static
var webFiles embed.FS

// server is the web interface: a page per area of work, and the JSON API behind it. It reads
// the configuration afresh for every request, so that changes to config.yaml by hand count at
// once, and writes it back when the settings change.
type server struct {
	configPath string
	jobs       *jobs.Jobs
	saving     sync.Mutex

	mu sync.Mutex

	sessions *sessions // the logged-in browsers
	trusted  *sessions // the browsers that gave an authenticator code, for trustedFor
	failures failures  // failed logins, by address
	totp     totpState // authenticators being set up, and the codes used
	datev    *datev.Connection
}

// RunServe starts the web interface and serves until it fails.
func RunServe(configPath string) error {
	cfg, err := config.LoadConfig("", configPath)
	if err != nil {
		return err
	}
	s := &server{
		configPath: configPath,
		jobs:       jobs.NewJobs(filepath.Join(filepath.Dir(configPath), "feed-my-accounting-jobs.json")),
		sessions:   newSessions(filepath.Join(filepath.Dir(configPath), "feed-my-accounting-sessions.json"), sessionIdle),
		trusted:    newSessions(filepath.Join(filepath.Dir(configPath), "feed-my-accounting-trusted.json"), trustedFor),
		datev:      datev.For(filepath.Dir(configPath)),
	}
	// The Anthropic module of before, a mail rule now: written so, once.
	if raw, err := os.ReadFile(configPath); err == nil && strings.Contains(string(raw), "anthropic-invoice") {
		if err := s.change(func(*config.Config) error { return nil }); err != nil {
			return err
		}
		log.Printf("anthropic-invoice is a rule of mail-receipts now: %s rewritten", configPath)
	}
	if err := s.change(moveOldPassword); err != nil {
		return err
	}
	modules.LiveView = &browser.Live{} // runs started here, by hand or on schedule, may ask in it
	go s.scheduler()
	httpServer := &http.Server{Addr: cfg.Web.Listen, Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("feed-my-accounting %s: web interface on %s, config %s", config.Version, cfg.Web.Listen, configPath)
	go s.stopGently(httpServer)
	if err := httpServer.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	select {} // stopGently exits
}

// stopWait is how long a stop waits for the run going: its live view's 10 minutes and more.
// The systemd unit's TimeoutStopSec is longer.
const stopWait = 14 * time.Minute

// stopGently, on SIGTERM or Ctrl-C, lets the run going end before the process does — a deploy's
// restart killed a Vodafone run half way (30.11.2026) — and starts no other meanwhile.
func (s *server) stopGently(httpServer *http.Server) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	<-stop
	if job := s.jobs.Running(); job != nil {
		log.Printf("Stopping: waiting for %q to finish", job.Title)
	}
	if !s.jobs.Drain(stopWait) {
		log.Printf("Stopping: the run did not finish in %v", stopWait)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
	log.Printf("Stopped")
	os.Exit(0)
}

// handler is the web interface: the page, and its API — behind the login where one is set.
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	site, _ := fs.Sub(webFiles, "static")
	mux.Handle("GET /", fresh(http.FileServerFS(site)))
	mux.HandleFunc("GET /api/session", s.session)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("POST /api/totp/setup", s.totpSetup)
	mux.HandleFunc("POST /api/totp/confirm", s.totpConfirm)
	mux.HandleFunc("POST /api/totp/remove", s.totpRemove)
	mux.HandleFunc("GET /api/overview", s.overview)
	mux.HandleFunc("POST /api/storage/check", s.storageCheck)
	mux.HandleFunc("POST /api/unread/dismiss", s.unreadDismiss)
	mux.HandleFunc("GET /api/schedule", s.getSchedule)
	mux.HandleFunc("PUT /api/schedule", s.putSchedule)
	mux.HandleFunc("GET /api/travel/plan", s.travelPlan)
	mux.HandleFunc("POST /api/travel/generate", s.travelRun(false))
	mux.HandleFunc("POST /api/travel/send", s.travelRun(true))
	mux.HandleFunc("PUT /api/travel/blocked", s.saveBlocked)
	mux.HandleFunc("PUT /api/travel/assignments", s.saveAssignments)
	// Apple's receipts of a month: to look at, or sent — offered for download both.
	appleReceipts := receipts{"apple-invoice", "Apple-Rechnungen",
		func(cfg *config.Config, m time.Time) ([]email.Attachment, error) {
			return apple.Collect(modules.AppleConfig(cfg), m)
		},
		func(cfg *config.Config, a []email.Attachment) error { return apple.Send(modules.AppleConfig(cfg), a) }, ""}
	// Amazon Business: the invoices of a month's orders, from amazon.de — on a month's last day
	// its own, else the one before; the month not chosen, once a month only, as Vodafone's.
	amazonReceipts := receipts{"amazon-invoice", "Amazon-Rechnungen",
		func(cfg *config.Config, _ time.Time) ([]email.Attachment, error) {
			return amazon.Collect(modules.AmazonConfig(cfg), amazon.FetchedMonth(time.Now()))
		},
		func(cfg *config.Config, a []email.Attachment) error { return amazon.Send(modules.AmazonConfig(cfg), a) }, "amazon"}
	mux.HandleFunc("POST /api/amazon/send", s.receiptsRun(amazonReceipts, true))
	mux.HandleFunc("POST /api/apple/view", s.receiptsRun(appleReceipts, false))
	mux.HandleFunc("POST /api/apple/send", s.receiptsRun(appleReceipts, true))
	// Vodafone's current invoices: the month is not chosen, MeinVodafone has the current one only.
	// Sent only, not to look at: each run is a login, and logins risk the account (17.11.2026).
	vodafoneReceipts := receipts{"vodafone-invoice", "Vodafone-Rechnungen",
		func(cfg *config.Config, _ time.Time) ([]email.Attachment, error) {
			return vodafone.Collect(modules.VodafoneConfig(cfg))
		},
		func(cfg *config.Config, a []email.Attachment) error {
			return vodafone.Send(modules.VodafoneConfig(cfg), a)
		}, "vodafone"}
	mux.HandleFunc("POST /api/vodafone/send", s.receiptsRun(vodafoneReceipts, true))
	mux.HandleFunc("GET /api/proposals", s.proposals)
	mux.HandleFunc("POST /api/proposals/scan", s.scanProposals)
	mux.HandleFunc("POST /api/mail/view", s.mailReceiptsRun(false))
	mux.HandleFunc("POST /api/mail/send", s.mailReceiptsRun(true))
	mux.HandleFunc("POST /api/receipts/upload", s.receiptUpload)
	mux.HandleFunc("POST /api/bank/book", s.bankBook)
	mux.HandleFunc("POST /api/rechnungen/view", s.invoicesOn(s.invoiceMailsRun(false)))
	mux.HandleFunc("POST /api/rechnungen/store", s.invoicesOn(s.invoiceMailsRun(true)))
	mux.HandleFunc("POST /api/harvest/run", s.invoicesOn(s.harvestRun(false)))
	mux.HandleFunc("POST /api/harvest/worklog", s.invoicesOn(s.harvestRun(true)))
	mux.HandleFunc("GET /api/bmf-table", s.bmfTable)
	mux.HandleFunc("GET /api/logo", s.getLogo)
	mux.HandleFunc("PUT /api/logo", s.putLogo)
	mux.HandleFunc("DELETE /api/logo", s.deleteLogo)
	mux.HandleFunc("POST /api/harvest/upload", s.invoicesOn(s.harvestUpload))
	mux.HandleFunc("POST /api/harvest/draft", s.invoicesOn(s.harvestDraft))
	mux.HandleFunc("GET /api/closing", s.getClosing)
	mux.HandleFunc("GET /zone.js", zoneScript)
	mux.HandleFunc("DELETE /api/sent", s.forgetSent)
	mux.HandleFunc("POST /api/sent/private", s.privateSent)
	mux.HandleFunc("POST /api/closing/none", s.closingNone)
	mux.HandleFunc("GET /api/closing/file", s.closingFile)
	mux.HandleFunc("GET /api/times", s.getTimes)
	mux.HandleFunc("POST /api/times", s.addTime)
	mux.HandleFunc("PUT /api/times/{id}", s.putTime)
	mux.HandleFunc("DELETE /api/times/{id}", s.deleteTime)
	mux.HandleFunc("POST /api/times/lock", s.lockTimes)
	mux.HandleFunc("GET /api/projects", s.getProjects)
	mux.HandleFunc("GET /api/projects/{id}", s.getProject)
	mux.HandleFunc("POST /api/notify/test", s.testNotify)
	mux.HandleFunc("POST /api/advisor/send", s.advisorSend)
	mux.HandleFunc("GET /api/jobs", s.listJobs)
	mux.HandleFunc("DELETE /api/jobs", s.clearJobs)
	mux.HandleFunc("GET /api/jobs/{id}", s.getJob)
	mux.HandleFunc("GET /api/jobs/{id}/files/{name}", s.getFile)
	mux.HandleFunc("GET /api/live", liveState)
	mux.HandleFunc("GET /api/live/shot", liveShot)
	mux.HandleFunc("POST /api/live/click", liveClick)
	mux.HandleFunc("POST /api/live/type", liveType)
	mux.HandleFunc("POST /api/live/key", liveKey)
	mux.HandleFunc("POST /api/live/scroll", liveScroll)
	mux.HandleFunc("POST /api/live/clear", liveClear)
	mux.HandleFunc("POST /api/live/fill", liveFill)
	mux.HandleFunc("POST /api/live/cancel", liveCancel)
	mux.HandleFunc("GET /api/invoices/next", s.invoicesNext)
	mux.HandleFunc("GET /api/billing", s.withDatev(s.billingState))
	mux.HandleFunc("POST /api/billing/draft", s.withDatev(s.billingDraft))
	mux.HandleFunc("GET /api/billing/preview.pdf", s.withDatev(s.billingPreview))
	mux.HandleFunc("POST /api/billing/issue", s.withDatev(s.billingIssue))
	mux.HandleFunc("POST /api/billing/send", s.withDatev(s.billingSend))
	mux.HandleFunc("POST /api/customers/template", s.customersTemplate)
	mux.HandleFunc("GET /api/datev", s.datevStatus)
	mux.HandleFunc("POST /api/datev/login", s.datevLogin)
	mux.HandleFunc("GET /api/datev/callback", s.datevCallback)
	mux.HandleFunc("POST /api/datev/finish", s.datevFinish)
	mux.HandleFunc("POST /api/datev/logout", s.datevLogout)
	mux.HandleFunc("GET /api/datev/clients", s.datevClients)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	return s.auth(mux)
}

// fromHome says whether a request comes from the home network — through a proxy, the client's
// address counts, not the proxy's. Anything else is turned away, even if the port is open to the
// internet.
func fromHome(r *http.Request) bool { return homeAddress(net.ParseIP(clientIP(r))) }

// docker is 172.16.0.0/12, private but where Docker puts its containers: one of them, open to
// the internet, is not at home.
var docker = &net.IPNet{IP: net.IPv4(172, 16, 0, 0), Mask: net.CIDRMask(12, 32)}

// homeAddress says whether the address is in the home network: 10.…, 192.168.…, local IPv6,
// loopback or link-local — not Docker's 172.16–31.
func homeAddress(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || (ip.IsPrivate() && !docker.Contains(ip)))
}

// config is the configuration as saved now: read anew for each request.
func (s *server) config() (*config.Config, error) { return config.LoadConfig("", s.configPath) }

// say is the message in the page's language: German, or English when the page asks so in X-Lang.
func say(r *http.Request, de, en string) string {
	if r.Header.Get("X-Lang") == "en" {
		return en
	}
	return de
}

// fresh has the browser ask for the page's files again each time: after an update, a page kept
// from before would run its old script with the new page — and drop what it does not know of
// when saving (12.11.2026: a new checkbox, not saved).
func fresh(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------------------
// Overview
// ---------------------------------------------------------------------------

// storageCheck tries the storage now, on a press on the page: after a new login, say. It
// answering, the copies waiting go too.
// unreadDismiss takes a receipt not read off the warnings on Receipts: checked in sevDesk.
func (s *server) unreadDismiss(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !read(w, r, &in) {
		return
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	sevdesk.DismissUnread(cfg, in.Name)
	reply(w, map[string]any{"ok": true})
}

func (s *server) storageCheck(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := ledger.CheckStorage(cfg); err != nil {
		reply(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	err = archive.FlushArchive(cfg)
	reply(w, map[string]any{"ok": err == nil, "error": errText(err), "waiting": archive.Waiting(cfg.Dir)})
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// unreadOf are the receipts meant to be booked by sevDesk's API but mailed, not read, each by
// the job on whose box it is shown: Vodafone's on vodafone-invoice, a further sender's on
// mail-receipts.
func unreadOf(cfg *config.Config) []map[string]any {
	out := []map[string]any{}
	for _, u := range sevdesk.Unreads(cfg) {
		job := map[string]string{"Vodafone": "vodafone-invoice", "Apple": "apple-invoice", "Amazon": "amazon-invoice"}[u.Source]
		if job == "" {
			job = "mail-receipts"
		}
		out = append(out, map[string]any{"name": u.Name, "source": u.Source, "at": u.At, "job": job})
	}
	return out
}

// overview is what every page shows: the version, the employee, the run going or the next one,
// each job's last run, where the mails go.
func (s *server) overview(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	last := s.lastJobs(true)
	clients := make([]map[string]any, 0, len(cfg.TravelExpense.Clients))
	for _, c := range cfg.TravelExpense.Clients {
		clients = append(clients, map[string]any{"id": c.ID, "name": c.Name})
	}
	// The storage: whether it answered at its last try, and the copies waiting for it.
	var storage map[string]any
	if cfg.Archive.Enabled && cfg.Archive.Remote != "" {
		st := ledger.Storage(cfg.Dir)
		storage = map[string]any{"ok": st.OK || st.Checked.IsZero(), "checked": st.Checked, "error": st.Error,
			"remote": cfg.Archive.Remote, "waiting": archive.Waiting(cfg.Dir)}
	}
	// Amazon's login: what the last run met, whether the profile holds its cookie — not asked of
	// Amazon, a login only to look counting against the account.
	var amazonLogin map[string]any
	if cfg.AmazonInvoice.Username != "" && cfg.Dir != "" {
		st, cookie := amazon.LoginStatus(modules.AmazonProfile(cfg))
		signIn := st.SignIn
		if signIn.IsZero() {
			signIn, _ = logins.LastLogin(cfg, "amazon")
		}
		amazonLogin = map[string]any{"ok": cookie && (st.Checked.IsZero() || st.OK), "cookie": cookie,
			"asked": st.Asked, "checked": st.Checked, "signIn": signIn}
	}
	// Vodafone's invoices of the month in the books already, by contract: the button off when both are.
	var vodafoneHave map[string]string
	if cfg.VodafoneInvoice.Username != "" && cfg.Dir != "" {
		vodafoneHave = vodafone.InBooks(ledger.LedgerOf(cfg), time.Now())
	}
	// Whose books the receipts go to, for the send buttons: "An sevDesk senden", "An DATEV senden".
	books := "sevDesk"
	if cfg.UsesDatev() {
		books = "DATEV"
	}
	reply(w, map[string]any{
		"amazon":   amazonLogin,
		"vodafone": vodafoneHave,
		"unread":   unreadOf(cfg),
		"storage":  storage,
		"version":  config.Version,
		"employee": cfg.Staff.Current,
		"next":     jobs.NextRun(cfg, time.Now()),
		"clients":  clients,
		"sevdesk":  modules.HarvestConfig(cfg).SevDesk.ClientName,
		"mail": map[string]any{"to": cfg.ReceiptsTo(), "cc": cfg.ReceiptsCopyTo(), "api": cfg.UsesDatev() && !cfg.DatevByMail(), "books": books,
			"drafts": sevdesk.Drafts(cfg)},
		"running": s.jobs.Running(),
		"last":    last,
	})
}

// ---------------------------------------------------------------------------
// Schedule
// ---------------------------------------------------------------------------

// getSchedule is the schedule's entries, each with its next runs and its last.
func (s *server) getSchedule(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	last := s.lastJobs(true)
	type entry struct {
		config.ScheduleEntry
		Title string    `json:"title"`
		Next  []string  `json:"next"`
		Error string    `json:"error,omitempty"`
		Last  *jobs.Job `json:"last,omitempty"`
	}
	entries := []entry{}
	hidden := []string{}
	for _, e := range cfg.Schedule {
		// Switched off, or sevDesk's alone with DATEV chosen: not shown — kept, and back once
		// it is on again.
		if jobs.Hidden(cfg, e.Job) {
			if !slices.Contains(hidden, e.Job) {
				hidden = append(hidden, e.Job)
			}
			continue
		}
		out := entry{ScheduleEntry: e, Title: jobs.ScheduledJobs[e.Job].Title, Next: []string{}}
		if job, ok := last[e.Job]; ok {
			out.Last = &job
		}
		if spec, err := jobs.ScheduleSpec(cfg, e.Cron); err != nil {
			out.Error = err.Error()
		} else {
			// As many as the page has room for, it shows.
			for _, t := range jobs.RunTimes(cfg, e.Job, spec, time.Now(), 6) {
				out.Next = append(out.Next, t.Format(time.RFC3339))
			}
		}
		entries = append(entries, out)
	}
	js := map[string]string{}
	for name := range jobs.ScheduledJobs {
		if !jobs.Hidden(cfg, name) {
			js[name] = jobs.ScheduledJobs[name].Title
		}
	}
	// The jobs left out of the list: the page sends them back with its save.
	reply(w, map[string]any{"entries": entries, "jobs": js, "hidden": hidden})
}

// putSchedule saves the schedule's entries, each cron expression checked first.
func (s *server) putSchedule(w http.ResponseWriter, r *http.Request) {
	var in []config.ScheduleEntry
	if !read(w, r, &in) {
		return
	}
	for _, e := range in {
		if _, ok := jobs.ScheduledJobs[e.Job]; !ok {
			fail(w, http.StatusBadRequest, fmt.Errorf("no job %q", e.Job))
			return
		}
		if _, err := jobs.ParseCron(e.Cron); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	done(w, s.change(func(cfg *config.Config) error {
		// The entries not shown kept as they were: those the list left out when the page loaded
		// it, not by the settings saved since — they and the schedule saved at one press. One
		// the page sent along is not doubled.
		hidden := strings.Split(r.URL.Query().Get("hidden"), ",")
		sent := map[string]bool{}
		for _, e := range in {
			sent[e.Job] = true
		}
		for _, e := range cfg.Schedule {
			if slices.Contains(hidden, e.Job) && !sent[e.Job] {
				in = append(in, e)
			}
		}
		cfg.Schedule = in
		return nil
	}))
}

// ---------------------------------------------------------------------------
// Travel expenses
// ---------------------------------------------------------------------------

// planDay is a day of the travel calendar as the page draws it.
type planDay struct {
	Date     string  `json:"date"`
	Weekday  string  `json:"weekday"`
	Kind     string  `json:"kind"`
	Client   string  `json:"client,omitempty"`
	ClientNo int     `json:"clientNo,omitempty"` // its place in the client list, from 1: its colour
	Assigned bool    `json:"assigned,omitempty"`
	Note     string  `json:"note,omitempty"`
	Meal     float64 `json:"meal,omitempty"`
	MealText string  `json:"mealText,omitempty"`
	Mileage  float64 `json:"mileage,omitempty"`
	Missing  string  `json:"missing,omitempty"`
	// The night's flat rate, for a night that starts on the day; lodgingMissing: the inland one
	// abroad.
	Lodging        float64 `json:"lodging,omitempty"`
	LodgingMissing bool    `json:"lodgingMissing,omitempty"`
}

var weekdays = [...]string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}

// travelPlan is a month's travel calendar: each day's client, kind and amounts, with the totals.
func (s *server) travelPlan(w http.ResponseWriter, r *http.Request) {
	year, month, cfg, ok := s.monthConfig(w, r.URL.Query().Get("month"))
	if !ok {
		return
	}
	tc, err := modules.TravelConfig(cfg)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var days []planDay
	totals := map[string]float64{}
	perClient := map[string]int{}
	for _, d := range travelexpense.Plan(tc, year, month) {
		day := planDay{
			Date: d.Date.Format(time.DateOnly), Weekday: weekdays[d.Date.Weekday()], Kind: d.Kind,
			Assigned: d.Assigned, Note: d.Note, Meal: d.Meal, MealText: d.MealText, Mileage: d.Mileage,
			Missing: d.Missing, Lodging: d.Lodging, LodgingMissing: d.LodgingMissing,
		}
		if d.Client >= 0 {
			day.Client, day.ClientNo = tc.Clients[d.Client].Name, d.Client+1
			perClient[day.Client]++
			totals["days"]++
		}
		totals["meals"] += d.Meal
		totals["mileage"] += d.Mileage
		totals["lodging"] += d.Lodging
		if d.Lodging > 0 {
			totals["nights"]++
		}
		days = append(days, day)
	}
	te := cfg.TravelExpense
	reply(w, map[string]any{
		"month":       fmt.Sprintf("%d-%02d", year, month),
		"days":        days,
		"totals":      totals,
		"perClient":   perClient,
		"clients":     clientNames(tc.Clients),
		"blocked":     orEmpty(te.Blocked),
		"assignments": orEmpty(te.Assignments),
	})
}

// clientNames are the clients' names in the order of the list, for the calendar's legend.
func clientNames(clients []travelexpense.Client) []string {
	names := make([]string, len(clients))
	for i, c := range clients {
		names[i] = c.Name
	}
	return names
}

// travelRun makes the month's travel expense PDFs, to look at — or sent.
func (s *server) travelRun(send bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Month string `json:"month"`
		}
		if !read(w, r, &in) {
			return
		}
		year, month, cfg, ok := s.monthConfig(w, in.Month)
		if !ok {
			return
		}
		tc, err := modules.TravelConfig(cfg)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		title := fmt.Sprintf("Reisekosten %02d/%d erzeugen", month, year)
		if send {
			title = fmt.Sprintf("Reisekosten %02d/%d senden", month, year)
		}
		s.start(w, "travel-expense", title, func() ([]jobs.File, error) {
			result, err := travelexpense.Generate(tc, year, month)
			if err != nil {
				return nil, err
			}
			var files []jobs.File
			for _, d := range result.Documents() {
				files = append(files, jobs.FileOf(d.Filename, d.Data))
			}
			if send {
				return files, travelexpense.Send(tc, year, month, result, true)
			}
			return files, nil
		})
	}
}

// saveBlocked saves the blocked days.
func (s *server) saveBlocked(w http.ResponseWriter, r *http.Request) {
	var in []config.DateRange
	if !read(w, r, &in) {
		return
	}
	for _, b := range in {
		if _, _, err := modules.ParseRange(b.From, b.To); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	done(w, s.change(func(cfg *config.Config) error {
		cfg.TravelExpense.Blocked = in
		return nil
	}))
}

// saveAssignments saves the assignments, each client named checked first.
func (s *server) saveAssignments(w http.ResponseWriter, r *http.Request) {
	var in []config.Assignment
	if !read(w, r, &in) {
		return
	}
	done(w, s.change(func(cfg *config.Config) error {
		for _, a := range in {
			if _, _, err := modules.ParseRange(a.From, a.To); err != nil {
				return err
			}
			if modules.FindClient(cfg.TravelExpense.Clients, a.Client) < 0 {
				return fmt.Errorf("no client %q", a.Client)
			}
		}
		cfg.TravelExpense.Assignments = in
		return nil
	}))
}

// ---------------------------------------------------------------------------
// Belege (Amazon, Anthropic, Apple, Vodafone), Harvest
// ---------------------------------------------------------------------------

// receipts are a mail-based kind of receipt: how to collect a month's PDFs, and send them.
type receipts struct {
	kind, title string
	collect     func(*config.Config, time.Time) ([]email.Attachment, error)
	send        func(*config.Config, []email.Attachment) error
	login       string // the site logged into, its logins noted; "" for none
}

// receiptsRun collects the receipts of a month — "11/2026", as on the command line, empty the
// current one — and offers them for download; with send, it mails them too.
func (s *server) receiptsRun(r receipts, send bool) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Month string `json:"month"`
		}
		if !read(w, req, &in) {
			return
		}
		year, month, cfg, ok := s.monthConfig(w, in.Month)
		if !ok {
			return
		}
		at := time.Date(year, month, 1, 0, 0, 0, 0, time.Local)
		verb := "ansehen"
		if send {
			verb = "senden"
		}
		s.start(w, r.kind, fmt.Sprintf("%s %d/%d %s", r.title, month, year, verb), func() ([]jobs.File, error) {
			var pdfs []email.Attachment
			collect := func() (err error) { pdfs, err = r.collect(cfg, at); return err }
			var err error
			if r.login != "" {
				err = logins.WithLogin(cfg, r.login, collect)
			} else {
				err = collect()
			}
			if err != nil {
				return nil, err
			}
			files := jobs.FilesOf(pdfs)
			if send {
				err = r.send(cfg, pdfs)
				// Amazon's month is not chosen: the one it fetched.
				if r.kind == "amazon-invoice" {
					at = amazon.FetchedMonth(time.Now())
				}
				err = modules.Checked(cfg, r.kind, at, err)
			}
			return files, err
		})
	}
}

// mailReceiptsRun takes the further senders' receipts of a month, by their rules: to look at,
// or sent — offered for download both.
func (s *server) mailReceiptsRun(send bool) http.HandlerFunc {
	verb := "ansehen"
	if send {
		verb = "senden"
	}
	return s.rulesRun("mail-receipts", "Sonstige", verb, send, modules.MailReceipts)
}

// invoiceMailsRun takes the customers' invoices of a month from the mailboxes, by their rules:
// to look at, or stored — offered for download both.
func (s *server) invoiceMailsRun(store bool) http.HandlerFunc {
	verb := "ansehen"
	if store {
		verb = "ablegen"
	}
	return s.rulesRun("invoice-mails", "Kundenrechnungen", verb, store, invoices.InvoiceMails)
}

// rulesRun runs a job of mail rules for the month asked — "Sonstige 11/2026 senden" —
// its PDFs offered for download, whether act, sending or storing them, is asked or not.
func (s *server) rulesRun(kind, title, verb string, act bool, run func(*config.Config, time.Time, bool, *[]email.Attachment) error) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Month string `json:"month"`
		}
		if !read(w, req, &in) {
			return
		}
		year, month, cfg, ok := s.monthConfig(w, in.Month)
		if !ok {
			return
		}
		at := time.Date(year, month, 1, 0, 0, 0, 0, time.Local)
		s.start(w, kind, fmt.Sprintf("%s %d/%d %s", title, month, year, verb), func() ([]jobs.File, error) {
			var pdfs []email.Attachment
			err := run(cfg, at, act, &pdfs)
			return jobs.FilesOf(pdfs), err
		})
	}
}

// monthConfig is the month a run is asked for, "11/2026" — empty, the current one — and the
// configuration as saved; ok false, the request answered with what is wrong.
func (s *server) monthConfig(w http.ResponseWriter, slash string) (year int, month time.Month, cfg *config.Config, ok bool) {
	year, month, err := modules.SlashMonth(slash)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return 0, 0, nil, false
	}
	if cfg, err = s.config(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return 0, 0, nil, false
	}
	return year, month, cfg, true
}

// harvestRun makes the sevDesk draft for a month's hours in Harvest and their work log — with
// logOnly just the work log. The month is "11/2026", as on the command line; empty is the
// current one.
func (s *server) harvestRun(logOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Month string `json:"month"`
		}
		if !read(w, r, &in) {
			return
		}
		year, month, cfg, ok := s.monthConfig(w, in.Month)
		if !ok {
			return
		}
		if cfg.HarvestInvoice.Harvest.Token == "" && !cfg.FromTimesheet() {
			fail(w, http.StatusBadRequest, errors.New(say(r, "kein Harvest-API-Token: unter Einstellungen › Zeiterfassung eintragen", "no Harvest API token: enter it under Settings › Time tracking")))
			return
		}
		title := fmt.Sprintf("Kundenrechnung %d/%d %s", month, year, billing.HoursFrom(cfg))
		if logOnly {
			title = fmt.Sprintf("Zeitnachweis %d/%d %s", month, year, billing.HoursFrom(cfg))
		}
		s.start(w, "harvest-invoice", title, func() ([]jobs.File, error) {
			files, err := jobs.WithFiles(modules.RunHarvestInvoice(cfg, year, month, logOnly))
			// A month without hours is no failure: said in the log, the closing not marked.
			if errors.Is(err, harvest.ErrNoHours) {
				harvest.Logf("%v", err)
				return files, nil
			}
			return files, err
		})
	}
}

// ---------------------------------------------------------------------------
// The BMF's table
// ---------------------------------------------------------------------------

// bmfTableURL is the BMF's table of the rates abroad — meals and nights, by country — in the
// Lohnsteuer-Handbuch of a year: the same address each year, but for the year.
func bmfTableURL(year int) string {
	return fmt.Sprintf("https://lsth.bundesfinanzministerium.de/lsth/%d/B-Anhaenge/Anhang-25/I/inhalt.html", year)
}

// bmfTables keeps the years whose table was found: it stays where it is.
var bmfTables sync.Map

// bmfTable sends the browser to the year's table, or to the year before's while the year's is
// not out yet — the handbook comes in the year's first weeks.
func (s *server) bmfTable(w http.ResponseWriter, r *http.Request) {
	year, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil || year < 2025 || year > 2100 {
		year = time.Now().Year()
	}
	for _, y := range []int{year, year - 1} {
		if _, found := bmfTables.Load(y); found || bmfTableThere(r.Context(), bmfTableURL(y)) {
			bmfTables.Store(y, true)
			http.Redirect(w, r, bmfTableURL(y), http.StatusFound)
			return
		}
	}
	// Neither found — the BMF's site slow or down, say: the year's, as asked.
	http.Redirect(w, r, bmfTableURL(year), http.StatusFound)
}

// bmfTableThere says whether the page is there: a year's handbook not out yet is a 404.
func bmfTableThere(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// ---------------------------------------------------------------------------
// Logo
// ---------------------------------------------------------------------------

// getLogo is the company's logo, for the settings page to show; 404 without one.
func (s *server) getLogo(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	path := cfg.LogoPath()
	if path == "" {
		fail(w, http.StatusNotFound, errors.New("no logo"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

// maxLogo is the largest logo taken: plenty for print, where the work log shrinks it to some
// 60 KB anyway. The upload is kept as it is.
const maxLogo = 2 << 20

// putLogo keeps an uploaded PNG or JPEG as the company's logo, beside the configuration. The
// logo it replaces is kept as its .bak.
func (s *server) putLogo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLogo+64<<10) // the form around it too
	file, _, err := r.FormFile("logo")
	if err != nil {
		fail(w, http.StatusBadRequest, uploadError(r, err, "no logo uploaded"))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxLogo+1))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(data) > maxLogo {
		fail(w, http.StatusBadRequest, errors.New(say(r, "das Logo ist größer als 2 MB", "the logo is larger than 2 MB")))
		return
	}
	// What the PDFs can show: PNG and JPEG, read as such, whatever the file was called.
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	ext := map[string]string{"png": ".png", "jpeg": ".jpg"}[format]
	if err != nil || ext == "" {
		fail(w, http.StatusBadRequest, errors.New(say(r, "das Logo muss ein PNG oder JPEG sein", "the logo must be a PNG or JPEG")))
		return
	}
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := setAsideLogo(cfg); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := os.WriteFile(filepath.Join(cfg.Dir, config.LogoBase+ext), data, 0o644); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// deleteLogo takes the logo away: the work log shows the company's name again. The file is kept
// as its .bak.
func (s *server) deleteLogo(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.ReadConfig(s.configPath)
	if err == nil {
		err = setAsideLogo(cfg)
	}
	done(w, err)
}

// setAsideLogo renames the logo there is, if any, to its .bak: feed-my-accounting-logo.bak.png.
func setAsideLogo(cfg *config.Config) error {
	path := cfg.LogoPath()
	if path == "" {
		return nil
	}
	ext := filepath.Ext(path)
	return os.Rename(path, strings.TrimSuffix(path, ext)+".bak"+ext)
}

// maxReport is the largest Harvest report taken: a month's is some 100 KB.
const maxReport = 10 << 20

// uploadError is why an upload was not taken: too big, or not there.
func uploadError(r *http.Request, err error, missing string) error {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return fmt.Errorf(say(r, "zu groß: höchstens %d MB", "too large: %d MB at most"), tooBig.Limit>>20)
	}
	return errors.New(missing)
}

// receiptUpload sends a receipt brought by hand: the file, who issued it, its date (2026-12-14).
func (s *server) receiptUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, receipt.MaxSize+1<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, uploadError(r, err, say(r, "kein Beleg hochgeladen", "no receipt uploaded")))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, receipt.MaxSize+1))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(data) > receipt.MaxSize {
		fail(w, http.StatusBadRequest, fmt.Errorf(say(r, "zu groß: höchstens %d MB", "too large: %d MB at most"), receipt.MaxSize>>20))
		return
	}
	date, err := time.ParseInLocation("2006-01-02", r.FormValue("date"), time.Local)
	if err != nil {
		fail(w, http.StatusBadRequest, errors.New(say(r, "Rechnungsdatum fehlt", "invoice date missing")))
		return
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	name, err := receipt.Send(cfg, r.FormValue("issuer"), date, data)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	log.Printf("Receipt uploaded and sent: %s", name)
	reply(w, map[string]any{"name": name})
}

// harvestUpload reads an uploaded work log PDF, Harvest's or one from here: its hours and period,
// to fill Manuelle Eingabe's fields. Nothing is kept: the draft takes what the fields say.
func (s *server) harvestUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxReport)
	file, _, err := r.FormFile("report")
	if err != nil {
		fail(w, http.StatusBadRequest, uploadError(r, err, "no PDF uploaded"))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 20<<20))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	report, err := harvest.ParseReportPDF(data)
	if err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("not a Harvest report: %w", err))
		return
	}
	reply(w, map[string]any{
		"hours": report.TotalHours,
		"from":  dateOrEmpty(report.PeriodFrom),
		"to":    dateOrEmpty(report.PeriodTo),
	})
}

// harvestDraft creates the sevDesk draft for a period and its hours as Manuelle Eingabe has them:
// typed, or filled from a PDF and checked.
func (s *server) harvestDraft(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From    string  `json:"from"`
		To      string  `json:"to"`
		Hours   float64 `json:"hours"`
		Client  string  `json:"client"`  // its ID on Kunden; empty: the invoice client
		Project string  `json:"project"` // its ID, for its article and order number; empty: none
	}
	if !read(w, r, &in) {
		return
	}
	from, to, err := modules.ParseRange(in.From, in.To)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Hours <= 0 {
		fail(w, http.StatusBadRequest, errors.New(say(r, "Stunden fehlen", "hours missing")))
		return
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	hc, err := modules.ManualConfig(cfg, in.Client, in.Project)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	report := harvest.ReportData{TotalHours: in.Hours, PeriodFrom: from, PeriodTo: to, Reference: hc.SevDesk.ReferenceNum, Shared: hc.Shared}
	title := fmt.Sprintf("Rechnungsentwurf %s – %s, %.2f h", from.Format("02.01."), to.Format("02.01.2006"), in.Hours)
	s.start(w, "harvest-invoice", title, func() ([]jobs.File, error) {
		if err := harvest.CreateDraft(hc, &report); err != nil {
			return nil, err
		}
		id := ""
		if in.Client != "" && (in.Client != cfg.HarvestInvoice.ClientID || hc.Shared) {
			id = strings.Trim(in.Client+"-"+hc.SevDesk.ReferenceNum, "-")
		}
		ledger.RecordDraftFor(cfg, time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.Local), "", id)
		return nil, nil
	})
}

// ---------------------------------------------------------------------------
// Live view: a page a run hands over for a moment — Vodafone's login with a captcha
// ---------------------------------------------------------------------------

// liveState says whether a run asks for someone, and why: the page polls it.
func liveState(w http.ResponseWriter, r *http.Request) {
	reason := ""
	if modules.LiveView != nil {
		reason = modules.LiveView.Asking()
	}
	reply(w, map[string]any{"asking": reason != "", "reason": reason, "fill": modules.LiveView != nil && modules.LiveView.Fills()})
}

// liveShot is the page as it is now.
func liveShot(w http.ResponseWriter, r *http.Request) {
	if modules.LiveView == nil {
		fail(w, http.StatusNotFound, errors.New("no live view"))
		return
	}
	data, err := modules.LiveView.Shot()
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// liveClick clicks at a point of the live view.
func liveClick(w http.ResponseWriter, r *http.Request) {
	var in struct{ X, Y float64 }
	if read(w, r, &in) && liveOn(w) {
		done(w, modules.LiveView.Click(in.X, in.Y))
	}
}

// liveType types text into the live view.
func liveType(w http.ResponseWriter, r *http.Request) {
	var in struct{ Text string }
	if read(w, r, &in) && liveOn(w) {
		done(w, modules.LiveView.Type(in.Text))
	}
}

// liveKey presses a key in the live view: Enter, Tab, Backspace.
func liveKey(w http.ResponseWriter, r *http.Request) {
	var in struct{ Key string }
	if read(w, r, &in) && liveOn(w) {
		done(w, modules.LiveView.Key(in.Key))
	}
}

// liveScroll scrolls the live view at a point.
func liveScroll(w http.ResponseWriter, r *http.Request) {
	var in struct{ X, Y, DY float64 }
	if read(w, r, &in) && liveOn(w) {
		done(w, modules.LiveView.Scroll(in.X, in.Y, in.DY))
	}
}

// liveFill fills the stored password into the live view's field — never sent to the page.
func liveFill(w http.ResponseWriter, r *http.Request) {
	if liveOn(w) {
		log.Printf("Live view: stored password filled in")
		done(w, modules.LiveView.Fill())
	}
}

// liveClear empties the live view's focused field.
func liveClear(w http.ResponseWriter, r *http.Request) {
	if liveOn(w) {
		log.Printf("Live view: field cleared")
		done(w, modules.LiveView.Clear())
	}
}

// liveCancel gives up the run waiting on the live view.
func liveCancel(w http.ResponseWriter, r *http.Request) {
	if liveOn(w) {
		modules.LiveView.Cancel()
		done(w, nil)
	}
}

// liveOn says whether there is a live view; if not, the request is answered so.
func liveOn(w http.ResponseWriter) bool {
	if modules.LiveView == nil {
		fail(w, http.StatusNotFound, errors.New("no live view"))
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// Jobs
// ---------------------------------------------------------------------------

// start starts a run in the background and answers with it: the page follows its output.
func (s *server) start(w http.ResponseWriter, kind, title string, work jobs.Work) {
	job, err := s.jobs.Start(kind, title, work)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, job)
}

// listJobs is the last runs, newest first.
func (s *server) listJobs(w http.ResponseWriter, r *http.Request) { reply(w, s.jobs.List()) }

// clearJobs empties the run history.
func (s *server) clearJobs(w http.ResponseWriter, r *http.Request) {
	s.jobs.Clear()
	reply(w, map[string]bool{"ok": true})
}

// getJob is one run, with its output so far.
func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.jobs.Get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, errors.New("no such job"))
		return
	}
	reply(w, job)
}

// getFile is a PDF a run made, for download: kept until the server restarts.
func (s *server) getFile(w http.ResponseWriter, r *http.Request) {
	f, ok := s.jobs.File(r.PathValue("id"), r.PathValue("name"))
	if !ok {
		fail(w, http.StatusNotFound, errors.New("no such file: files are kept until the server restarts"))
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", f.Name))
	_, _ = w.Write(f.Data)
}

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

// secrets are the configuration's passwords: never sent to the page, and kept when it sends
// them back empty.
func secrets(cfg *config.Config) []*string {
	return []*string{
		&cfg.Mail.Password,
		&cfg.VodafoneInvoice.Password,
		new(string), // sevDesk's password for its pages, gone: the place kept, the page counts by it
		&cfg.HarvestInvoice.Harvest.Token,
		&cfg.Web.ProxyToken,
		&cfg.AmazonInvoice.Password,
		&cfg.Notify.Pushover.Token,
		&cfg.Notify.Pushover.User,
		&cfg.Paperless.Token,
		&cfg.Datev.ClientSecret,
		&cfg.Accounting.Sevdesk.Token,
	}
}

// getSettings is the configuration for the settings page: secrets left out, only whether each is
// set.
func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	set := make([]bool, 0, 4)
	for _, p := range secrets(cfg) {
		set = append(set, *p != "")
		*p = ""
	}
	// Who has a password, not the hashes.
	lg := map[string]bool{}
	for name := range cfg.Staff.Logins {
		lg[name] = true
	}
	cfg.Staff.Logins = nil
	// Who has an authenticator, not the secrets.
	totp := map[string]bool{}
	for name := range cfg.Staff.TOTP {
		totp[name] = true
	}
	cfg.Staff.TOTP = nil
	// Which further mailbox has a password, not the passwords.
	mailboxes := make([]bool, len(cfg.Mail.Mailboxes))
	for i := range cfg.Mail.Mailboxes {
		mailboxes[i] = cfg.Mail.Mailboxes[i].Password != ""
		cfg.Mail.Mailboxes[i].Password = ""
	}
	reply(w, map[string]any{"config": cfg, "secretsSet": set, "logins": lg, "totp": totp, "mailboxes": mailboxes, "path": s.configPath, "countries": travelexpense.Countries, "defaultSignature": config.DefaultSignature,
		// The tax adviser's default text by provider: the page shows the one for the provider chosen.
		"defaultAdvisorText": map[string]string{
			"sevdesk": closing.DefaultAdvisorText(&config.Config{}),
			"datev":   closing.DefaultAdvisorText(&config.Config{Accounting: config.AccountingConfig{Provider: config.ProviderDatevMail}}),
		}})
}

// putSettings saves the settings page's configuration: an empty secret keeps the one saved, new
// passwords are hashed.
func (s *server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in config.Config
	if !read(w, r, &in) {
		return
	}
	var token string
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		token = cookie.Value
	}
	done(w, s.change(func(cfg *config.Config) error {
		for i, p := range secrets(&in) {
			if *p == "" {
				*p = *secrets(cfg)[i]
			}
		}
		// DATEV's APIs are experimental: chosen only with the experimental features on.
		if in.Accounting.Provider == config.ProviderDatev && !in.Experimental && cfg.Accounting.Provider != config.ProviderDatev {
			return errors.New(say(r, "DATEV (API) ist experimentell: erst unter Einstellungen › Erweitert aktivieren", "DATEV (API) is experimental: enable it under Settings › Advanced first"))
		}
		// DATEV by mail: its addresses, mail addresses — the one for receipts needed.
		if in.DatevByMail() {
			dm := &in.Accounting.DatevMail
			dm.Incoming, dm.Outgoing = strings.TrimSpace(dm.Incoming), strings.TrimSpace(dm.Outgoing)
			if dm.Incoming == "" {
				return errors.New(say(r, "DATEV (E-Mail): die Adresse für Rechnungseingang fehlt", "DATEV (e-mail): the address for invoices received is missing"))
			}
			if dm.Outgoing == "" {
				return errors.New(say(r, "DATEV (E-Mail): die Adresse für Rechnungsausgang fehlt", "DATEV (e-mail): the address for invoices issued is missing"))
			}
			for _, a := range []string{dm.Incoming, dm.Outgoing} {
				if p, err := mail.ParseAddress(a); a != "" && (err != nil || p.Address != a) {
					return fmt.Errorf(say(r, "DATEV (E-Mail): %s ist keine Mail-Adresse", "DATEV (e-mail): %s is no mail address"), a)
				}
			}
		}
		// The Autobox: a mail address, if set.
		in.Accounting.Autobox = strings.TrimSpace(in.Accounting.Autobox)
		if a := in.Accounting.Autobox; a != "" {
			if p, err := mail.ParseAddress(a); err != nil || p.Address != a {
				return fmt.Errorf(say(r, "sevDesk: %s ist keine Mail-Adresse", "sevDesk: %s is no mail address"), a)
			}
		}
		// A copy to me wants my address.
		if (in.Accounting.ReceiptsCopy || in.UsesDatev() && (in.Accounting.InvoiceCopy == nil || *in.Accounting.InvoiceCopy)) && strings.TrimSpace(in.Company.Email) == "" {
			return errors.New(say(r, "Kopie an mich: erst unter Firma eine E-Mail eintragen", "Copy to me: enter an e-mail under Company first"))
		}
		// The file names' templates: each with what a name must say.
		if err := in.Naming.Check(); err != nil {
			return fmt.Errorf("%s: %w", say(r, "Dateinamen", "File names"), err)
		}
		// The projects: each with an id of its own; one with bookings not removed — archived.
		if err := checkProjects(r, cfg, &in); err != nil {
			return err
		}
		// Blocked days, assignments and the schedule are edited on their own pages.
		in.TravelExpense.Blocked, in.TravelExpense.Assignments = cfg.TravelExpense.Blocked, cfg.TravelExpense.Assignments
		in.Schedule = cfg.Schedule
		in.Web.Password = cfg.Web.Password
		// The logins kept, new passwords hashed into them, those to go gone — and with a new
		// password or none, the employee's other sessions ended: the caller's own stays.
		in.Staff.Logins = cfg.Staff.Logins
		// The authenticators are set up and removed on their own.
		in.Staff.TOTP = cfg.Staff.TOTP
		// The mail addresses logged in with: of employees there, each a mail address, none twice.
		emails := map[string]string{}
		seen := map[string]string{}
		for name, email := range in.Staff.Emails {
			email = strings.TrimSpace(email)
			if email == "" || !slices.Contains(in.Staff.Names, name) {
				continue
			}
			if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
				return fmt.Errorf(say(r, "die E-Mail von %s ist keine Mail-Adresse", "the email of %s is no mail address"), name)
			}
			if other, ok := seen[strings.ToLower(email)]; ok {
				return fmt.Errorf(say(r, "%s und %s haben dieselbe E-Mail", "%s and %s have the same email"), other, name)
			}
			seen[strings.ToLower(email)] = name
			emails[name] = email
		}
		in.Staff.Emails = emails
		if len(emails) == 0 {
			in.Staff.Emails = nil
		}
		if in.Staff.Logins == nil {
			in.Staff.Logins = map[string]string{}
		}
		for name, password := range in.Staff.Passwords {
			if password = strings.TrimSpace(password); password == "" || !slices.Contains(in.Staff.Names, name) {
				continue
			}
			if len(password) < 8 {
				return fmt.Errorf(say(r, "das Passwort für %s ist kürzer als 8 Zeichen", "the password for %s is shorter than 8 characters"), name)
			}
			hash, err := hashPassword(password)
			if err != nil {
				return err
			}
			in.Staff.Logins[name] = hash
			s.sessions.endFor(name, token)
		}
		for _, name := range in.Staff.NoLogin {
			delete(in.Staff.Logins, name)
			s.sessions.endFor(name, "")
		}
		// An employee removed takes their login with them: password, 2FA and sessions — else the
		// name of before still logged in from outside.
		for name := range in.Staff.Logins {
			if !slices.Contains(in.Staff.Names, name) {
				delete(in.Staff.Logins, name)
				s.sessions.endFor(name, "")
			}
		}
		for name := range in.Staff.TOTP {
			if !slices.Contains(in.Staff.Names, name) {
				delete(in.Staff.TOTP, name)
			}
		}
		in.Staff.Passwords, in.Staff.NoLogin = nil, nil
		// A further mailbox's password left empty: the one saved for that address.
		for i, m := range in.Mail.Mailboxes {
			if m.Password != "" {
				continue
			}
			for _, old := range cfg.Mail.Mailboxes {
				if strings.EqualFold(old.Username, m.Username) {
					in.Mail.Mailboxes[i].Password = old.Password
				}
			}
		}
		*cfg = in
		return nil
	}))
}

// moveOldPassword makes the page's one password of before, web.password, the selected
// employee's login — the first employee's without one selected — unless they have one already.
func moveOldPassword(cfg *config.Config) error {
	if cfg.Web.Password == "" || len(cfg.Staff.Names) == 0 {
		return nil
	}
	name := cfg.Staff.Current
	if name == "" {
		name = cfg.Staff.Names[0]
	}
	if cfg.Staff.Logins == nil {
		cfg.Staff.Logins = map[string]string{}
	}
	if cfg.Staff.Logins[name] == "" {
		hash, err := hashPassword(cfg.Web.Password)
		if err != nil {
			return err
		}
		cfg.Staff.Logins[name] = hash
		log.Printf("web.password is now the login of %s", name)
	}
	cfg.Web.Password = ""
	return nil
}

// change edits the configuration as written and saves it, unless edit fails.
func (s *server) change(edit func(*config.Config) error) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		return err
	}
	if err := edit(cfg); err != nil {
		return err
	}
	return config.SaveConfig(s.configPath, cfg)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// dateOrEmpty is a day as 2026-11-30; empty for none.
func dateOrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

// orEmpty is list, or an empty one for nil: [] in JSON, not null.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// read decodes a request's JSON body, a megabyte at most; false, the request answered with the
// error.
func read(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(into); err != nil {
		fail(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// reply answers with v as JSON.
func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// done answers {"ok": true}, or the error.
func done(w http.ResponseWriter, err error) {
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// fail answers with status and the error as JSON: {"error": "…"}.
func fail(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// lastJobs are the latest run of each job — one still running too, with running; else the last
// one done.
func (s *server) lastJobs(running bool) map[string]jobs.Job {
	last := map[string]jobs.Job{}
	for _, job := range s.jobs.List() {
		if _, seen := last[job.Kind]; !seen && (running || job.Status != "running") {
			last[job.Kind] = job
		}
	}
	return last
}

// remind looks over the month before now's, and tells of what it still waits for.
func (s *server) remind(cfg *config.Config, now time.Time) {
	month := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.Local)
	d, err := ledger.LedgerOf(cfg).Data()
	if err != nil {
		log.Printf("closing: %v", err)
		return
	}
	closing.RemindClosing(cfg, closing.Closing(cfg, d, month, s.lastJobs(false), now), month)
}

// getClosing is a month's books, source by source: ?month=2026-11, the current one without.
func (s *server) getClosing(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	now := time.Now()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	if m := r.URL.Query().Get("month"); m != "" {
		year, mon, err := modules.SlashMonth(m)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		month = time.Date(year, mon, 1, 0, 0, 0, 0, time.Local)
	}
	d, err := ledger.LedgerOf(cfg).Data()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	rows := closing.Closing(cfg, d, month, s.lastJobs(false), now)
	mail := closing.AdvisorMail(cfg, month)
	reply(w, map[string]any{
		"month":      month.Format("2006-01"),
		"rows":       rows,
		"state":      closing.ClosingState(rows),
		"closingDay": cfg.Notify.EffectiveClosingDay(),
		"notify":     notify.NotifyOn(cfg),
		"advisor":    map[string]any{"to": mail.To, "subject": mail.Subject, "text": mail.Text, "informed": d.Informed[month.Format("2006-01")], "zip": cfg.Archive.Enabled && cfg.Archive.Remote != ""},
	})
}

// closingFile is a receipt of the closing's, as the storage keeps it: to look at, inline, and
// to save from there. Only one the ledger lists, by its source and name — read with rclone from
// its month's folder; the customer invoice's from the folder for invoices first.
func (s *server) closingFile(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	source, name := r.URL.Query().Get("source"), r.URL.Query().Get("name")
	d, err := ledger.LedgerOf(cfg).Data()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	i := slices.IndexFunc(d.Docs, func(doc ledger.SentDoc) bool { return doc.Source == source && doc.Name == name })
	if i < 0 {
		http.Error(w, say(r, "Beleg nicht im Abschluss", "receipt not in the closing"), http.StatusNotFound)
		return
	}
	doc := d.Docs[i]
	file := doc.Name
	if doc.Filed != "" {
		file = doc.Filed
	}
	if strings.ContainsAny(file, `/\`) || !cfg.Archive.Enabled || cfg.Archive.Remote == "" {
		http.Error(w, say(r, "Keine Ablage, aus der er kommen könnte", "no storage to take it from"), http.StatusNotFound)
		return
	}
	folders := []string{cfg.Archive.Folder}
	if source == ledger.JobSources["harvest-invoice"] {
		folders = []string{cfg.Archive.InvoiceFolder, cfg.Archive.Folder}
	}
	for _, f := range folders {
		if strings.TrimSpace(f) == "" {
			continue
		}
		path := file
		if dir := ledger.ArchiveFolder(f, file, doc.At); dir != "" {
			path = dir + "/" + file
		}
		data, err := archive.ReadRemote(cfg.Archive, path)
		if err != nil {
			continue
		}
		kind := "application/pdf"
		switch strings.ToLower(filepath.Ext(file)) {
		case ".jpg", ".jpeg":
			kind = "image/jpeg"
		case ".png":
			kind = "image/png"
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", file))
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = w.Write(data)
		return
	}
	http.Error(w, say(r, "Nicht in der Ablage gefunden: "+file, "not found in the storage: "+file), http.StatusNotFound)
}

// closingNone says a month has nothing from a source — no customer invoice this month — or
// takes that back: not waited for at the closing, nor pushed as missing.
func (s *server) closingNone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
		Month  string `json:"month"` // 2026-11
		None   bool   `json:"none"`
	}
	if !read(w, r, &in) {
		return
	}
	month, err := time.ParseInLocation("2006-01", in.Month, time.Local)
	if err != nil || in.Source == "" {
		fail(w, http.StatusBadRequest, errors.New(say(r, "Quelle und Monat (2026-11) fehlen", "source and month (2026-11) missing")))
		return
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	done(w, ledger.LedgerOf(cfg).SetNone(in.Source, month, in.None))
}

// forgetSent takes a receipt out of the ledger: the next run may send it again.
func (s *server) forgetSent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
		ID     string `json:"id"` // its hash, or its name for one without
	}
	if !read(w, r, &in) {
		return
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	found, err := ledger.LedgerOf(cfg).Forget(in.Source, in.ID)
	switch {
	case errors.Is(err, ledger.ErrPrivate):
		fail(w, http.StatusConflict, errors.New(say(r, "als privat markiert – erst die Markierung aufheben", "marked private – take the mark off first")))
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	case !found:
		fail(w, http.StatusNotFound, errors.New(say(r, "nicht im Verzeichnis", "not in the ledger")))
	default:
		reply(w, map[string]bool{"ok": true})
	}
}

// privateSent marks a receipt as paid privately, or takes the mark off. Marked, it is never sent
// again and is left out of the tax adviser's zip; one still waiting for Paperless stays out of it.
func (s *server) privateSent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source  string `json:"source"`
		ID      string `json:"id"` // its hash, or its name for one without
		Private bool   `json:"private"`
	}
	if !read(w, r, &in) {
		return
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	doc, found, err := ledger.LedgerOf(cfg).SetPrivate(in.Source, in.ID, in.Private)
	switch {
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
		return
	case !found:
		fail(w, http.StatusNotFound, errors.New(say(r, "nicht im Verzeichnis", "not in the ledger")))
		return
	}
	// Out of Paperless too: still waiting there, it never goes; uploaded, it is deleted — now, or
	// once Paperless answers.
	waiting := false
	if cfg.Paperless.Enabled && cfg.Dir != "" {
		if in.Private {
			waiting = doc.Hash != "" && paperless.DropFromPaperless(cfg.Dir, doc.Hash)
			if err := paperless.QueuePaperlessDelete(cfg.Dir, filepath.Base(doc.Name)); err != nil {
				log.Printf("paperless: %v", err)
			}
			go paperless.FlushPaperless(cfg)
		} else {
			paperless.PaperlessMu.Lock()
			paperless.UnqueuePaperlessDelete(filepath.Join(cfg.Dir, paperless.PaperlessQueue), filepath.Base(doc.Name))
			paperless.PaperlessMu.Unlock()
		}
	}
	log.Printf("ledger: %s %s marked %s", doc.Source, doc.Name, map[bool]string{true: "private", false: "the company's again"}[in.Private])
	reply(w, map[string]bool{"ok": true, "paperlessDropped": waiting})
}

// testNotify sends a notification to see that they arrive, with the settings as saved.
func (s *server) testNotify(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if !notify.NotifyOn(cfg) {
		fail(w, http.StatusBadRequest, errors.New(say(r, "Pushover ist nicht eingerichtet: einschalten, Token und User-Key eintragen und speichern", "Pushover is not set up: switch it on, enter token and user key, and save")))
		return
	}
	if err := notify.Push(cfg, "feed-my-accounting: Test", "So kommen die Nachrichten an."); err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// proposals are the senders found last that send PDFs month by month and have no rule — none of
// those covered since by a rule or ignored, as the settings are saved. Taking one on, or ignoring
// it, is done on the page and saved with the rest.
func (s *server) proposals(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.ReadConfig(s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	var p modules.Proposed
	_ = jsonfile.Read(filepath.Join(filepath.Dir(s.configPath), modules.ProposalsFile), &p)
	rules := append(append([]mailreceipts.Rule{}, cfg.MailReceipts.Rules...), cfg.InvoiceMails.Rules...)
	open := []mailreceipts.Proposal{}
	for _, pr := range p.Proposals {
		if !mailreceipts.Known(pr.Domain, rules, cfg.MailReceipts.Ignored, nil) {
			open = append(open, pr)
		}
	}
	reply(w, map[string]any{"at": p.At, "proposals": open})
}

// scanProposals looks for new senders now, as a run of its own.
func (s *server) scanProposals(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig("", s.configPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.start(w, "mail-proposals", "Neue Absender suchen", func() ([]jobs.File, error) {
		_, err := modules.ScanProposals(cfg)
		return nil, err
	})
}

// zoneScript tells the page the server's time zone, so that it shows times as the schedule
// means them — 7:00 on a phone abroad too. A script of its own, as the page allows no inline one.
func zoneScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	zone, _ := json.Marshal(zoneName())
	fmt.Fprintf(w, "window.ZONE = %s;\n", zone)
}

// zoneName is the server's time zone as IANA names it, Europe/Berlin: from TZ, else from where
// /etc/localtime points; empty if neither says.
func zoneName() string {
	if tz := os.Getenv("TZ"); tz != "" && !strings.HasPrefix(tz, ":") {
		return tz
	}
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	if _, after, ok := strings.Cut(target, "zoneinfo/"); ok {
		return after
	}
	return ""
}

// bankBook books the bank's open transactions that a rule has, as the schedule's job does.
func (s *server) bankBook(w http.ResponseWriter, _ *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.start(w, "bank-bookings", "Buchungen anlegen", func() ([]jobs.File, error) {
		return nil, sevdesk.RunBank(cfg)
	})
}
