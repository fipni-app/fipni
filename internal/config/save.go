package config

import (
	"os"
	"path/filepath"

	"github.com/fipni-app/fipni/internal/store"
)

// Save replaces config.json in the data folder all at once: the new settings go
// to a file of their own first, which then takes the old one's place. A crash
// or a full disk leaves the old file whole, never half of each. data must have
// been checked with Parse. Only a person's steps call it: "fipni setup apply"
// and the web page's Settings.
func Save(dir string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".config.json-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // nothing to remove once it has been renamed
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), filepath.Join(dir, FileName)); err != nil {
		return err
	}
	// Without this, a power cut just after could bring back the old file.
	return store.SyncFolder(dir)
}
