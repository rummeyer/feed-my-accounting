package pdfdoc

import (
	"bytes"
	"testing"

	"github.com/go-pdf/fpdf"
)

// A page with its setup; Keep goes on a new page only when the room left is too little.
func TestDoc(t *testing.T) {
	set := false
	d := New(func(*fpdf.Fpdf) { set = true })
	if !set || d.PageNo() != 1 {
		t.Fatalf("setup %v, page %d", set, d.PageNo())
	}
	room := d.Room()
	if room <= 0 {
		t.Fatalf("room %v", room)
	}
	d.Keep(room - 1)
	if d.PageNo() != 1 {
		t.Error("enough room: new page")
	}
	d.Keep(room + 1)
	if d.PageNo() != 2 {
		t.Error("too little room: no new page")
	}
	b, err := d.Bytes()
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF")) {
		t.Errorf("%v %q", err, b[:min(len(b), 8)])
	}
}
