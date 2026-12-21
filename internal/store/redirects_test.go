package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMoveKeepsThePageAndLeavesARedirect(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	made := must[Page](t)(s.Create("garden/plan", "Plan", "text", []string{"x"}, Author{Name: "alice", BackupOwner: "bob"}))
	moved := must[Record](t)(s.Move("garden/plan", 1, "garden/2027/plan", Author{Name: "carol"}))
	if moved.ID != made.ID || moved.Path != "garden/2027/plan" || moved.Revision != 1 || moved.Owner != "alice" ||
		moved.BackupOwner != "bob" || moved.UpdatedBy != "alice" || moved.Hash != made.Hash {
		t.Errorf("moved: %+v", moved)
	}
	if got := must[Page](t)(s.Get("garden/2027/plan")); got.Content != "text" || got.ID != made.ID {
		t.Errorf("at the new path: %+v", got)
	}
	_, err := s.Get("garden/plan")
	wantErr(t, err, ErrNotFound)
	// The file moved, and the emptied folder is gone; the saved copy is untouched.
	if _, err := os.Stat(filepath.Join(dir, "pages", "garden", "plan.md")); !os.IsNotExist(err) {
		t.Errorf("the old file is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pages", "garden", "2027", "plan.md")); err != nil {
		t.Error(err)
	}
	if r := must[Record](t)(s.Redirect("garden/plan")); r.ID != made.ID || r.Path != "garden/2027/plan" {
		t.Errorf("redirect: %+v", r)
	}
	_, err = s.Redirect("garden/2027/plan")
	wantErr(t, err, ErrNotFound)
	if got := must[[]string](t)(s.RedirectsTo(made.ID)); !slices.Equal(got, []string{"garden/plan"}) {
		t.Errorf("RedirectsTo = %v", got)
	}
	e := must[[]Entry](t)(s.Activity("carol", 1))[0]
	if e.Action != "move" || e.Path != "garden/2027/plan" || e.Detail != "from garden/plan" || e.PageID != made.ID || e.Revision != 1 {
		t.Errorf("log: %+v", e)
	}
	if MovedFrom(e) != "garden/plan" {
		t.Errorf("MovedFrom = %q", MovedFrom(e))
	}
	wantProblems(t, s)
	checkSearch(t, s)

	// Moving on keeps every old path leading to the page.
	must[Record](t)(s.Move("garden/2027/plan", 1, "archive/plan", Author{Name: "carol"}))
	if got := must[[]string](t)(s.RedirectsTo(made.ID)); !slices.Equal(got, []string{"garden/2027/plan", "garden/plan"}) {
		t.Errorf("RedirectsTo = %v", got)
	}
	// Moving back to an old path takes that path from the redirect.
	must[Record](t)(s.Move("archive/plan", 1, "garden/plan", Author{Name: "carol"}))
	if got := must[[]string](t)(s.RedirectsTo(made.ID)); !slices.Equal(got, []string{"archive/plan", "garden/2027/plan"}) {
		t.Errorf("RedirectsTo = %v", got)
	}
	_, err = s.Redirect("garden/plan")
	wantErr(t, err, ErrNotFound)
}

// A page in use always wins over a redirect at its path.
func TestANewPageTakesARedirectsPath(t *testing.T) {
	s := open(t, t.TempDir())
	must[Page](t)(s.Create("a", "T", "", nil, Author{}))
	must[Record](t)(s.Move("a", 1, "b", Author{}))
	moved := must[Page](t)(s.Get("b"))
	must[Page](t)(s.Create("a", "New", "", nil, Author{}))
	// The redirect stays underneath (open question 26), but while a page is
	// at "a" it is not one of the moved page's old paths.
	if got := must[Record](t)(s.Redirect("a")); got.ID != moved.ID {
		t.Errorf("redirect under a page in use: %+v", got)
	}
	if got := must[[]string](t)(s.RedirectsTo(moved.ID)); len(got) != 0 {
		t.Errorf("RedirectsTo counts a path in use: %v", got)
	}
	// A restore to a new path leaves a redirect, as a move does; one back to
	// its own path does not.
	gone := must[Record](t)(s.Delete("b", 1, Author{}))
	must[Record](t)(s.Restore(gone.ID, "c", Author{}))
	if got := must[[]string](t)(s.RedirectsTo(gone.ID)); !slices.Equal(got, []string{"b"}) {
		t.Errorf("RedirectsTo = %v", got)
	}
	e := must[[]Entry](t)(s.Activity("", 1))[0]
	if e.Action != "restore_page" || MovedFrom(e) != "b" {
		t.Errorf("log: %+v", e)
	}
	must[Record](t)(s.Delete("c", 1, Author{}))
	must[Record](t)(s.Restore(gone.ID, "", Author{}))
	if got := must[[]string](t)(s.RedirectsTo(gone.ID)); !slices.Equal(got, []string{"b"}) {
		t.Errorf("a restore in place added a redirect: %v", got)
	}
	if e := must[[]Entry](t)(s.Activity("", 1))[0]; MovedFrom(e) != "" || e.Detail != "" {
		t.Errorf("log: %+v", e)
	}
}

func TestMoveIsRefused(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("p", "T", "one", nil, Author{}))
	must[Page](t)(s.Create("taken", "T", "", nil, Author{}))
	for _, c := range []struct {
		why, from string
		base      int
		to        string
		want      error
	}{
		{"no such page", "nothing", 1, "x", ErrNotFound},
		{"stale revision", "p", 2, "x", ErrRevision},
		{"same path", "p", 1, "p", ErrExists},
		{"path in use", "p", 1, "taken", ErrExists},
		{"bad path", "p", 1, "Bad", ErrInvalidPath},
	} {
		_, err := s.Move(c.from, c.base, c.to, Author{})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.why, err, c.want)
		}
	}
	// An unknown file where the page would go.
	put(t, dir, "pages/stray.md", "not Fipni's")
	_, err := s.Move("p", 1, "stray", Author{})
	wantErr(t, err, ErrOutsideChange)
	// A page changed outside Fipni stays where it is.
	put(t, dir, "pages/p.md", "edited by hand")
	_, err = s.Move("p", 1, "x", Author{})
	wantErr(t, err, ErrOutsideChange)
	if _, err := s.Redirect("p"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a refused move left a redirect: %v", err)
	}
	for _, e := range must[[]Entry](t)(s.Activity("", 10)) {
		if e.Action != "create" {
			t.Errorf("a refused move was logged: %+v", e)
		}
	}
}

// The store checks an approval for a move like any other.
func TestApprovedMoveMustMatch(t *testing.T) {
	s := open(t, t.TempDir())
	page := must[Page](t)(s.Create("p", "T", "one", nil, Author{Name: "alice"})).Record
	_, err := s.Move("p", 1, "q", Author{Name: "bob", Approval: approve(t, s, "bob", "update", page)})
	wantErr(t, err, ErrNotApproved)
	good := approve(t, s, "bob", "move", page)
	must[Record](t)(s.Move("p", 1, "q", Author{Name: "bob", Approval: good}))
	wantState(t, s, good, ApprovalApplied, false)
	e := must[[]Entry](t)(s.Activity("bob", 1))[0]
	if e.Detail != fmt.Sprintf("from p, approval %d", good) || MovedFrom(e) != "p" {
		t.Errorf("log: %+v", e)
	}
}

func TestMovedFromReadsOnlyMoves(t *testing.T) {
	for _, c := range []struct {
		e    Entry
		want string
	}{
		{Entry{Action: "move", Detail: "from a/b"}, "a/b"},
		{Entry{Action: "move", Detail: "from a/b, undo of bob"}, "a/b"},
		{Entry{Action: "restore_page", Detail: "from a, approval 3"}, "a"},
		{Entry{Action: "restore_page", Detail: "undo of bob"}, ""},
		{Entry{Action: "update", Detail: "from a/b"}, ""},
		{Entry{Action: "move", Detail: ""}, ""},
	} {
		if got := MovedFrom(c.e); got != c.want {
			t.Errorf("MovedFrom(%+v) = %q, want %q", c.e, got, c.want)
		}
	}
}

// A data folder from M7 gets the redirects table, and its pages can move.
func TestUpgradeAddsRedirects(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("old", "T", "kept", nil, Author{Name: "alice"}))
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; DROP TABLE token_meter; DROP TABLE templates; DROP TABLE redirects; PRAGMA user_version = 10")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	must[Record](t)(s.Move("old", 1, "new", Author{Name: "alice"}))
	if r := must[Record](t)(s.Redirect("old")); r.Path != "new" {
		t.Errorf("redirect: %+v", r)
	}
	if got := must[Page](t)(s.Get("new")); got.Content != "kept" {
		t.Errorf("%+v", got)
	}
}

// Sources are in the page file, so they survive losing the database.
func TestSourcesAreInTheFile(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	given := []Source{{From: "a book", Checked: "2026-12-01"}, {From: "the owner said so"}}
	must[Page](t)(s.Create("p", "T", "text", nil, Author{Name: "alice", Sources: given}))
	file := slurp(t, dir, "pages/p.md")
	if !strings.Contains(file, "sources:\n    - from: a book\n      checked: \"2026-12-01\"\n    - from: the owner said so\n") {
		t.Errorf("file:\n%s", file)
	}
	s.Close()
	for _, name := range []string{"fipni.db", "fipni.db-wal", "fipni.db-shm"} {
		os.Remove(filepath.Join(dir, name))
	}
	s = open(t, dir)
	if _, _, err := s.Reindex(); err != nil {
		t.Fatal(err)
	}
	if got := must[Page](t)(s.Get("p")); !slices.Equal(got.Sources, given) {
		t.Errorf("after rebuilding: %+v", got.Sources)
	}
}

// A page made at an old path covers the redirect; once it leaves, the old
// path leads to the moved page again. A page that leaves it by moving leaves
// its own redirect, which wins (the newest). A page back at its own old path
// needs none there (open question 26, 2026-12-02).
func TestARedirectUnderAPageComesBack(t *testing.T) {
	s := open(t, t.TempDir())
	first := must[Page](t)(s.Create("a", "First", "", nil, Author{}))
	must[Record](t)(s.Move("a", 1, "b", Author{}))
	second := must[Page](t)(s.Create("a", "Second", "", nil, Author{}))

	must[Record](t)(s.Delete("a", 1, Author{}))
	if got := must[Record](t)(s.Redirect("a")); got.ID != first.ID {
		t.Errorf("after the covering page went to the trash, a leads to %+v", got)
	}
	if got := must[[]string](t)(s.RedirectsTo(first.ID)); !slices.Equal(got, []string{"a"}) {
		t.Errorf("RedirectsTo = %v", got)
	}

	must[Record](t)(s.Restore(second.ID, "", Author{}))
	must[Record](t)(s.Move("a", 1, "c", Author{}))
	if got := must[Record](t)(s.Redirect("a")); got.ID != second.ID {
		t.Errorf("after the covering page moved away, a leads to %+v", got)
	}
	if got := must[[]string](t)(s.RedirectsTo(first.ID)); len(got) != 0 {
		t.Errorf("the replaced redirect is still counted: %v", got)
	}

	must[Record](t)(s.Move("c", 1, "a", Author{}))
	if _, err := s.Redirect("a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a page back at its own old path still has a redirect there: %v", err)
	}
}

// So are quotes (M14), and a source without one leaves no trace of it: a page
// from before there were quotes keeps its file and its fingerprint.
func TestQuotesAreInTheFile(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	given := []Source{{From: "a book", Quote: `It runs at "03:00": # ñ`}, {From: "the owner said so"}}
	must[Page](t)(s.Create("p", "T", "text", nil, Author{Name: "alice", Sources: given}))
	if file := slurp(t, dir, "pages/p.md"); strings.Count(file, "quote:") != 1 || !strings.Contains(file, "    - from: the owner said so\n") {
		t.Errorf("file:\n%s", file)
	}
	s.Close()
	for _, name := range []string{"fipni.db", "fipni.db-wal", "fipni.db-shm"} {
		os.Remove(filepath.Join(dir, name))
	}
	s = open(t, dir)
	if _, _, err := s.Reindex(); err != nil {
		t.Fatal(err)
	}
	if got := must[Page](t)(s.Get("p")); !slices.Equal(got.Sources, given) {
		t.Errorf("after rebuilding: %+v", got.Sources)
	}
}

// What quotes are looked for in (M14 step 5): a page's text as Fipni last saved
// it, whatever its file says, and whether a page in the trash was at a path.
func TestSavedTextAndTrashedPageAt(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	made := must[Page](t)(s.Create("a/p", "T", "as saved", nil, Author{Name: "alice"}))
	must[Page](t)(s.Create("gone", "T", "x", nil, Author{Name: "alice"}))
	must[Record](t)(s.Delete("gone", 1, Author{Name: "alice"}))
	if err := os.WriteFile(filepath.Join(dir, "pages", "a", "p.md"), []byte("by hand"), 0o600); err != nil {
		t.Fatal(err)
	}
	if text, inUse, err := s.SavedText("a/p"); text != "as saved" || !inUse || err != nil {
		t.Errorf("SavedText = %q, %v, %v", text, inUse, err)
	}
	for _, path := range []string{"gone", "never"} {
		_, inUse, err := s.SavedText(path)
		wantErr(t, err, ErrNotFound)
		if inUse {
			t.Errorf("%s is said to be in use", path)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "revisions", made.ID, "1.md"), []byte("spoilt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if text, inUse, err := s.SavedText("a/p"); text != "" || !inUse || !errors.Is(err, ErrOutsideChange) {
		t.Errorf("with a spoilt copy: %q, %v, %v", text, inUse, err)
	}
	for path, want := range map[string]bool{"gone": true, "a/p": false, "never": false} {
		if got := must[bool](t)(s.TrashedPageAt(path)); got != want {
			t.Errorf("TrashedPageAt(%s) = %v", path, got)
		}
	}
}
