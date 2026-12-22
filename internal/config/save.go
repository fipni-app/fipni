package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// Raw are the settings written in data, the contents of a config.json, by name and
// each as it is there, for a change that keeps the others. It checks data as Parse
// does. A name may be written with capitals (Go reads "Backup_Keep" as
// backup_keep), but not twice: only the last one counts then, and writing the file
// again could make it the other one, so that is the person's to correct.
func Raw(data []byte) (map[string]json.RawMessage, error) {
	if _, err := Parse(data); err != nil {
		return nil, err
	}
	settings := map[string]json.RawMessage{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start == nil { // null: no settings
		return settings, err
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, _ := key.(string)
		for other := range settings {
			if strings.EqualFold(other, name) {
				return nil, i18n.Err("err_config_twice", name)
			}
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		settings[name] = value
	}
	return settings, nil
}

// Put sets a setting in what Raw returned, or takes it out when value is nil, and
// says whether that changed anything. However the name was written there, it is
// written in small letters afterwards.
func Put(settings map[string]json.RawMessage, name string, value json.RawMessage) (changed bool) {
	for key, old := range settings {
		if strings.EqualFold(key, name) && (key != name || !bytes.Equal(old, value)) {
			delete(settings, key)
			changed = true
		}
	}
	if value != nil {
		if _, there := settings[name]; !there {
			settings[name] = value
			changed = true
		}
	}
	return changed
}

// ErrUnsynced means that Save did put the new file in place, but the disk did not
// confirm it: a power cut soon after could still bring back the old one.
var ErrUnsynced = i18n.Err("err_config_unsynced")

// Save replaces config.json in the data folder all at once: the new settings go
// to a file of their own first, which then takes the old one's place. A crash
// or a full disk leaves the old file whole, never half of each. After any error
// but ErrUnsynced the old file is still there; after that one, the new file is.
// data must have been checked with Parse. Only a person's steps call it: "fipni
// setup apply" and the web page's Settings.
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
	if err := store.SyncFolder(dir); err != nil {
		return i18n.Err("err_pair", ErrUnsynced, err)
	}
	return nil
}
