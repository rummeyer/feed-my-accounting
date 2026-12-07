// Package jsonfile keeps the program's state files beside the configuration: JSON, readable by
// their owner only, never half written.
package jsonfile

import (
	"encoding/json"
	"errors"
	"os"
)

// Read reads the file at path into v. No file there: v stays as it is, and no error.
func Read(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// Write writes v to path, indented, readable by its owner only: by a file beside it renamed
// over it, so that a crash leaves the old one or the new, never half of one.
func Write(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
