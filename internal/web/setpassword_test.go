package web

import (
	"path/filepath"
	"testing"

	"feed-my-accounting/internal/config"

	"golang.org/x/crypto/bcrypt"
)

// A new password from the terminal: for an employee known, 8 characters at least, kept hashed.
func TestSetPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{}
	cfg.Staff.Names = []string{"Max Mustermann"}
	if err := config.SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	if SetPassword(path, "Erika Muster", "long enough") == nil {
		t.Error("set for someone not an employee")
	}
	if SetPassword(path, "Max Mustermann", "short") == nil {
		t.Error("a short one taken")
	}
	if err := SetPassword(path, "Max Mustermann", "long enough"); err != nil {
		t.Fatal(err)
	}
	back, err := config.ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(back.Staff.Logins["Max Mustermann"]), []byte("long enough")) != nil {
		t.Error("not kept, or not hashed")
	}
}
