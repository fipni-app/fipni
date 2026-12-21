package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// tidyLog is the person's tidy-up lines in the activity log, oldest first.
func tidyLog(t *testing.T, a *Access) []string {
	t.Helper()
	var out []string
	for _, e := range must[[]Entry](t)(a.Activity(Person, 100)) {
		out = append(out, e.Agent+" "+e.Action+" "+e.Path+" "+e.Detail)
	}
	slices.Reverse(out)
	return out
}

// A dismissal is saved with its log line; dismissing the same code again
// replaces it; undismissing deletes it and is logged; undismissing what is
// not dismissed is refused and logs nothing. It works with only the
// database open, as "fipni tidy" uses it while the server runs.
func TestTidyDismissals(t *testing.T) {
	dir := t.TempDir()
	open(t, dir) // the server's store stays open
	a := must[*Access](t)(OpenAccess(dir))
	t.Cleanup(func() { a.Close() })
	if got := must[map[string]string](t)(a.TidyDismissals()); len(got) != 0 {
		t.Fatalf("a new install has dismissals: %v", got)
	}
	d := TidyDismissal{Code: "n-0011aabb", Kind: "near_copy", About: "a b", Fingerprints: "h1 h2"}
	if err := a.DismissTidy(d); err != nil {
		t.Fatal(err)
	}
	d.Fingerprints, d.About = "h1 h3", "a c"
	if err := a.DismissTidy(d); err != nil {
		t.Fatal(err)
	}
	if err := a.DismissTidy(TidyDismissal{Code: "o-22334455", Kind: "orphan", About: "x", Fingerprints: "h9"}); err != nil {
		t.Fatal(err)
	}
	got := must[map[string]string](t)(a.TidyDismissals())
	if len(got) != 2 || got["n-0011aabb"] != "h1 h3" || got["o-22334455"] != "h9" {
		t.Errorf("dismissals %v", got)
	}

	back, err := a.UndismissTidy("n-0011aabb")
	if err != nil || len(back) != 1 || back[0].Kind != "near_copy" || back[0].About != "a c" || back[0].Fingerprints != "h1 h3" || back[0].At.IsZero() {
		t.Errorf("undismiss: %+v, %v", back, err)
	}
	_, err = a.UndismissTidy("n-0011aabb")
	wantErr(t, err, ErrNotDismissed)
	if got := must[map[string]string](t)(a.TidyDismissals()); len(got) != 1 || got["o-22334455"] != "h9" {
		t.Errorf("after undismissing: %v", got)
	}
	want := []string{"person tidy_dismiss n-0011aabb near_copy a b", "person tidy_dismiss n-0011aabb near_copy a c",
		"person tidy_dismiss o-22334455 orphan x", "person tidy_undismiss n-0011aabb near_copy a c"}
	if got := tidyLog(t, a); !slices.Equal(got, want) {
		t.Errorf("log %q\nwant %q", got, want)
	}
}

// Several dismissals are saved in one step: when saving one fails, or its log
// line does, none is kept and nothing is logged. The same for undismissing.
func TestTidyDismissalsAllOrNone(t *testing.T) {
	s := open(t, t.TempDir())
	d := func(code string) TidyDismissal { return TidyDismissal{Code: code, Kind: "orphan", About: code} }
	// The database refuses the second code, as a full disk could.
	for _, trigger := range []string{
		"CREATE TRIGGER fail BEFORE INSERT ON tidy_dismissed WHEN NEW.code = 'o-2' BEGIN SELECT RAISE(ABORT, 'no'); END",
		"CREATE TRIGGER fail BEFORE INSERT ON activity WHEN NEW.path = 'o-2' BEGIN SELECT RAISE(ABORT, 'no'); END",
	} {
		must[sql.Result](t)(s.db.Exec(trigger))
		if err := s.DismissTidy(d("o-1"), d("o-2")); err == nil {
			t.Error("a dismissal that failed is not an error")
		}
		if got := must[map[string]string](t)(s.TidyDismissals()); len(got) != 0 || len(tidyLog(t, s.Access)) != 0 {
			t.Errorf("after a failure: dismissed %v, log %q", got, tidyLog(t, s.Access))
		}
		must[sql.Result](t)(s.db.Exec("DROP TRIGGER fail"))
	}
	if err := s.DismissTidy(d("o-1"), d("o-2")); err != nil {
		t.Fatal(err)
	}
	log := tidyLog(t, s.Access)
	for _, trigger := range []string{
		"CREATE TRIGGER fail BEFORE DELETE ON tidy_dismissed WHEN OLD.code = 'o-2' BEGIN SELECT RAISE(ABORT, 'no'); END",
		"CREATE TRIGGER fail BEFORE INSERT ON activity WHEN NEW.path = 'o-2' BEGIN SELECT RAISE(ABORT, 'no'); END",
	} {
		must[sql.Result](t)(s.db.Exec(trigger))
		if back, err := s.UndismissTidy("o-1", "o-2"); err == nil || back != nil {
			t.Errorf("an undismiss that failed: %v, %v", back, err)
		}
		if got := must[map[string]string](t)(s.TidyDismissals()); len(got) != 2 || !slices.Equal(tidyLog(t, s.Access), log) {
			t.Errorf("after a failure: dismissed %v, log %q", got, tidyLog(t, s.Access))
		}
		must[sql.Result](t)(s.db.Exec("DROP TRIGGER fail"))
	}
}

// A data folder from before M12 gets the table, empty, and keeps a copy of
// its database from before the upgrade, the way back.
func TestUpgradeAddsTidyDismissed(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("kept", "Kept", "text", nil, Author{}))
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE ai_chunks; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; PRAGMA user_version = 15")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	if got := must[map[string]string](t)(s.TidyDismissals()); len(got) != 0 {
		t.Errorf("dismissals after the upgrade: %v", got)
	}
	if err := s.DismissTidy(TidyDismissal{Code: "o-00000001", Kind: "orphan", About: "kept", Fingerprints: "h"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "fipni.db.before-upgrade-from-15")); err != nil {
		t.Errorf("no copy from before the upgrade: %v", err)
	}
}
