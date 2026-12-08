package timesheet

import (
	"errors"
	"testing"
	"time"
)

func TestWeeks(t *testing.T) {
	d := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	if w := Week(d); w != "2026-W49" {
		t.Errorf("week %s", w)
	}
	m, err := Monday("2026-W49")
	if err != nil || m.Format(time.DateOnly) != "2026-11-30" {
		t.Errorf("monday %s %v", m, err)
	}
	if m, _ := Monday("2027-W01"); m.Format(time.DateOnly) != "2027-01-04" {
		t.Errorf("2027-W01 monday %s", m)
	}
}

func TestClock(t *testing.T) {
	for in, want := range map[string]string{"7": "07:00", "7:30": "07:30", "730": "07:30", "1330": "13:30", "8.15": "08:15", "24:00": "24:00"} {
		if got := Clock(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	if _, err := minutes("25:00"); err == nil {
		t.Error("25:00 taken")
	}
}

func TestBookLockBill(t *testing.T) {
	s := Of(t.TempDir())
	e, err := s.Add(Entry{Date: "2026-12-01", Start: "7", End: "13", Project: "p1", Task: "Dokumentation", Person: "Max"})
	if err != nil || e.Hours() != 6 || e.Start != "07:00" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := s.Add(Entry{Date: "2026-12-01", Start: "13", End: "12", Project: "p1", Person: "Max"}); err == nil {
		t.Error("end before start taken")
	}
	if err := s.SetLocked("Max", "2026-W49", true); err != nil {
		t.Fatal(err)
	}
	e.End = "14:00"
	if _, err := s.Update(e); !errors.Is(err, ErrLocked) {
		t.Errorf("locked week changed: %v", err)
	}
	if _, err := s.Add(Entry{Date: "2026-12-02", Start: "7", End: "8", Project: "p1", Person: "Max"}); !errors.Is(err, ErrLocked) {
		t.Errorf("booked into a locked week: %v", err)
	}
	if _, err := s.Add(Entry{Date: "2026-12-02", Start: "7", End: "8", Project: "p1", Person: "Erika"}); err != nil {
		t.Errorf("another's week is not locked: %v", err)
	}
	_ = s.SetLocked("Max", "2026-W49", false)
	if err := s.MarkBilled(map[string]bool{e.ID: true}, "0204"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(e.ID); !errors.Is(err, ErrBilled) {
		t.Errorf("billed deleted: %v", err)
	}
	d, _ := s.Data()
	got := d.Between(time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local), time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local), func(e Entry) bool { return e.Person == "Max" })
	if len(got) != 1 || got[0].Billed != "0204" {
		t.Errorf("%+v", got)
	}
}
