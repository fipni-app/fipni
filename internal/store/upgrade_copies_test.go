package store

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// layout16 puts a closed data folder's database back to the layout before
// migration 17, so that the next Open upgrades it.
func layout16(t *testing.T, dir string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE ai_chunks; ALTER TABLE secrets DROP COLUMN run_allowed; PRAGMA user_version = 16")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

// keptFile writes a made-up file into the data folder, with a date of its own.
func keptFile(t *testing.T, dir, name string, made time.Time) {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte("made up: "+name), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, made, made); err != nil {
		t.Fatal(err)
	}
}

// Every copy kept from before an upgrade is listed with its file's date, the
// oldest layout first. Other files with a name like it are not.
func TestTheCopiesFromBeforeUpgradesAreListed(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if got := must[[]UpgradeCopy](t)(s.UpgradeCopies()); len(got) != 0 {
		t.Errorf("a new install lists %+v", got)
	}
	day := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	keptFile(t, dir, "fipni.db.before-upgrade-from-10", day)
	keptFile(t, dir, "fipni.db.before-upgrade-from-2", day.AddDate(0, 1, 0))
	for _, other := range []string{"fipni.db.before-upgrade-from-", "fipni.db.before-upgrade-from-3.old", "fipni.db.before-upgrade-from-03",
		"fipni.db.before-upgrade-from-x", "old-fipni.db.before-upgrade-from-4", "fipni.db.copy", "7"} {
		keptFile(t, dir, other, day)
	}
	got := must[[]UpgradeCopy](t)(s.UpgradeCopies())
	if len(got) != 2 || got[0].Name != "fipni.db.before-upgrade-from-2" || got[1].Name != "fipni.db.before-upgrade-from-10" {
		t.Fatalf("listed: %+v", got)
	}
	if !got[0].Made.Equal(day.AddDate(0, 1, 0)) || !got[1].Made.Equal(day) {
		t.Errorf("dates: %+v", got)
	}
	if got[0].Stood || got[1].Stood {
		t.Errorf("nothing was upgraded, but: %+v", got)
	}
}

// An upgrade that finds a copy of the name it needs leaves it as it is, makes
// no new one, and says so, at that opening only.
func TestAnUpgradeTellsWhenItsCopyWasAlreadyThere(t *testing.T) {
	const name = "fipni.db.before-upgrade-from-16"
	dir := t.TempDir()
	open(t, dir).Close()

	// The first upgrade makes its copy: nothing to tell.
	layout16(t, dir)
	s := open(t, dir)
	if got := must[[]UpgradeCopy](t)(s.UpgradeCopies()); len(got) != 1 || got[0].Name != name || got[0].Stood {
		t.Errorf("after an upgrade that made its copy: %+v", got)
	}
	s.Close()

	// The same upgrade once more, with an older copy there.
	day := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	keptFile(t, dir, name, day)
	keptFile(t, dir, "fipni.db.before-upgrade-from-15", day)
	before := must[[]byte](t)(os.ReadFile(filepath.Join(dir, name)))
	layout16(t, dir)
	s = open(t, dir)
	got := must[[]UpgradeCopy](t)(s.UpgradeCopies())
	if len(got) != 2 || got[0].Stood || !got[1].Stood || got[1].Name != name || !got[1].Made.Equal(day) {
		t.Errorf("after an upgrade that made no copy: %+v", got)
	}
	if after := must[[]byte](t)(os.ReadFile(filepath.Join(dir, name))); !bytes.Equal(before, after) {
		t.Error("the older copy was replaced")
	}
	s.Close()

	// The next opening upgrades nothing.
	s = open(t, dir)
	for _, c := range must[[]UpgradeCopy](t)(s.UpgradeCopies()) {
		if c.Stood {
			t.Errorf("an opening that upgraded nothing: %+v", c)
		}
	}
}
