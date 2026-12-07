package modules

import (
	"testing"
	"time"
)

// A month as the page sends it: M/YYYY; empty, the current one; anything else, an error.
func TestSlashMonth(t *testing.T) {
	for in, want := range map[string][2]int{"1/2026": {2026, 1}, "01/2026": {2026, 1}, "12/2025": {2025, 12}, "9/2099": {2099, 9}} {
		year, month, err := SlashMonth(in)
		if err != nil || year != want[0] || int(month) != want[1] {
			t.Errorf("%q: %d/%d %v", in, month, year, err)
		}
	}
	now := time.Now()
	if year, month, err := SlashMonth(" "); err != nil || year != now.Year() || month != now.Month() {
		t.Errorf("empty: %d/%d %v", month, year, err)
	}
	for _, bad := range []string{"3", "2026/3", "13/2026", "0/2026", "3/26", "3/1999", "abc", "3-2026"} {
		if _, _, err := SlashMonth(bad); err == nil {
			t.Errorf("%q passed", bad)
		}
	}
}
