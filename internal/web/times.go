package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/timesheet"
)

// timesWeek is a week on Zeiten for one person: its bookings, whether it is locked, and the
// projects to book on.
func (s *server) getTimes(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	week := r.URL.Query().Get("week")
	if week == "" {
		week = timesheet.Week(time.Now())
	}
	monday, err := timesheet.Monday(week)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	person, err := timesPerson(r, cfg, r.URL.Query().Get("person"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	d, err := timesheet.Of(cfg.Dir).Data()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	type entry struct {
		timesheet.Entry
		Hours float64 `json:"hours"`
	}
	entries := []entry{}
	for _, e := range d.Between(monday, monday.AddDate(0, 0, 6), func(e timesheet.Entry) bool { return e.Person == person }) {
		entries = append(entries, entry{e, e.Hours()})
	}
	type project struct {
		ID       string   `json:"id"`
		Title    string   `json:"title"`
		Client   string   `json:"client"`
		Tasks    []string `json:"tasks"`
		Archived bool     `json:"archived"`
	}
	projects := []project{}
	for _, p := range cfg.Projects {
		c, _ := cfg.ClientByID(p.Client)
		tasks := p.Tasks
		if tasks == nil {
			tasks = []string{}
		}
		projects = append(projects, project{p.ID, p.Title(), c.Name, tasks, p.Archived})
	}
	people := cfg.Staff.Names
	if people == nil {
		people = []string{}
	}
	reply(w, map[string]any{
		"week": week, "monday": monday.Format(time.DateOnly), "person": person, "people": people,
		"locked": d.IsLocked(person, week), "entries": entries, "projects": projects,
		"source": cfg.HarvestInvoice.Source,
	})
}

// timesPerson is the person asked for, one of the employees; empty, the current one.
func timesPerson(r *http.Request, cfg *config.Config, person string) (string, error) {
	person = strings.TrimSpace(person)
	if person == "" {
		person = cfg.Staff.Current
	}
	if person == "" || !slices.Contains(cfg.Staff.Names, person) {
		return "", errors.New(say(r, "erst unter Einstellungen › Firma einen Mitarbeiter eintragen", "enter an employee under Settings › Company first"))
	}
	return person, nil
}

// timesEntry reads a booking from the request: its person one of the employees, its project
// one there is and not archived — kept as it was for a booking changed on one since archived.
func (s *server) timesEntry(w http.ResponseWriter, r *http.Request) (*config.Config, timesheet.Entry, bool) {
	var e timesheet.Entry
	if !read(w, r, &e) {
		return nil, e, false
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return nil, e, false
	}
	if e.Person, err = timesPerson(r, cfg, e.Person); err != nil {
		fail(w, http.StatusBadRequest, err)
		return nil, e, false
	}
	if _, ok := cfg.ProjectByID(e.Project); !ok {
		fail(w, http.StatusBadRequest, errors.New(say(r, "Projekt fehlt", "project missing")))
		return nil, e, false
	}
	e.Notes, e.Task = strings.TrimSpace(e.Notes), strings.TrimSpace(e.Task)
	return cfg, e, true
}

func (s *server) addTime(w http.ResponseWriter, r *http.Request) {
	cfg, e, ok := s.timesEntry(w, r)
	if !ok {
		return
	}
	if p, _ := cfg.ProjectByID(e.Project); p.Archived {
		fail(w, http.StatusBadRequest, errors.New(say(r, "Projekt archiviert", "project archived")))
		return
	}
	added, err := timesheet.Of(cfg.Dir).Add(e)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, added)
}

func (s *server) putTime(w http.ResponseWriter, r *http.Request) {
	cfg, e, ok := s.timesEntry(w, r)
	if !ok {
		return
	}
	e.ID = r.PathValue("id")
	changed, err := timesheet.Of(cfg.Dir).Update(e)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, changed)
}

func (s *server) deleteTime(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	done(w, timesheet.Of(cfg.Dir).Delete(r.PathValue("id")))
}

// lockTimes locks a person's week, or opens it again.
func (s *server) lockTimes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Person string `json:"person"`
		Week   string `json:"week"`
		Locked bool   `json:"locked"`
	}
	if !read(w, r, &in) {
		return
	}
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	person, err := timesPerson(r, cfg, in.Person)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	done(w, timesheet.Of(cfg.Dir).SetLocked(person, in.Week, in.Locked))
}

// checkProjects gives a new project its id and refuses one removed that has bookings: archived
// it stays, its bookings with it.
func checkProjects(r *http.Request, old, in *config.Config) error {
	ids := map[string]bool{}
	for i := range in.Projects {
		p := &in.Projects[i]
		p.Name, p.Code, p.Client = strings.TrimSpace(p.Name), strings.TrimSpace(p.Code), strings.TrimSpace(p.Client)
		for p.ID == "" || ids[p.ID] {
			b := make([]byte, 4)
			_, _ = rand.Read(b)
			p.ID = "p" + hex.EncodeToString(b)
		}
		ids[p.ID] = true
		if p.Name == "" {
			return errors.New(say(r, "Projekt ohne Namen", "project without a name"))
		}
	}
	if old.Dir == "" {
		return nil
	}
	d, err := timesheet.Of(old.Dir).Data()
	if err != nil {
		return err
	}
	for _, p := range old.Projects {
		if ids[p.ID] {
			continue
		}
		if slices.ContainsFunc(d.Entries, func(e timesheet.Entry) bool { return e.Project == p.ID }) {
			return errors.New(say(r, "Projekt "+p.Title()+" hat Buchungen: archivieren statt entfernen", "project "+p.Title()+" has bookings: archive it rather than remove it"))
		}
	}
	return nil
}
