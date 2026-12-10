package web

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/timesheet"
)

// timesWeek is a week in Zeiterfassung for one person: its bookings, whether it is locked, and the
// projects to book on.
func (s *server) getTimes(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// The week asked for, or the one of a day given — today without either.
	week := r.URL.Query().Get("week")
	if week == "" {
		day, err := time.ParseInLocation(time.DateOnly, r.URL.Query().Get("day"), time.Local)
		if err != nil {
			day = time.Now()
		}
		week = timesheet.Week(day)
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
	// open: the first week from there on not locked yet, as the page opens on — the week to book.
	for n := 0; r.URL.Query().Get("open") != "" && d.IsLocked(person, week) && n < 520; n++ {
		monday = monday.AddDate(0, 0, 7)
		week = timesheet.Week(monday)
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
			p.ID = "p" + timesheet.NewID()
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

// projectSums is each project's hours booked, all time, and of them the hours invoiced: the list
// in Zeiterfassung › Projekte.
func (s *server) getProjects(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	d, err := timesheet.Of(cfg.Dir).Data()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	type sum struct {
		Hours  float64 `json:"hours"`
		Billed float64 `json:"billed"`
	}
	sums := map[string]*sum{}
	for _, p := range cfg.Projects {
		sums[p.ID] = &sum{}
	}
	for _, e := range d.Entries {
		if s := sums[e.Project]; s != nil {
			s.Hours += e.Hours()
			if e.Billed != "" {
				s.Billed += e.Hours()
			}
		}
	}
	reply(w, sums)
}

// getProject is a project's report, as Harvest's project page: the hours in the range asked
// for — all, this year, this month, last month — by task and by person, invoiced and not, and
// week by week since its first booking for the budget's progress.
func (s *server) getProject(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.config()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	p, ok := cfg.ProjectByID(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, errors.New(say(r, "Projekt nicht gefunden", "project not found")))
		return
	}
	d, err := timesheet.Of(cfg.Dir).Data()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	now := time.Now()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	from, to := "", "9999"
	switch r.URL.Query().Get("range") {
	case "year":
		from, to = fmt.Sprintf("%d-01-01", now.Year()), fmt.Sprintf("%d-12-31", now.Year())
	case "month":
		from, to = first.Format(time.DateOnly), first.AddDate(0, 1, -1).Format(time.DateOnly)
	case "lastmonth":
		from, to = first.AddDate(0, -1, 0).Format(time.DateOnly), first.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	type part struct {
		Name   string  `json:"name"`
		Hours  float64 `json:"hours"`
		Billed float64 `json:"billed"`
	}
	add := func(parts []part, name string, h float64, billed bool) []part {
		i := slices.IndexFunc(parts, func(x part) bool { return x.Name == name })
		if i < 0 {
			parts, i = append(parts, part{Name: name}), len(parts)
		}
		parts[i].Hours += h
		if billed {
			parts[i].Billed += h
		}
		return parts
	}
	tasks, people := []part{}, []part{}
	var hours, billed, all float64
	weekly := map[string]float64{}
	for _, e := range d.Entries {
		if e.Project != p.ID {
			continue
		}
		h := e.Hours()
		all += h
		weekly[timesheet.Week(e.Day())] += h
		if e.Date < from || e.Date > to {
			continue
		}
		hours += h
		if e.Billed != "" {
			billed += h
		}
		tasks = add(tasks, cmp.Or(e.Task, "—"), h, e.Billed != "")
		people = add(people, e.Person, h, e.Billed != "")
	}
	byHours := func(a, b part) int { return cmp.Compare(b.Hours, a.Hours) }
	slices.SortFunc(tasks, byHours)
	slices.SortFunc(people, byHours)
	// The weeks from the first booked, or the project's start, to the last, or today: each with
	// the hours up to its end.
	type week struct {
		Week     string  `json:"week"`
		Thursday string  `json:"thursday"` // the day that says the week's month, as ISO weeks go
		Hours    float64 `json:"hours"`
		Total    float64 `json:"total"`
	}
	weeks := []week{}
	if len(weekly) > 0 {
		keys := slices.Sorted(maps.Keys(weekly))
		start, _ := timesheet.Monday(keys[0])
		if t, err := time.ParseInLocation(time.DateOnly, p.From, time.Local); err == nil && t.Before(start) {
			start, _ = timesheet.Monday(timesheet.Week(t))
		}
		end, _ := timesheet.Monday(keys[len(keys)-1])
		if t, _ := timesheet.Monday(timesheet.Week(now)); t.After(end) {
			if pt, err := time.ParseInLocation(time.DateOnly, p.To, time.Local); err != nil || !pt.Before(t) {
				end = t
			}
		}
		total := 0.0
		for m := start; !m.After(end) && len(weeks) < 260; m = m.AddDate(0, 0, 7) {
			k := timesheet.Week(m)
			total += weekly[k]
			weeks = append(weeks, week{k, m.AddDate(0, 0, 3).Format(time.DateOnly), weekly[k], total})
		}
	}
	c, _ := cfg.ClientByID(p.Client)
	reply(w, map[string]any{
		"id": p.ID, "title": p.Title(), "client": c.Name, "budget": p.Budget, "from": p.From, "to": p.To,
		"orderRef": p.OrderRef, "rate": p.Rate, "archived": p.Archived,
		"hours": hours, "billed": billed, "all": all,
		"invoiced": billed * p.Rate, "uninvoiced": (hours - billed) * p.Rate,
		"tasks": tasks, "people": people, "weeks": weeks,
	})
}
