package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The folder the configuration is in is known by its path, never written into it.
func TestDirNotSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &Config{Dir: "/somewhere/else"}
	cfg.Company.Name = "Muster GmbH"
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "dir:") {
		t.Errorf("dir saved:\n%s", data)
	}
	back, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if back.Dir != filepath.Dir(path) {
		t.Errorf("Dir %q, want %q", back.Dir, filepath.Dir(path))
	}
}
