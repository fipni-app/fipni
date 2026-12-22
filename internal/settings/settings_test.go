package settings

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

type install struct {
	*Manager
	t        *testing.T
	store    *store.Store
	followed []config.Config // what Follow was given
}

// open starts an install whose config.json holds file ("" for none).
func open(t *testing.T, file string) *install {
	t.Helper()
	dir := t.TempDir()
	in := &install{t: t}
	if file != "" {
		in.Manager = &Manager{Dir: dir}
		in.write(file)
	}
	loaded, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if in.store, err = store.Open(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.store.Close() })
	in.Manager = &Manager{Dir: dir, Service: core.New(in.store, loaded), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Follow: func(c config.Config) { in.followed = append(in.followed, c) }}
	return in
}

func (in *install) write(file string) {
	in.t.Helper()
	if err := os.WriteFile(filepath.Join(in.Dir, "config.json"), []byte(file), 0o600); err != nil {
		in.t.Fatal(err)
	}
}

// file is config.json as it is; "" if there is none.
func (in *install) file() string {
	in.t.Helper()
	data, err := os.ReadFile(filepath.Join(in.Dir, "config.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		in.t.Fatal(err)
	}
	return string(data)
}

func (in *install) setting(name string) Setting {
	in.t.Helper()
	all, _ := in.List()
	for _, s := range all {
		if s.Name == name {
			return s
		}
	}
	in.t.Fatalf("no setting %s", name)
	return Setting{}
}

func (in *install) change(confirmed bool, changes ...Change) []string {
	in.t.Helper()
	var holds func() error
	if confirmed {
		holds = yes
	}
	changed, err := in.Change(changes, holds)
	if err != nil {
		in.t.Fatalf("%v: %v", changes, err)
	}
	return changed
}

// yes is a confirmation that still holds.
func yes() error { return nil }

func set(name, value string) Change { return Change{Name: name, Value: value} }
func reset(name string) Change      { return Change{Name: name, Reset: true} }

// Every setting of config.json is on the page, once, with its texts in both
// languages; those that would cut the person off or are about where backups go
// are only shown, and those about safety ask for the password.
func TestEverySettingIsThere(t *testing.T) {
	var inConfig, here, readOnly, open []string
	for c, i := reflect.TypeFor[config.Config](), 0; i < c.NumField(); i++ {
		inConfig = append(inConfig, strings.Split(c.Field(i).Tag.Get("json"), ",")[0])
	}
	for _, f := range Fields {
		here = append(here, f.Name)
		if f.ReadOnly {
			readOnly = append(readOnly, f.Name)
		} else if !f.Password {
			open = append(open, f.Name)
		}
		keys := []string{"setting_" + f.Name, "setting_" + f.Name + "_help", "web_settings_" + f.Section}
		for _, c := range f.Choices {
			keys = append(keys, "setting_"+f.Name+"_"+c)
		}
		for _, lang := range []string{"en", "es"} {
			for _, key := range keys {
				if text := i18n.New(lang).T(key); text == key || text == "" {
					t.Errorf("%s: no text %s", lang, key)
				}
			}
		}
	}
	for _, list := range [][]string{inConfig, here, readOnly, open} {
		slices.Sort(list)
	}
	if !slices.Equal(inConfig, here) {
		t.Errorf("config.json has %v\nthe page has %v", inConfig, here)
	}
	if want := []string{"backup_dir", "listen", "network_listen", "network_names"}; !slices.Equal(readOnly, want) {
		t.Errorf("only shown: %v, want %v", readOnly, want)
	}
	if want := []string{"depth_warning", "source_max_age_days", "todo_stale_days"}; !slices.Equal(open, want) {
		t.Errorf("changed without the password: %v, want %v", open, want)
	}
}

// A change is in config.json and in the running Fipni at once, and in the
// activity log by name, never by value. A reset takes the setting out of the file.
func TestChangeAndReset(t *testing.T) {
	in := open(t, "")
	if s := in.setting("backup_keep"); s.Value != "14" || s.Changed || s.Waiting {
		t.Errorf("at first: %+v", s)
	}
	if got := in.change(true, set("backup_keep", " 5 "), set("trusted_proxies", "10.0.0.1, 10.0.0.2")); !slices.Equal(got, []string{"backup_keep", "trusted_proxies"}) {
		t.Errorf("changed %v", got)
	}
	if s := in.setting("backup_keep"); s.Value != "5" || s.Default != "14" || !s.Changed || s.Waiting {
		t.Errorf("after the change: %+v", s)
	}
	if s := in.setting("trusted_proxies"); s.Value != "10.0.0.1, 10.0.0.2" || !s.Changed {
		t.Errorf("after the change: %+v", s)
	}
	if now := in.Service.Settings(); now.BackupKeep != 5 || len(in.Service.TrustedProxies()) != 2 {
		t.Errorf("in use: %+v", now)
	}
	if len(in.followed) != 1 || in.followed[0].BackupKeep != 5 {
		t.Errorf("followed: %+v", in.followed)
	}
	if loaded, err := config.Load(in.Dir); err != nil || !reflect.DeepEqual(loaded, in.Service.Settings()) {
		t.Errorf("config.json: %+v %v", loaded, err)
	}
	if want := "{\n  \"backup_keep\": 5,\n  \"trusted_proxies\": [\n    \"10.0.0.1\",\n    \"10.0.0.2\"\n  ]\n}\n"; in.file() != want {
		t.Errorf("config.json holds\n%s", in.file())
	}
	entries, err := in.store.Activity("", 10)
	if err != nil || len(entries) != 1 || entries[0].Action != "settings_changed" || entries[0].Agent != store.Person ||
		entries[0].Detail != "backup_keep, trusted_proxies" {
		t.Errorf("activity log: %+v %v", entries, err)
	}

	in.change(true, reset("trusted_proxies"))
	in.change(true, reset("backup_keep"))
	if in.file() != "{}\n" || in.setting("backup_keep").Changed || len(in.Service.TrustedProxies()) != 0 {
		t.Errorf("after the resets: %s %+v", in.file(), in.Service.Settings())
	}
}

// Without the password, a change that asks for it is refused, alone, as a reset or
// among others, and none of them is made. The others need none.
func TestImportantChangesNeedThePassword(t *testing.T) {
	in := open(t, `{"approval_for": "all_changes"}`)
	before := in.file()
	for _, f := range Fields {
		if !f.Password {
			continue
		}
		for _, changes := range [][]Change{{set(f.Name, "1")}, {reset(f.Name)}, {set("depth_warning", "3"), reset(f.Name)}} {
			if _, err := in.Change(changes, nil); err == nil || !strings.Contains(err.Error(), "asks for the web password") {
				t.Errorf("%v without the password: %v", changes, err)
			}
		}
	}
	if in.file() != before || in.Service.Settings().DepthWarning != 10 || len(in.followed) != 0 {
		t.Errorf("something changed: %s", in.file())
	}
	in.change(false, set("depth_warning", "3"))
	if in.Service.Settings().DepthWarning != 3 {
		t.Error("an everyday change was not made")
	}
}

// What is only shown, unknown or wrong is refused, password or not, and nothing
// is changed, not even what was right beside it.
func TestWrongChangesChangeNothing(t *testing.T) {
	in := open(t, `{"backup_keep": 7}`)
	before, inUse := in.file(), in.Service.Settings()
	for _, c := range []struct {
		change Change
		say    string
	}{
		{set("listen", "127.0.0.1:9"), "listen cannot be changed on this page"},
		{set("network_listen", "192.168.1.2:9"), "network_listen cannot be changed"},
		{reset("network_names"), "network_names cannot be changed"},
		{set("backup_dir", "/tmp"), "backup_dir cannot be changed"},
		{set("ai_key", "x"), `"ai_key" is not a setting`},
		{set("backup_keep", "0"), "backup_keep must be 1 or more"},
		{set("backup_keep", "many"), "backup_keep must be a whole number"},
		{set("backup_every", "soon"), "backup_every must be"},
		{set("agents_may_stop", "maybe"), "agents_may_stop must be yes or no"},
		{set("approval_for", "none"), "approval_for must be"},
		{set("trusted_proxies", "everyone"), "trusted_proxies holds"},
		{set("ai_url", "http://127.0.0.1:1234"), "ai_model must name"},
		{set("ai_url", "http://user:pass@127.0.0.1:1234"), "ai_url must be"},
	} {
		if err := in.Check([]Change{set("depth_warning", "3"), c.change}); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("Check %v: %v", c.change, err)
		}
		if _, err := in.Change([]Change{set("depth_warning", "3"), c.change}, yes); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("Change %v: %v", c.change, err)
		}
	}
	if in.file() != before || !reflect.DeepEqual(in.Service.Settings(), inUse) || len(in.followed) != 0 {
		t.Errorf("something changed: %s %+v", in.file(), in.Service.Settings())
	}
}

// Fipni writes only what was changed: the rest of the file stays, also what the
// person wrote there since the start, which counts from the next one and is
// marked until then. A name spelled with capitals is not left behind.
func TestTheRestOfTheFileStays(t *testing.T) {
	in := open(t, `{"Backup_Keep": 7, "network_names": []}`)
	in.write(`{"Backup_Keep": 7, "network_names": [], "listen": "127.0.0.1:9999", "todo_stale_days": 50}`)
	if s := in.setting("listen"); !s.Waiting || s.InFile != "127.0.0.1:9999" || s.Changed {
		t.Errorf("an address written since the start: %+v", s)
	}
	in.change(true, set("backup_keep", "8"))
	var file map[string]any
	if err := json.Unmarshal([]byte(in.file()), &file); err != nil {
		t.Fatal(err)
	}
	if len(file) != 4 || file["backup_keep"] != 8.0 || file["listen"] != "127.0.0.1:9999" || file["todo_stale_days"] != 50.0 {
		t.Errorf("config.json: %v", file)
	}
	now := in.Service.Settings()
	if now.BackupKeep != 8 || now.Listen != "127.0.0.1:8765" || now.TodoStaleDays != 30 {
		t.Errorf("in use: %+v", now)
	}
	// Resetting what only waits in the file takes it out. Nothing in use changes, so
	// nothing has to follow, but the change is in the activity log.
	followed := len(in.followed)
	if got := in.change(false, reset("todo_stale_days")); !slices.Equal(got, []string{"todo_stale_days"}) || strings.Contains(in.file(), "todo_stale_days") {
		t.Errorf("changed %v: %s", got, in.file())
	}
	if in.Service.Settings().TodoStaleDays != 30 || len(in.followed) != followed {
		t.Errorf("in use: %+v, followed %d times", in.Service.Settings(), len(in.followed)-followed)
	}
	if log, err := in.store.Activity("", 1); err != nil || log[0].Action != "settings_changed" || log[0].Detail != "todo_stale_days" {
		t.Errorf("the activity log: %+v %v", log, err)
	}
	// Doing it again changes nothing, and says nothing.
	if got := in.change(false, reset("todo_stale_days")); len(got) != 0 {
		t.Errorf("changed %v", got)
	}
}

// A file that holds only null is a file with no settings.
func TestAFileOfOnlyNull(t *testing.T) {
	in := open(t, "null\n")
	in.change(false, set("depth_warning", "3"))
	if in.file() != "{\n  \"depth_warning\": 3\n}\n" || in.Service.Settings().DepthWarning != 3 {
		t.Errorf("%s %+v", in.file(), in.Service.Settings())
	}
}

// A setting written twice, once with capitals, is left for the person to correct,
// whichever setting is being changed: written again, the other one could count.
func TestASettingWrittenTwiceIsLeftAlone(t *testing.T) {
	const twice = `{"backup_keep": 7, "Backup_Keep": 5}`
	in := open(t, twice)
	if in.Service.Settings().BackupKeep != 5 {
		t.Fatalf("in use: %+v", in.Service.Settings())
	}
	if _, err := in.List(); err == nil || !strings.Contains(err.Error(), `"Backup_Keep" is there more than once`) {
		t.Errorf("the page does not say so: %v", err)
	}
	for _, c := range []Change{set("depth_warning", "3"), set("backup_keep", "9"), reset("backup_keep")} {
		if got, err := in.Change([]Change{c}, yes); err == nil || !strings.Contains(err.Error(), "more than once") {
			t.Errorf("%+v: %v %v", c, got, err)
		}
	}
	if in.file() != twice || in.Service.Settings().BackupKeep != 5 || in.Service.Settings().DepthWarning != 10 {
		t.Errorf("changed: %s %+v", in.file(), in.Service.Settings())
	}
}

// A mistake in config.json is the person's to correct: it is shown, and nothing
// is written over it.
func TestAMistakeInTheFileIsLeftAlone(t *testing.T) {
	in := open(t, "")
	for _, broken := range []string{`{"backup_keep": 0}`, `{"backup_kep": 3}`, `{`, ``} {
		in.write(broken)
		if _, err := in.List(); err == nil {
			t.Errorf("%q: no mistake shown", broken)
		}
		if _, err := in.Change([]Change{set("depth_warning", "3")}, yes); err == nil || !strings.Contains(err.Error(), "nothing was written") {
			t.Errorf("%q: %v", broken, err)
		}
		if in.file() != broken || in.Service.Settings().DepthWarning != 10 {
			t.Errorf("%q became %q", broken, in.file())
		}
	}
}

// If config.json cannot be written, the running Fipni keeps the old settings too:
// the two never say different things because of a full disk.
func TestNotSavedMeansNotChanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder cannot be made read-only this way on Windows")
	}
	in := open(t, "")
	if err := os.Chmod(in.Dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(in.Dir, 0o700)
	if _, err := in.Change([]Change{set("depth_warning", "3")}, nil); !errors.Is(err, ErrNotSaved) {
		t.Errorf("%v, want ErrNotSaved", err)
	}
	if in.Service.Settings().DepthWarning != 10 || len(in.followed) != 0 {
		t.Error("the setting in use changed, but was not saved")
	}
}

// If the new file is in place and only the disk's word on it is missing, the
// change was made: what is in use follows the file, and the activity log has it.
// Trying again finds nothing left to do.
func TestSavedButNotConfirmedByTheDisk(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder that can be written to but not read")
	}
	in := open(t, "")
	if err := os.Chmod(in.Dir, 0o300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(in.Dir, 0o700)
	changed, err := in.Change([]Change{set("depth_warning", "3")}, nil)
	if !errors.Is(err, config.ErrUnsynced) || errors.Is(err, ErrNotSaved) || len(changed) != 1 {
		t.Errorf("%q %v, want depth_warning and ErrUnsynced", changed, err)
	}
	if in.Service.Settings().DepthWarning != 3 || len(in.followed) != 1 {
		t.Errorf("in use: %d, followed %d times", in.Service.Settings().DepthWarning, len(in.followed))
	}
	if data, err := os.ReadFile(filepath.Join(in.Dir, config.FileName)); err != nil || !strings.Contains(string(data), `"depth_warning": 3`) {
		t.Errorf("the file: %s %v", data, err)
	}
	if log, err := in.store.Activity("", 1); err != nil || len(log) != 1 || log[0].Action != "settings_changed" {
		t.Errorf("the activity log: %+v %v", log, err)
	}
	if changed, err := in.Change([]Change{set("depth_warning", "3")}, nil); err != nil || len(changed) != 0 {
		t.Errorf("trying again: %q %v", changed, err)
	}
}

// Two changes at once are made one after the other: the second waits until the
// first is done, all of it, so neither takes the other's place in the file.
func TestChangesAreMadeOneAtATime(t *testing.T) {
	in := open(t, "")
	second := make(chan error, 1)
	in.Follow = func(config.Config) { // the last thing the first one does with the settings
		in.Follow = nil
		go func() {
			_, err := in.Change([]Change{set("source_max_age_days", "90")}, nil)
			second <- err
		}()
		select {
		case err := <-second:
			t.Errorf("the second change did not wait: %v", err)
			second <- err
		case <-time.After(100 * time.Millisecond):
		}
	}
	in.change(false, set("depth_warning", "3"))
	select {
	case err := <-second:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the second change was never made")
	}
	if now := in.Service.Settings(); now.DepthWarning != 3 || now.SourceMaxAgeDays != 90 ||
		!strings.Contains(in.file(), `"depth_warning": 3`) || !strings.Contains(in.file(), `"source_max_age_days": 90`) {
		t.Errorf("one of the two was lost: %+v\n%s", now, in.file())
	}
}

// config.json is checked as it would be after the change, with what the person
// wrote there since the start: Fipni never writes a file it could not start with.
func TestTheFileIsCheckedAfterTheChange(t *testing.T) {
	in := open(t, "")
	const waiting = `{"ai_url": "http://127.0.0.1:1234", "ai_model": "a-model"}`
	in.write(waiting)
	if got, err := in.Change([]Change{reset("ai_model")}, yes); err == nil || !strings.Contains(err.Error(), "ai_model") {
		t.Errorf("an address without a model: %v %v", got, err)
	}
	if in.file() != waiting || len(in.followed) != 0 {
		t.Errorf("written: %s", in.file())
	}
}

// counted counts how often a file is read.
type counted struct {
	io.ReaderAt
	reads int
}

func (c *counted) ReadAt(p []byte, at int64) (int, error) {
	c.reads++
	return c.ReaderAt.ReadAt(p, at)
}

// Once Fipni is asked to stop, no more of a backup is read to check it.
func TestCheckingABackupEndsWithFipni(t *testing.T) {
	running, stop := context.WithCancel(context.Background())
	stop()
	file := &counted{ReaderAt: strings.NewReader(strings.Repeat("x", 1000))}
	err := (&Manager{Running: running}).checkBackup(file, 1000, "a.zip")
	if err == nil || !strings.Contains(err.Error(), "being stopped") || file.reads != 0 {
		t.Errorf("%v, after %d reads", err, file.reads)
	}
}
