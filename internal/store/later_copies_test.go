package store

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// saveDatabase copies the database files aside, and returns a function that
// puts them back: the database then knows less than the files, as after going
// back to an older Fipni with the database saved at the upgrade.
func saveDatabase(t *testing.T, dir string) func() {
	t.Helper()
	aside := t.TempDir()
	names := []string{"fipni.db", "fipni.db-wal", "fipni.db-shm"}
	for _, name := range names {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			put(t, aside, name, string(data))
		}
	}
	return func() {
		t.Helper()
		for _, name := range names {
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(filepath.Join(aside, name)); err == nil {
				put(t, dir, name, string(data))
			}
		}
	}
}

// editedAfterTheSave makes page p at revision 1, saves the database, edits the
// page up to revision 1+edits, and puts the saved database back. It returns
// the page's ID and the bytes of each later saved copy, by number.
func editedAfterTheSave(t *testing.T, dir string, edits int) (string, map[int]string) {
	t.Helper()
	s := open(t, dir)
	id := must[Page](t)(s.Create("p", "T", "one", nil, Author{})).ID
	s.Close()
	putBack := saveDatabase(t, dir)
	s = open(t, dir)
	later := map[int]string{}
	for n := 1; n <= edits; n++ {
		must[Page](t)(s.Update("p", n, Change{Content: text("edit " + strconv.Itoa(n))}))
		later[n+1] = slurp(t, dir, revisionFile(id, n+1))
	}
	s.Close()
	putBack()
	return id, later
}

// checkMoved checks that each later copy is in conflicts/, byte for byte,
// under a name that says which page and which version it was.
func checkMoved(t *testing.T, dir, id string, moved []string, later map[int]string, first int) {
	t.Helper()
	if len(moved) != len(later) {
		t.Fatalf("moved %v, want %d copies", moved, len(later))
	}
	for i, name := range moved {
		n := first + i
		if !strings.HasPrefix(name, "conflicts/") || !strings.Contains(name, id+"-later-"+strconv.Itoa(n)+"-") {
			t.Errorf("copy %d moved to %q", n, name)
		}
		if slurp(t, dir, name) != later[n] {
			t.Errorf("copy %d changed on the way to %s", n, name)
		}
	}
}

func TestAcceptMovesLaterCopiesAside(t *testing.T) {
	dir := t.TempDir()
	id, later := editedAfterTheSave(t, dir, 10) // 10.md and 11.md come before 2.md in a folder
	s := open(t, dir)
	wantProblems(t, s, ProblemChanged, ProblemLater)
	original := slurp(t, dir, revisionFile(id, 1))

	r, kept, err := s.Accept("p")
	if err != nil {
		t.Fatal(err)
	}
	checkMoved(t, dir, id, kept.Later, later, 2)
	if r.Revision != 2 || kept.File == "" {
		t.Errorf("accepted as revision %d, kept %q", r.Revision, kept.File)
	}
	if got := must[Page](t)(s.Get("p")); got.Content != "edit 10" || got.Revision != 2 {
		t.Errorf("after accept: %+v", got)
	}
	if slurp(t, dir, revisionFile(id, 1)) != original {
		t.Error("the copy the database knows was touched")
	}
	for n := 3; n <= 11; n++ {
		if _, err := os.Stat(filepath.Join(dir, revisionFile(id, n))); !os.IsNotExist(err) {
			t.Errorf("copy %d is still in revisions/: %v", n, err)
		}
	}
	wantProblems(t, s)
	// The page can be changed again.
	if got := must[Page](t)(s.Update("p", 2, Change{Content: text("after going back")})); got.Revision != 3 {
		t.Errorf("next change: revision %d", got.Revision)
	}
}

func TestRevertMovesLaterCopiesAside(t *testing.T) {
	dir := t.TempDir()
	id, later := editedAfterTheSave(t, dir, 1)
	s := open(t, dir)

	r, kept, err := s.Revert("p")
	if err != nil {
		t.Fatal(err)
	}
	checkMoved(t, dir, id, kept.Later, later, 2)
	if r.Revision != 1 || slurp(t, dir, kept.File) != later[2] {
		t.Errorf("reverted to revision %d; the replaced file kept as %q", r.Revision, kept.File)
	}
	if got := must[Page](t)(s.Get("p")); got.Content != "one" {
		t.Errorf("after revert: %+v", got)
	}
	wantProblems(t, s)
	if got := must[Page](t)(s.Update("p", 1, Change{Content: text("after going back")})); got.Revision != 2 {
		t.Errorf("next change: revision %d", got.Revision)
	}
}

// A copy the database knows that was rewritten since (a redaction does that)
// still stops revert, before anything is moved; accept still works.
func TestRevertFromARewrittenCopyMovesNothing(t *testing.T) {
	dir := t.TempDir()
	id, later := editedAfterTheSave(t, dir, 1)
	put(t, dir, revisionFile(id, 1), "rewritten since")
	s := open(t, dir)

	_, kept, err := s.Revert("p")
	wantErr(t, err, ErrCannotResolve)
	if len(kept.Later) != 0 || slurp(t, dir, revisionFile(id, 2)) != later[2] {
		t.Errorf("revert was refused but moved %v", kept.Later)
	}
	_, kept, err = s.Accept("p")
	if err != nil {
		t.Fatal(err)
	}
	checkMoved(t, dir, id, kept.Later, later, 2)
}

// Without later copies nothing is moved, and what does not have the name of a
// saved copy, or is a folder, stays where it is.
func TestOnlyLaterCopiesMove(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	page := must[Page](t)(s.Create("p", "T", "one", nil, Author{}))
	must[Page](t)(s.Update("p", 1, Change{Content: text("two")}))
	for _, name := range []string{"02.md", "+3.md", "4.txt", "notes.md"} {
		put(t, dir, "revisions/"+page.ID+"/"+name, "not Fipni's")
	}
	if err := os.Mkdir(filepath.Join(dir, "revisions", page.ID, "5.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "pages/p.md", "by hand")
	_, kept, err := s.Revert("p")
	if err != nil || len(kept.Later) != 0 {
		t.Fatalf("revert moved %v: %v", kept.Later, err)
	}
	put(t, dir, "pages/p.md", "by hand")
	_, kept, err = s.Accept("p")
	if err != nil || len(kept.Later) != 0 {
		t.Fatalf("accept moved %v: %v", kept.Later, err)
	}
	for _, name := range []string{"1.md", "2.md", "3.md", "02.md", "+3.md", "4.txt", "notes.md", "5.md"} {
		if _, err := os.Stat(filepath.Join(dir, "revisions", page.ID, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	wantProblems(t, s) // nor does the check count them as later copies
}

// A page whose file was put back by an older Fipni matches the database, but
// its later copies stop every change to it: the check reports them, against
// the page's file, until revert moves them aside. So does a trashed page's.
func TestCheckReportsLaterCopies(t *testing.T) {
	dir := t.TempDir()
	id, _ := editedAfterTheSave(t, dir, 2)
	put(t, dir, "pages/p.md", slurp(t, dir, revisionFile(id, 1)))
	s := open(t, dir)
	problems := must[[]Problem](t)(s.Check())
	if len(problems) != 1 || problems[0] != (Problem{ProblemLater, "pages/p.md", id}) {
		t.Fatalf("check found %+v", problems)
	}
	if _, err := s.Update("p", 1, Change{Content: text("refused")}); err == nil {
		t.Fatal("a change was saved over a later copy")
	}
	if _, _, err := s.Revert("p"); err != nil {
		t.Fatal(err)
	}
	wantProblems(t, s)

	other := must[Page](t)(s.Create("q", "T", "one", nil, Author{}))
	must[Record](t)(s.Delete("q", 1, Author{}))
	put(t, dir, revisionFile(other.ID, 3), "left by a newer database")
	wantProblems(t, s, ProblemLater)
	if _, _, err := s.Revert(other.ID); err != nil {
		t.Fatal(err)
	}
	wantProblems(t, s)
}
