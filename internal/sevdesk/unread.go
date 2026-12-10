package sevdesk

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/jsonfile"
)

// Unread is a receipt mailed to the Autobox although its sender has a booking account: its
// layout not known, or its sums not adding up — Vodafone's new mobile invoice (10.12.2026),
// say. Shown with a warning on Receipts until it is sent again and booked, or dismissed.
type Unread struct {
	Name   string    `json:"name"`
	Source string    `json:"source"` // the vendor: Vodafone, Apple, a further sender's rule
	At     time.Time `json:"at"`
}

// unreadFile is kept beside the configuration.
const unreadFile = "feed-my-accounting-unread.json"

var unreadMu sync.Mutex

func unreadPath(cfg *config.Config) string {
	if cfg.Dir == "" {
		return ""
	}
	return filepath.Join(cfg.Dir, unreadFile)
}

// Unreads are the receipts not read, oldest first.
func Unreads(cfg *config.Config) []Unread {
	unreadMu.Lock()
	defer unreadMu.Unlock()
	return readUnread(cfg)
}

func readUnread(cfg *config.Config) []Unread {
	var list []Unread
	if path := unreadPath(cfg); path != "" {
		_ = jsonfile.Read(path, &list)
	}
	return list
}

// change rewrites the list by edit, under the lock.
func changeUnread(cfg *config.Config, edit func([]Unread) []Unread) {
	path := unreadPath(cfg)
	if path == "" {
		return
	}
	unreadMu.Lock()
	defer unreadMu.Unlock()
	_ = jsonfile.Write(path, edit(readUnread(cfg)))
}

// noteUnread notes a receipt not read, once by its name; the last twenty kept.
func noteUnread(cfg *config.Config, source, name string, at time.Time) {
	changeUnread(cfg, func(list []Unread) []Unread {
		list = without(list, name)
		list = append(list, Unread{Name: name, Source: source, At: at})
		if len(list) > 20 {
			list = list[len(list)-20:]
		}
		return list
	})
}

// DismissUnread takes a receipt off the list: checked in sevDesk, or booked by hand.
func DismissUnread(cfg *config.Config, name string) {
	changeUnread(cfg, func(list []Unread) []Unread { return without(list, name) })
}

// without is the list but the receipt of that name, its case aside: a name once written
// "mobilfunk" is the same receipt as "Mobilfunk".
func without(list []Unread, name string) []Unread {
	out := list[:0]
	for _, u := range list {
		if !strings.EqualFold(u.Name, name) {
			out = append(out, u)
		}
	}
	return out
}

// hasAccount says whether the vendor's receipts have a booking account: are meant to be booked
// by the API, not mailed — Vodafone's by either of its kinds.
func hasAccount(cfg *config.Config, vendor string) bool {
	set := accounts(cfg)
	if vendor == "Vodafone" {
		return set[KindVodafoneMobile] != "" || set[KindVodafoneCable] != ""
	}
	return set[vendor] != ""
}
