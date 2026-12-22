// Package settings is what the web page's Settings does: it shows the settings
// of config.json, changes them there, and has the running Fipni follow them at
// once. Only the person's web page and "fipni serve" use it. The code agents
// reach (REST, MCP, the front door and core) writes no files and never uses
// this package; tests in test/settings_test.go check both.
package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
)

// ErrNotSaved means the change was right, but config.json could not be written.
// Nothing changed then.
var ErrNotSaved = i18n.Err("err_settings_not_saved")

// Manager shows and changes the settings while Fipni runs.
type Manager struct {
	Dir     string // the data folder, where config.json is
	Service *core.Service
	// Follow has the parts of Fipni that keep settings of their own follow
	// new ones: the backup scheduler and the AI helper.
	Follow func(config.Config)
	// Backups makes "Backup now"'s backup; nil leaves backups out of the page.
	Backups *backup.Scheduler
	// Running ends when Fipni is asked to stop: what could go on for long, a
	// download or a test of the AI helper, ends with it. Nil never ends.
	Running context.Context
	Log     *slog.Logger

	mu        sync.Mutex // one change at a time
	backingUp sync.Mutex // one "Backup now" at a time
}

// Ending is Running, or a context that never ends if there is none.
func (m *Manager) Ending() context.Context {
	if m.Running == nil {
		return context.Background()
	}
	return m.Running
}

// Setting is a setting with what it is now.
type Setting struct {
	Field
	Value   string // the value in use, as it is typed
	Default string
	Changed bool // the value in use is not the default
	// Waiting: config.json holds another value, InFile, written by hand or by
	// "fipni setup apply" since Fipni started. It counts from the next start.
	Waiting bool
	InFile  string
}

// Change is one setting to change: to a value, as it is typed, or back to its
// default.
type Change struct {
	Name, Value string
	Reset       bool
}

// NeedsPassword says whether any of the changes asks for the web password.
func NeedsPassword(changes []Change) bool {
	for _, c := range changes {
		if f, ok := field(c.Name); ok && f.Password {
			return true
		}
	}
	return false
}

// List returns every setting. fileProblem is set when config.json cannot be
// read or has a mistake, made since Fipni started: Fipni goes on with the
// settings it has.
func (m *Manager) List() (all []Setting, fileProblem error) {
	inUse := raw(m.Service.Settings())
	defaults := raw(config.Default())
	file, fileProblem := config.Load(m.Dir)
	inFile := raw(file)
	for _, f := range Fields {
		s := Setting{Field: f, Value: m.shown(f, inUse), Default: m.shown(f, defaults),
			Changed: !bytes.Equal(inUse[f.Name], defaults[f.Name])}
		if fileProblem == nil && !bytes.Equal(inUse[f.Name], inFile[f.Name]) {
			s.Waiting, s.InFile = true, m.shown(f, inFile)
		}
		all = append(all, s)
	}
	return all, fileProblem
}

// Check says whether the changes could be made, changing nothing.
func (m *Manager) Check(changes []Change) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := m.plan(changes)
	return err
}

// Change makes the changes, all or none: in config.json, keeping everything
// else there as it is, and in the running Fipni at once. confirmed is nil unless
// the person gave the web password (or what stands in for it while none is set):
// without it, a change that asks for one is refused. It is asked, once it is this
// change's turn, whether that still holds; its error refuses the change. Change
// returns the names of the settings that are different now. With
// config.ErrUnsynced the change was made all the same, in both places.
func (m *Manager) Change(changes []Change, confirmed func() error) (changed []string, err error) {
	if NeedsPassword(changes) && confirmed == nil {
		return nil, i18n.Err("err_setting_password")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.plan(changes)
	if err == nil && confirmed != nil {
		err = confirmed()
	}
	if err != nil {
		return nil, err
	}
	var unsynced error
	if p.file != nil {
		err := config.Save(m.Dir, p.file)
		if errors.Is(err, config.ErrUnsynced) {
			// The new file is there, so what is in use has to follow it.
			unsynced = err
		} else if err != nil {
			return nil, i18n.Err("err_pair", ErrNotSaved, err)
		}
	}
	if len(p.changed) == 0 {
		return nil, unsynced
	}
	m.Service.UseSettings(p.inUse)
	if m.Follow != nil {
		m.Follow(p.inUse)
	}
	// The names only: agents can read the activity log, and a value can be an
	// address on the person's network.
	if err := m.Service.PersonLog("settings_changed", strings.Join(p.changed, ", ")); err != nil {
		m.Log.Error("could not write a change of settings to the activity log", "settings", p.changed, "error", err)
	}
	return p.changed, unsynced
}

// plan is what a change would do.
type plan struct {
	file    []byte        // config.json afterwards; nil if it stays as it is
	inUse   config.Config // the settings in use afterwards
	changed []string      // the settings whose value in use changes
}

// plan works out a change without making it. Both config.json and the
// settings in use must be right afterwards, by the checks made when Fipni
// starts. They can differ: what was written in the file since the start counts
// from the next one.
func (m *Manager) plan(changes []Change) (plan, error) {
	var none plan
	values := map[string]json.RawMessage{}
	for _, c := range changes {
		f, ok := field(c.Name)
		switch {
		case !ok:
			return none, i18n.Err("err_setting_unknown", c.Name)
		case f.ReadOnly:
			return none, i18n.Err("err_setting_read_only", c.Name)
		case c.Reset:
			values[f.Name] = nil // taken out of the file, so that the default applies
			continue
		}
		value, err := f.read(c.Value)
		if err != nil {
			return none, err
		}
		values[f.Name] = value
	}

	old, err := os.ReadFile(filepath.Join(m.Dir, config.FileName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return none, i18n.Err("err_settings_file", err)
	}
	inFile := map[string]json.RawMessage{}
	if err == nil {
		// A file with a mistake is the person's to correct: what was meant is
		// not guessed at, nor written over.
		if _, err := config.Parse(old); err != nil {
			return none, i18n.Err("err_settings_file", err)
		}
		if err := json.Unmarshal(old, &inFile); err != nil {
			return none, i18n.Err("err_settings_file", err)
		}
	}
	before := raw(m.Service.Settings())
	inUse := raw(m.Service.Settings())
	fileChanges := false
	for name, value := range values {
		fileChanges = put(inFile, name, value) || fileChanges
		put(inUse, name, value)
	}

	var p plan
	file, err := json.MarshalIndent(inFile, "", "  ")
	if err != nil {
		return none, err
	}
	file = append(file, '\n')
	if _, err := config.Parse(file); err != nil {
		return none, err
	}
	if fileChanges {
		p.file = file
	}
	all, err := json.Marshal(inUse)
	if err != nil {
		return none, err
	}
	if p.inUse, err = config.Parse(all); err != nil {
		return none, err
	}
	after := raw(p.inUse)
	for _, f := range Fields {
		if !bytes.Equal(before[f.Name], after[f.Name]) {
			p.changed = append(p.changed, f.Name)
		}
	}
	return p, nil
}

// put sets a setting in the settings of a file, or takes it out when value is
// nil, and says whether that changed anything. A file may spell a name with
// capitals (Go reads "Backup_Keep" as backup_keep), so every spelling goes.
func put(settings map[string]json.RawMessage, name string, value json.RawMessage) (changed bool) {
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

// raw are a configuration's settings by name, each as it is in JSON.
func raw(c config.Config) map[string]json.RawMessage {
	if len(c.TrustedProxies) == 0 {
		c.TrustedProxies = nil // an empty list is the same as none
	}
	if len(c.NetworkNames) == 0 {
		c.NetworkNames = nil
	}
	out := map[string]json.RawMessage{}
	data, err := json.Marshal(c)
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		panic(err) // cannot happen: a Config is numbers, texts and lists of texts
	}
	return out
}

// read turns what was typed into the value config.json holds.
func (f Field) read(typed string) (json.RawMessage, error) {
	typed = strings.TrimSpace(typed)
	switch f.Kind {
	case Number:
		n, err := strconv.Atoi(typed)
		if err != nil {
			return nil, i18n.Err("err_setting_number", f.Name)
		}
		return json.Marshal(n)
	case YesNo:
		if typed != "yes" && typed != "no" {
			return nil, i18n.Err("err_setting_yes_no", f.Name)
		}
		return json.Marshal(typed == "yes")
	case List:
		items := strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
		if items == nil {
			items = []string{}
		}
		return json.Marshal(items)
	}
	return json.Marshal(typed)
}

// shown is a setting's value as it is typed. The backup folder is shown as the
// folder it stands for: empty means the one next to the data folder.
func (m *Manager) shown(f Field, settings map[string]json.RawMessage) string {
	value := settings[f.Name]
	switch f.Kind {
	case Number:
		return string(value)
	case YesNo:
		if string(value) == "true" {
			return "yes"
		}
		return "no"
	case List:
		var items []string
		json.Unmarshal(value, &items) // raw made it from a list
		return strings.Join(items, ", ")
	}
	var text string
	json.Unmarshal(value, &text) // raw made it from a text
	if f.Name == "backup_dir" {
		if folder, err := (config.Config{BackupDir: text}).BackupFolder(m.Dir); err == nil {
			return folder
		}
	}
	return text
}
