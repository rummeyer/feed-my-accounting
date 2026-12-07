package archive

import (
	"os"
	"path/filepath"
	"testing"

	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/email"
)

// fakeRclone puts an rclone on the PATH that does what the script says.
func fakeRclone(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "rclone"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A storage down: the copies wait, and go once it is back — what was filed meanwhile left out.
func TestCopiesWaitForTheStorage(t *testing.T) {
	cfg := &config.Config{Dir: t.TempDir(), Archive: config.ArchiveConfig{Enabled: true, Remote: "icloud", Folder: "Belege"}}
	files := []email.Attachment{
		{Filename: "12_2026_Rechnung_Apple_MX9.pdf", Data: []byte("apple")},
		{Filename: "12_2026_Rechnung_Strato_1.pdf", Data: []byte("strato")},
	}
	if err := queueForArchive(cfg.Dir, append(files, files[0])); err != nil {
		t.Fatal(err)
	}
	if n := Waiting(cfg.Dir); n != 2 {
		t.Fatalf("the same file twice is one: %d waiting", n)
	}

	fakeRclone(t, "echo 'Invalid global session' >&2; exit 1\n")
	if err := FlushArchive(cfg); err == nil {
		t.Error("storage down: said")
	}
	if n := Waiting(cfg.Dir); n != 2 {
		t.Fatalf("storage down: still waiting, %d", n)
	}

	copied := filepath.Join(t.TempDir(), "copied")
	fakeRclone(t, `case "$1" in
lsf) echo 12_2026_Rechnung_Strato_1.pdf ;;
copy) ls "$2" > `+copied+` ;;
esac
`)
	if err := FlushArchive(cfg); err != nil {
		t.Fatal(err)
	}
	if n := Waiting(cfg.Dir); n != 0 {
		t.Errorf("storage back: none waiting, %d", n)
	}
	got, _ := os.ReadFile(copied)
	if string(got) != "12_2026_Rechnung_Apple_MX9.pdf\n" {
		t.Errorf("copied %q: Apple's only, Strato's filed meanwhile", got)
	}
	if left, _ := os.ReadDir(filepath.Join(cfg.Dir, ArchiveQueue)); len(left) != 0 {
		t.Errorf("queue folders left: %v", left)
	}
}

// A work log or an invoice there under its former name is the same: not stored a second time.
func TestSameNumber(t *testing.T) {
	taken := map[string]bool{"11_2026_Rechnung_0203_WorkLog.pdf": true, "11_2026_Rechnung_0203.pdf": true}
	if got := sameNumber("11_2026_Rechnung_0203_Zeitnachweis.pdf", taken); got != "11_2026_Rechnung_0203_WorkLog.pdf" {
		t.Errorf("work log: %q", got)
	}
	if got := sameNumber("11_2026_Rechnung_0204_Zeitnachweis.pdf", taken); got != "" {
		t.Errorf("another number: %q", got)
	}
	if got := sameNumber("12_2026_Rechnung_0203_Zeitnachweis.pdf", taken); got != "" {
		t.Errorf("another month: %q", got)
	}
}
