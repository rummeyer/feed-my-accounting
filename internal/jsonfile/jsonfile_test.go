package jsonfile

import (
	"os"
	"path/filepath"
	"testing"
)

// Written and read back; none there, nothing read and no error; no file left beside it; the
// owner's only.
func TestWriteRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	got := map[string]int{"kept": 1}
	if err := Read(path, &got); err != nil || got["kept"] != 1 {
		t.Fatalf("none there: %v %v", got, err)
	}
	if err := Write(path, map[string]int{"a": 2}); err != nil {
		t.Fatal(err)
	}
	var back map[string]int
	if err := Read(path, &back); err != nil || back["a"] != 2 {
		t.Fatalf("read back: %v %v", back, err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Error("the temporary file left")
	}
	os.WriteFile(path, []byte("{broken"), 0o600)
	if Read(path, &back) == nil {
		t.Error("a broken file read without an error")
	}
}
