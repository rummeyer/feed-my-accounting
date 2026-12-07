package harvest

import "testing"

// The suggestion for the client by its name: not the first company, not one only like it.
func TestPickClient(t *testing.T) {
	list := []string{"Rechnungen", "Acme Holding GmbH\nKND.-Nr. 1002", "Acme GmbH\nKND.-Nr. 1001", "Globex AG\nKND.-Nr. 1003"}
	for name, want := range map[string]int{"Acme GmbH": 2, "acme  gmbh": 2, "Globex AG": 3, "Holding": 1} {
		if i, err := pickClient(list, name); err != nil || i != want {
			t.Errorf("%q: %d %v, want %d", name, i, err, want)
		}
	}
	for _, name := range []string{"Acme", "Initech GmbH", ""} {
		if i, err := pickClient(list, name); err == nil {
			t.Errorf("%q: picked %d", name, i)
		}
	}
	if _, err := pickClient([]string{"Acme GmbH\nKND 1", "Acme GmbH\nKND 2"}, "Acme GmbH"); err == nil {
		t.Error("twice: picked one")
	}
}
