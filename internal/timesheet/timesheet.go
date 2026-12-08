// Package timesheet keeps the time booked in Zeiterfassung: each booking a day, its start and end, the
// project and task, a note, and who booked it — beside the configuration, in
// feed-my-accounting-times.json. A week is locked by its person once done; a booking invoiced is
// locked too.
package timesheet

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"feed-my-accounting/internal/jsonfile"
)

// File is the bookings' file beside the configuration.
const File = "feed-my-accounting-times.json"

// Entry is a booking.
type Entry struct {
	ID      string `json:"id"`
	Date    string `json:"date"`  // 2026-12-01
	Start   string `json:"start"` // 07:00
	End     string `json:"end"`   // 13:00
	Project string `json:"project"`
	Task    string `json:"task,omitempty"`
	Notes   string `json:"notes,omitempty"`
	Person  string `json:"person"`
	Billed  string `json:"billed,omitempty"` // what invoiced it: the invoice's number, or "Entwurf 11/2026"
}

// Hours are the booking's hours, from its start to its end.
func (e Entry) Hours() float64 {
	s, err1 := minutes(e.Start)
	t, err2 := minutes(e.End)
	if err1 != nil || err2 != nil || t <= s {
		return 0
	}
	return float64(t-s) / 60
}

// Day is the booking's day.
func (e Entry) Day() time.Time {
	d, _ := time.ParseInLocation(time.DateOnly, e.Date, time.Local)
	return d
}

// Data is the file: the bookings, and the weeks locked by person — "2026-W49".
type Data struct {
	Entries []Entry             `json:"entries"`
	Locked  map[string][]string `json:"locked,omitempty"`
}

// Store is the bookings in their file.
type Store struct {
	path string
	mu   sync.Mutex
}

var (
	storesMu sync.Mutex
	stores   = map[string]*Store{}
)

// Of is the store beside the configuration in dir: one per file, so its lock holds.
func Of(dir string) *Store {
	path := filepath.Join(dir, File)
	storesMu.Lock()
	defer storesMu.Unlock()
	if s, ok := stores[path]; ok {
		return s
	}
	s := &Store{path: path}
	stores[path] = s
	return s
}

// Errors a change is refused with.
var (
	ErrLocked = errors.New("Woche abgeschlossen – erst wieder öffnen")
	ErrBilled = errors.New("schon abgerechnet")
)

// Data is the file as it is.
func (s *Store) Data() (Data, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

func (s *Store) read() (Data, error) {
	var d Data
	err := jsonfile.Read(s.path, &d)
	return d, err
}

func (s *Store) change(f func(*Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.read()
	if err != nil {
		return err
	}
	if err := f(&d); err != nil {
		return err
	}
	return jsonfile.Write(s.path, d)
}

// Week is the ISO week a day is in: "2026-W49".
func Week(t time.Time) string {
	y, w := t.ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w)
}

// Monday is the Monday of the ISO week "2026-W49".
func Monday(week string) (time.Time, error) {
	var y, w int
	if _, err := fmt.Sscanf(week, "%d-W%d", &y, &w); err != nil || w < 1 || w > 53 {
		return time.Time{}, fmt.Errorf("keine Woche: %q (2026-W49)", week)
	}
	// The 4th of January is always in week 1.
	jan4 := time.Date(y, 1, 4, 0, 0, 0, 0, time.Local)
	monday := jan4.AddDate(0, 0, -((int(jan4.Weekday()) + 6) % 7))
	return monday.AddDate(0, 0, (w-1)*7), nil
}

// IsLocked says whether a person's week is locked.
func (d Data) IsLocked(person, week string) bool { return slices.Contains(d.Locked[person], week) }

// check refuses a booking with a day, start and end not as they must be.
func check(e Entry) error {
	if _, err := time.ParseInLocation(time.DateOnly, e.Date, time.Local); err != nil {
		return fmt.Errorf("Datum: %q", e.Date)
	}
	s, err := minutes(e.Start)
	if err != nil {
		return fmt.Errorf("Von: %w", err)
	}
	t, err := minutes(e.End)
	if err != nil {
		return fmt.Errorf("Bis: %w", err)
	}
	if t <= s {
		return errors.New("Bis muss nach Von liegen")
	}
	if e.Project == "" {
		return errors.New("Projekt fehlt")
	}
	if e.Person == "" {
		return errors.New("Mitarbeiter fehlt")
	}
	return nil
}

// minutes reads "7:00", "07:30", "730" or "7" as minutes after midnight; "24:00" is the day's end.
func minutes(s string) (int, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ".", ":"))
	var h, m int
	switch {
	case strings.Contains(s, ":"):
		if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil {
			return 0, fmt.Errorf("keine Uhrzeit: %q", s)
		}
	case len(s) == 3 || len(s) == 4:
		if _, err := fmt.Sscanf(s, "%d", &h); err != nil {
			return 0, fmt.Errorf("keine Uhrzeit: %q", s)
		}
		h, m = h/100, h%100
	case len(s) == 1 || len(s) == 2:
		if _, err := fmt.Sscanf(s, "%d", &h); err != nil {
			return 0, fmt.Errorf("keine Uhrzeit: %q", s)
		}
	default:
		return 0, fmt.Errorf("keine Uhrzeit: %q", s)
	}
	if h < 0 || m < 0 || m > 59 || h > 24 || h == 24 && m > 0 {
		return 0, fmt.Errorf("keine Uhrzeit: %q", s)
	}
	return h*60 + m, nil
}

// Clock is a time as the file keeps it: "07:30".
func Clock(s string) string {
	m, err := minutes(s)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Add books e, its times as the file keeps them; the booking as kept.
func (s *Store) Add(e Entry) (Entry, error) {
	e.Start, e.End, e.Billed = Clock(e.Start), Clock(e.End), ""
	if err := check(e); err != nil {
		return Entry{}, err
	}
	e.ID = newID()
	return e, s.change(func(d *Data) error {
		if d.IsLocked(e.Person, Week(e.Day())) {
			return ErrLocked
		}
		d.Entries = append(d.Entries, e)
		return nil
	})
}

// Update changes the booking of e's id: not one invoiced, nor in a locked week — the one it was
// in, nor the one it moves to.
func (s *Store) Update(e Entry) (Entry, error) {
	e.Start, e.End = Clock(e.Start), Clock(e.End)
	if err := check(e); err != nil {
		return Entry{}, err
	}
	return e, s.change(func(d *Data) error {
		for i, old := range d.Entries {
			if old.ID != e.ID {
				continue
			}
			if old.Billed != "" {
				return ErrBilled
			}
			if d.IsLocked(old.Person, Week(old.Day())) || d.IsLocked(e.Person, Week(e.Day())) {
				return ErrLocked
			}
			e.Billed = ""
			d.Entries[i] = e
			return nil
		}
		return errors.New("Buchung nicht gefunden")
	})
}

// Delete takes a booking out: not one invoiced, nor in a locked week.
func (s *Store) Delete(id string) error {
	return s.change(func(d *Data) error {
		for i, old := range d.Entries {
			if old.ID != id {
				continue
			}
			if old.Billed != "" {
				return ErrBilled
			}
			if d.IsLocked(old.Person, Week(old.Day())) {
				return ErrLocked
			}
			d.Entries = slices.Delete(d.Entries, i, i+1)
			return nil
		}
		return errors.New("Buchung nicht gefunden")
	})
}

// SetLocked locks a person's week, or opens it again.
func (s *Store) SetLocked(person, week string, locked bool) error {
	if _, err := Monday(week); err != nil {
		return err
	}
	return s.change(func(d *Data) error {
		weeks := slices.DeleteFunc(d.Locked[person], func(w string) bool { return w == week })
		if locked {
			weeks = append(weeks, week)
			slices.Sort(weeks)
		}
		if d.Locked == nil {
			d.Locked = map[string][]string{}
		}
		if len(weeks) == 0 {
			delete(d.Locked, person)
		} else {
			d.Locked[person] = weeks
		}
		return nil
	})
}

// Between are the bookings from from to to, both days included, that keep says yes to: by day,
// then by start.
func (d Data) Between(from, to time.Time, keep func(Entry) bool) []Entry {
	lo, hi := from.Format(time.DateOnly), to.Format(time.DateOnly)
	var out []Entry
	for _, e := range d.Entries {
		if e.Date >= lo && e.Date <= hi && (keep == nil || keep(e)) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return strings.Compare(a.Date+a.Start, b.Date+b.Start) })
	return out
}

// MarkBilled notes the bookings of ids as invoiced by what: locked from then on.
func (s *Store) MarkBilled(ids []string, what string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.change(func(d *Data) error {
		for i := range d.Entries {
			if slices.Contains(ids, d.Entries[i].ID) && d.Entries[i].Billed == "" {
				d.Entries[i].Billed = what
			}
		}
		return nil
	})
}
