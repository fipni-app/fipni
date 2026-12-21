package test

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// Every start names the copies of the database kept from before upgrades, with
// their dates, before it says Fipni is running. An upgrade that found an older
// copy of the name it needs, and so made no new one, warns: at a start, also
// one that fails later, and in a command that upgrades the database itself.
func TestTheStartNamesTheCopiesFromBeforeUpgrades(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix signals")
	}
	const (
		older, newer = "fipni.db.before-upgrade-from-12", "fipni.db.before-upgrade-from-16"
		list         = "Copies of the database from before upgrades"
		warning      = "WARNING: Fipni has just upgraded the database without making a new copy of it first"
	)
	fipni := build(t)
	data := dataDir(t)
	run := func() string {
		t.Helper()
		server := start(t, fipni, data)
		if err := server.cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		out := <-server.output
		if err := server.cmd.Wait(); err != nil {
			t.Fatalf("unclean stop: %v\n%s", err, out)
		}
		return out
	}
	// back puts the database in the layout before migration 17, as someone who
	// went back to an older Fipni has it.
	back := func() {
		t.Helper()
		db, err := sql.Open("sqlite", filepath.Join(data, "fipni.db"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE ai_chunks; ALTER TABLE secrets DROP COLUMN run_allowed; PRAGMA user_version = 16")
		if closeErr := db.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}

	if out := run(); strings.Contains(out, "before-upgrade") || strings.Contains(out, list) {
		t.Errorf("a new install says:\n%s", out)
	}

	// Made-up copies, from two earlier upgrades.
	days := map[string]time.Time{older: time.Date(2026, 1, 2, 3, 4, 0, 0, time.Local), newer: time.Date(2026, 2, 3, 4, 5, 0, 0, time.Local)}
	for name, day := range days {
		file := filepath.Join(data, name)
		if err := os.WriteFile(file, []byte("made up"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, day, day); err != nil {
			t.Fatal(err)
		}
	}
	const named = list + ", kept in the data folder:\n  " + older + ", dated 2026-01-02 03:04\n  " + newer + ", dated 2026-02-03 04:05\n"
	out := run()
	if at := strings.Index(out, named); at < 0 || at > strings.Index(out, "Fipni is running at") {
		t.Errorf("a start with two copies does not name them first:\n%s", out)
	}
	if strings.Contains(out, warning) {
		t.Errorf("a start that upgraded nothing warns:\n%s", out)
	}

	const warned = warning + ", because " + newer + " was already there, dated 2026-02-03 04:05."
	back()
	if out := run(); !strings.Contains(out, named) || !strings.Contains(out, warned) || !strings.Contains(out, "docs/backups.md") {
		t.Errorf("an upgrade that made no copy says:\n%s", out)
	}
	if out := run(); !strings.Contains(out, named) || strings.Contains(out, warning) {
		t.Errorf("the start after it says:\n%s", out)
	}

	// "fipni check" upgrades too when it is the first to open the database. It
	// warns, and leaves the list to the start.
	back()
	if out, err := command(fipni, "check", "--data", data); err != nil || !strings.Contains(out, warned) || strings.Contains(out, list) {
		t.Errorf("fipni check that upgraded: %v\n%s", err, out)
	}
	if out, err := command(fipni, "check", "--data", data); err != nil || strings.Contains(out, "before-upgrade") {
		t.Errorf("fipni check that upgraded nothing: %v\n%s", err, out)
	}

	// The next start would not know any more, so a start that fails after the
	// upgrade has warned already.
	back()
	writeConfig(t, data, `{"listen":"not an address"}`)
	if out, err := command(fipni, "serve", "--data", data); err == nil || !strings.Contains(out, warned) {
		t.Errorf("a start that fails after the upgrade: %v\n%s", err, out)
	}
}
