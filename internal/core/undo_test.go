package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// plan is a short description of an undo plan, page by page.
func plan(steps []UndoStep) string {
	var out []string
	for _, s := range steps {
		what := s.Path + ":"
		if s.Skip != "" {
			what += "skip " + s.Skip + " " + strings.Join(s.Others, ",")
		}
		if s.Restore {
			what += "restore "
		}
		if s.RevertTo > 0 {
			what += "revert " + string(rune('0'+s.RevertTo)) + " "
		}
		if s.MoveTo != "" {
			what += "move " + s.MoveTo + " "
		}
		if s.Trash {
			what += "trash "
		}
		out = append(out, strings.TrimSpace(what))
	}
	return strings.Join(out, " | ")
}

func TestUndoPutsBackOneAgentsWork(t *testing.T) {
	s := newService(t, approvalsOff) // bob may change alice's pages here
	s.joinAll(t, "alice", "bob")
	create := func(who, path, content string) store.Record {
		t.Helper()
		r, err := s.Create(who, NewPage{Path: path, Title: "T " + path, Content: content, Tags: []string{"kept"}})
		if err != nil {
			t.Fatal(err)
		}
		return r.Record
	}
	update := func(who, path string, base int, content string) {
		t.Helper()
		if _, err := s.Update(who, path, base, store.Change{Content: &content, Tags: &[]string{"bobs"}}); err != nil {
			t.Fatal(err)
		}
	}
	trash := func(who, path string, base int) {
		t.Helper()
		if _, err := s.Delete(who, path, base); err != nil {
			t.Fatal(err)
		}
	}
	create("alice", "edited", "alice's text")
	create("alice", "trashed", "alice's page")
	binned := create("alice", "binned", "alice threw this away")
	trash("alice", "binned", 1)
	create("alice", "shared", "alice's")
	time.Sleep(time.Millisecond)
	since := time.Now()

	update("bob", "edited", 1, "bob 1")
	update("bob", "edited", 2, "bob 2")
	create("bob", "bobs-own", "bob made this")
	trash("bob", "trashed", 1)
	if _, err := s.Restore("bob", binned.ID, ""); err != nil {
		t.Fatal(err)
	}
	create("bob", "short-lived", "x")
	trash("bob", "short-lived", 1)
	update("bob", "shared", 1, "bob's")
	update("alice", "shared", 2, "alice again") // alice's later work must survive

	steps, err := PlanUndo(s.store.Access, "bob", since)
	if err != nil {
		t.Fatal(err)
	}
	want := "edited:revert 1 | bobs-own:trash | trashed:restore | binned:trash | short-lived:skip nothing | shared:skip others alice"
	if got := plan(steps); got != want {
		t.Fatalf("plan:\n got %s\nwant %s", got, want)
	}
	// Planning changes nothing.
	if p, _ := s.read("edited"); p.Content != "bob 2" {
		t.Fatal("planning changed a page")
	}

	done, err := s.Undo("bob", since)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range done {
		if step.Error != "" || (step.Skip == "") != step.Done {
			t.Errorf("%s: %+v", step.Path, step)
		}
	}
	edited, _ := s.read("edited")
	if edited.Content != "alice's text" || edited.Revision != 4 || edited.UpdatedBy != store.Person ||
		!slices.Equal(edited.Tags, []string{"kept"}) || edited.Owner != "alice" {
		t.Errorf("edited: %+v", edited.Page)
	}
	if p, err := s.read("trashed"); err != nil || p.Content != "alice's page" {
		t.Errorf("trashed page not back: %+v %v", p.Page, err)
	}
	for _, gone := range []string{"bobs-own", "binned", "short-lived"} {
		if _, err := s.read(gone); err == nil {
			t.Errorf("%s is still in use", gone)
		}
	}
	if p, _ := s.read("shared"); p.Content != "alice again" {
		t.Errorf("alice's later work was undone: %q", p.Content)
	}
	// Nothing was erased: bob's versions are still in the history.
	if old, err := s.store.Revision(edited.ID, 3); err != nil || old.Content != "bob 2" {
		t.Errorf("history: %+v %v", old, err)
	}
	all, _ := s.store.Activity(store.Person, 20)
	var entries []store.Entry
	for _, e := range all {
		if e.Action != "invite" { // the invites from setting up
			entries = append(entries, e)
		}
	}
	for _, e := range entries {
		if e.Detail != "undo of bob" {
			t.Errorf("log: %+v", e)
		}
	}
	if len(entries) != 4 {
		t.Errorf("%d undo changes logged, want 4: %+v", len(entries), entries)
	}

	// Undoing again changes nothing: the person's undo is now the latest work.
	again, err := s.Undo("bob", since)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range again {
		if step.Done {
			t.Errorf("undone twice: %+v", step)
		}
	}
	if p, _ := s.read("edited"); p.Revision != 4 {
		t.Errorf("edited changed again: revision %d", p.Revision)
	}
}

func TestUndoLeavesAlonePagesItCannotPutBack(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, newService(t, approvalsOff).Settings())
	s.joinAll(t, "alice", "bob")

	// bob trashes a page, and alice makes a new page at its path.
	if _, err := s.Create("bob", NewPage{Path: "spot", Title: "T"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Create("taken", "T", "alice's", nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	since := time.Now()
	if _, err := s.Delete("bob", "taken", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("alice", NewPage{Path: "taken", Title: "New"}); err != nil {
		t.Fatal(err)
	}

	// bob edits a page, then a person accepts an edit made outside Fipni: the
	// person's later work, so the page is left alone and listed (M13, 35).
	if _, err := st.Create("outside", "T", "one", nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("bob", "outside", 1, store.Change{Content: str("bob")}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "pages", "outside.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), "bob", "edited by hand", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Accept("outside"); err != nil {
		t.Fatal(err)
	}

	steps, err := PlanUndo(st.Access, "bob", since)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := plan(steps), "taken:skip path_taken | outside:skip others person"; got != want {
		t.Errorf("plan:\n got %s\nwant %s", got, want)
	}
	if done, _ := s.Undo("bob", since); done[0].Done || done[1].Done {
		t.Errorf("undo did something: %+v", done)
	}
}

// A page that changes between the plan and its step is left alone: the step
// says which revision it expects, and refuses if the page has moved on.
func TestUndoStepRefusesAPageThatMovedOn(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	page, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "p", 1, store.Change{Content: str("two")}); err != nil {
		t.Fatal(err)
	}
	err = s.undoOne(&UndoStep{PageID: page.ID, Path: "p", RevertTo: 1, Expect: 1}, "test")
	want(t, err, store.ErrRevision)
	s.unchanged(t, "p", 2, "two")

	if _, err := s.Delete("alice", "p", 2); err != nil {
		t.Fatal(err)
	}
	err = s.undoOne(&UndoStep{PageID: page.ID, Path: "p", Restore: true, Expect: 1}, "test")
	want(t, err, store.ErrRevision)
	if trash, _ := s.store.Trash(); len(trash) != 1 {
		t.Errorf("restored a page that moved on: %+v", trash)
	}
}
