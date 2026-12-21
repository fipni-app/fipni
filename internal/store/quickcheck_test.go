package store

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// damage writes over one part of a database file (a table or an index), on the
// disk and behind SQLite's back, as a failing disk would.
func damage(t *testing.T, file, part string) {
	t.Helper()
	db := must[*sql.DB](t)(sql.Open("sqlite", "file:"+file+"?mode=ro"))
	defer db.Close()
	var page, size int64
	if err := db.QueryRow("SELECT rootpage, (SELECT page_size FROM pragma_page_size) FROM sqlite_master WHERE name = ?", part).Scan(&page, &size); err != nil {
		t.Fatal(err)
	}
	f := must[*os.File](t)(os.OpenFile(file, os.O_WRONLY, 0))
	defer f.Close()
	must[int](t)(f.WriteAt(make([]byte, size), (page-1)*size))
}

func wantOneProblem(t *testing.T, problems []Problem, kind string) {
	t.Helper()
	if len(problems) != 1 || problems[0] != (Problem{Kind: kind, File: "fipni.db"}) {
		t.Fatalf("problems = %+v, want one: %s", problems, kind)
	}
}

// wantRecorded checks the health page's latest check: its time and problems.
func wantRecorded(t *testing.T, s *Store, at time.Time, kinds ...string) {
	t.Helper()
	c := must[Health](t)(s.Health()).Check
	if c == nil || !c.At.Equal(at) || c.Error != "" || c.Total != len(kinds) || len(c.Problems) != len(kinds) {
		t.Fatalf("the latest check is %+v, want %v at %v", c, kinds, at)
	}
	for i, kind := range kinds {
		if c.Problems[i] != (ProblemInfo{Kind: kind, File: "fipni.db"}) {
			t.Errorf("problem %d is %+v, want %s", i, c.Problems[i], kind)
		}
	}
}

// A damaged database is a problem of the check, like a damaged page file: the
// store still opens, its pages can be read, and the health page has it.
func TestADamagedDatabaseIsAProblemOfTheCheck(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("notes/one", "One", "made-up text", nil, Author{}))
	wantProblems(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	damage(t, filepath.Join(dir, DatabaseName), "todos_created_by")

	s = open(t, dir)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	wantOneProblem(t, must[[]Problem](t)(s.Check()), ProblemDatabase)
	wantRecorded(t, s, now, ProblemDatabase)
	if p := must[Page](t)(s.Get("notes/one")); p.Content != "made-up text" {
		t.Errorf("the page reads %q", p.Content)
	}
}

// The check each backup makes becomes the health page's latest one. It looks
// at the disk, so it finds damage done since the start, also in a part that
// Fipni has read before and remembers.
func TestABackupsCheckIsTheLatestCheck(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("notes/one", "One", "made-up text", nil, Author{}))
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	snapshot := func() Contents {
		t.Helper()
		return must[Contents](t)(s.Snapshot(func(_ string, content io.Reader) error {
			_, err := io.Copy(io.Discard, content)
			return err
		}))
	}
	if c := snapshot(); len(c.Problems) != 0 {
		t.Fatalf("a sound install: %+v", c.Problems)
	}
	wantRecorded(t, s, now)

	// Move everything into the one file, read the part, so that it is
	// remembered, then damage it on the disk.
	for _, q := range []string{"PRAGMA wal_checkpoint(TRUNCATE)", "SELECT COUNT(*) FROM todos INDEXED BY todos_created_by WHERE created_by = 'alice'"} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	damage(t, filepath.Join(dir, DatabaseName), "todos_created_by")
	now = now.Add(24 * time.Hour)
	wantOneProblem(t, snapshot().Problems, ProblemDatabase)
	wantRecorded(t, s, now, ProblemDatabase)
}

// The copy of the database that goes into a backup is checked too: a bad copy
// of a sound database is a problem of its own.
func TestABackupsCopyOfTheDatabaseIsChecked(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("notes/one", "One", "made-up text", nil, Author{}))
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.crash = func(step string) error {
		if step != stepDatabaseCopied {
			return nil
		}
		copies := must[[]string](t)(filepath.Glob(filepath.Join(dir, tempPrefix+"db-*")))
		if len(copies) != 1 {
			t.Fatalf("copies: %v", copies)
		}
		damage(t, copies[0], "todos_created_by")
		return nil
	}
	c := must[Contents](t)(s.Snapshot(func(_ string, content io.Reader) error {
		_, err := io.Copy(io.Discard, content)
		return err
	}))
	wantOneProblem(t, c.Problems, ProblemDatabaseCopy)
	wantRecorded(t, s, now, ProblemDatabaseCopy)
	// The data itself is sound.
	s.crash = func(string) error { return nil }
	wantProblems(t, s)
}

// No answer is not a good answer: a file that is gone, or is no database, is
// not sound. Asking changes nothing: no file is made or altered.
func TestOnlyADatabaseThatAnswersOKIsSound(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	file := filepath.Join(dir, DatabaseName)
	if !soundDatabase(file) {
		t.Error("a new database is not sound")
	}
	copied := filepath.Join(dir, "copy.db")
	if err := copyDatabase(s.db, copied); err != nil {
		t.Fatal(err)
	}
	before := slurp(t, dir, "copy.db")
	if !soundDatabase(copied) || slurp(t, dir, "copy.db") != before {
		t.Error("a copy is not sound, or was changed by the check")
	}
	if side := must[[]string](t)(filepath.Glob(copied + "-*")); len(side) != 0 {
		t.Errorf("the check left %v", side)
	}
	gone := filepath.Join(dir, "gone.db")
	if soundDatabase(gone) {
		t.Error("a missing file is sound")
	}
	if _, err := os.Lstat(gone); err == nil {
		t.Error("the check made the file")
	}
	put(t, dir, "text.db", "this is not a database, only made-up text that is long enough to have a header's length and more, over a hundred bytes")
	if soundDatabase(filepath.Join(dir, "text.db")) {
		t.Error("a text file is a sound database")
	}
}
