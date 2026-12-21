package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

func TestMoveOwnPage(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	made := s.mustCreate(t, "alice", "garden/plan", "the plan")
	moved, err := s.Move("alice", "garden/plan", 1, "garden/2027/plan")
	if err != nil {
		t.Fatal(err)
	}
	if moved.ID != made.ID || moved.Path != "garden/2027/plan" || moved.Revision != 1 || moved.Content != "the plan" ||
		moved.Owner != "alice" || moved.MovedFrom != "" || len(moved.Warnings) != 0 {
		t.Errorf("moved: %+v", moved)
	}
	// Reading the old path reaches the page, and says where it is now.
	old, err := s.Read("bob", "garden/plan")
	if err != nil || old.Path != "garden/2027/plan" || old.MovedFrom != "garden/plan" || old.Content != "the plan" {
		t.Errorf("old path: %+v, %v", old, err)
	}
	if now, err := s.Read("bob", "garden/2027/plan"); err != nil || now.MovedFrom != "" {
		t.Errorf("new path: %+v, %v", now, err)
	}
	// Changes never go through an old path: the agent is told where the page is.
	for name, err := range map[string]error{
		"update": second(s.Update("alice", "garden/plan", 1, store.Change{Content: str("x")})),
		"delete": second(s.Delete("alice", "garden/plan", 1)),
		"move":   second(s.Move("alice", "garden/plan", 1, "elsewhere")),
	} {
		if !errors.Is(err, store.ErrNotFound) || !strings.Contains(err.Error(), "it moved to garden/2027/plan; use that path") {
			t.Errorf("%s through the old path: %v", name, err)
		}
	}
	s.unchanged(t, "garden/2027/plan", 1, "the plan")
	// The move is logged once, by its agent.
	entries, _ := s.store.Activity("alice", 10)
	moves := 0
	for _, e := range entries {
		if e.Action == "move" {
			moves++
		}
	}
	if moves != 1 {
		t.Errorf("%d moves logged: %+v", moves, entries)
	}
}

func second[T any](_ T, err error) error { return err }

func TestMoveIsRefusedBeforeAnythingHappens(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.joinWith(t, "reader", RightPagesRead)
	s.mustCreate(t, "alice", "p", "one")
	s.mustCreate(t, "alice", "taken", "")
	for _, c := range []struct {
		why, who, from string
		base           int
		to             string
		want           error
	}{
		{"no base revision", "alice", "p", 0, "q", ErrInvalid},
		{"stale revision", "alice", "p", 2, "q", store.ErrRevision},
		{"same path", "alice", "p", 1, "p", ErrInvalid},
		{"bad path", "alice", "p", 1, "Q", store.ErrInvalidPath},
		{"no such page", "alice", "nothing", 1, "q", store.ErrNotFound},
		{"read-only key", "reader", "p", 1, "q", ErrNoRight},
		{"unidentified", "", "p", 1, "q", ErrForbidden},
		// Another agent's page onto a path in use: refused before any
		// approval is asked, so a person never sees it.
		{"path in use", "bob", "p", 1, "taken", store.ErrExists},
		{"bad path, another's page", "bob", "p", 1, "Q", store.ErrInvalidPath},
		{"same path, another's page", "bob", "p", 1, "p", ErrInvalid},
	} {
		_, err := s.Move(c.who, c.from, c.base, c.to)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.why, err, c.want)
		}
	}
	s.unchanged(t, "p", 1, "one")
	if open, _ := s.store.Approvals(false, 10); len(open) != 0 {
		t.Errorf("requests were made: %+v", open)
	}
	if _, err := s.store.Redirect("p"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a redirect was left: %v", err)
	}
	// Refusals are logged.
	entries, _ := s.store.Activity("reader", 1)
	if len(entries) != 1 || entries[0].Action != "refused move" {
		t.Errorf("log: %+v", entries)
	}
}

// Moving another agent's page waits for a person, as editing it does.
func TestMovingOthersPagesWaitsForApproval(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "p", "one")
	_, err := s.Move("bob", "p", 1, "q")
	request := waiting(t, err)
	if request.Action != "move" || request.Path != "p" || request.Revision != 1 || request.Reason != ReasonNotOwner {
		t.Errorf("request: %+v", request)
	}
	what, err := DecodeRequested(request)
	if err != nil || what.NewPath != "q" {
		t.Errorf("stored: %+v, %v", what, err)
	}
	s.unchanged(t, "p", 1, "one")
	// Not before a person approves, and only by bob.
	_, err = s.ApplyApproval("bob", request.ID)
	want(t, err, store.ErrNotApproved)
	s.decide(t, request.ID, true)
	_, err = s.ApplyApproval("alice", request.ID)
	want(t, err, ErrForbidden)
	moved, err := s.ApplyApproval("bob", request.ID)
	if err != nil || moved.Path != "q" || moved.Owner != "alice" {
		t.Fatalf("applied: %+v, %v", moved, err)
	}
	_, err = s.ApplyApproval("bob", request.ID)
	want(t, err, store.ErrNotApproved)

	// An approved move is refused if the page changed since.
	_, err = s.Move("bob", "q", 1, "r")
	second := waiting(t, err)
	s.decide(t, second.ID, true)
	if _, err := s.Update("alice", "q", 1, store.Change{Content: str("two")}); err != nil {
		t.Fatal(err)
	}
	_, err = s.ApplyApproval("bob", second.ID)
	want(t, err, store.ErrRevision)
	s.unchanged(t, "q", 2, "two")
}

// A move counts toward the runaway brake.
func TestMovesCountTowardTheBrake(t *testing.T) {
	s := newService(t, brakeAt(2))
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "a", "")
	if _, err := s.Move("alice", "a", 1, "b"); err != nil {
		t.Fatal(err)
	}
	_, err := s.Move("alice", "b", 1, "c")
	want(t, err, ErrPaused)
	s.unchanged(t, "b", 1, "")
}

// A page that takes an old path warns that links to it now reach it.
func TestTakingAnOldPathWarns(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "a", "first")
	if _, err := s.Move("alice", "a", 1, "b"); err != nil {
		t.Fatal(err)
	}
	made, err := s.Create("bob", NewPage{Path: "a", Title: "T", Content: "second"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(made.Warnings, []Warning{{Code: WarningRedirectReplaced, Path: "b"}}) {
		t.Errorf("warnings: %+v", made.Warnings)
	}
	if got := made.Warnings[0].Message(i18n.New("en")); !strings.Contains(got, `the page that is now at "b"`) {
		t.Errorf("message: %q", got)
	}
	if got, err := s.Read("bob", "a"); err != nil || got.Content != "second" || got.MovedFrom != "" {
		t.Errorf("a: %+v, %v", got, err)
	}
	// Moving onto an old path warns the same way, except onto the page's own.
	s.mustCreate(t, "bob", "c", "")
	if _, err := s.Move("bob", "c", 1, "d"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("bob", "a", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move("alice", "b", 1, "a"); err != nil {
		t.Fatal(err)
	}
	moved, err := s.Move("bob", "d", 1, "b")
	if err != nil || !slices.Equal(moved.Warnings, []Warning{{Code: WarningRedirectReplaced, Path: "a"}}) {
		t.Errorf("onto another page's old path: %+v, %v", moved.Warnings, err)
	}
	back, err := s.Move("bob", "b", 1, "d")
	if err != nil || len(back.Warnings) != 0 {
		t.Errorf("onto its own old path: %+v, %v", back.Warnings, err)
	}
}

// Old paths keep leading to the page through every move, until it is
// trashed; then the agent is told.
func TestRedirectsFollowThePage(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "a", "text")
	for _, step := range [][2]string{{"a", "b"}, {"b", "c"}} {
		if _, err := s.Move("alice", step[0], 1, step[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, old := range []string{"a", "b"} {
		if got, err := s.Read("alice", old); err != nil || got.Path != "c" || got.MovedFrom != old {
			t.Errorf("%s: %+v, %v", old, got, err)
		}
	}
	trashed, err := s.Delete("alice", "c", 1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Read("alice", "a")
	if !errors.Is(err, store.ErrNotFound) || !strings.Contains(err.Error(), "it moved to c, which is now in the trash") {
		t.Errorf("after trashing: %v", err)
	}
	// Restored somewhere new, every old path leads there.
	if _, err := s.Restore("alice", trashed.ID, "d"); err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"a", "b", "c"} {
		if got, err := s.Read("alice", old); err != nil || got.Path != "d" {
			t.Errorf("%s: %+v, %v", old, got, err)
		}
	}
	// A path that never had a page says only that.
	_, err = s.Read("alice", "never")
	if !errors.Is(err, store.ErrNotFound) || strings.Contains(err.Error(), "moved") {
		t.Errorf("never: %v", err)
	}
}

// Links reach a page through its old paths.
func TestLinksFollowRedirects(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "a", "")
	if _, err := s.Move("alice", "a", 1, "b"); err != nil {
		t.Fatal(err)
	}
	// Written after the move, with the old path: the link still works.
	s.mustCreate(t, "bob", "x", "[old](/a) and [gone](/nothing)")
	s.mustCreate(t, "bob", "y", "[new](/b)")
	got, err := s.Links("bob", "x")
	if want := []LinkOut{{Path: "a", Found: true, MovedTo: "b"}, {Path: "nothing"}}; err != nil || !slices.Equal(got.Out, want) {
		t.Errorf("x links to: %+v, %v", got.Out, err)
	}
	got, err = s.Links("bob", "b")
	if err != nil || !got.Found || got.MovedTo != "" || !slices.Equal(paths(got.In), []string{"x", "y"}) || got.InTotal != 2 {
		t.Errorf("b: %+v, %v", got, err)
	}
	got, err = s.Links("bob", "a")
	if err != nil || got.Found || got.MovedTo != "b" || !slices.Equal(paths(got.In), []string{"x"}) {
		t.Errorf("a: %+v, %v", got, err)
	}
	// Trashing counts links to its old paths too.
	r, err := s.Delete("alice", "b", 1)
	if err != nil || !slices.Equal(r.Warnings, []Warning{{Code: WarningLinked, Value: 2}}) {
		t.Errorf("trash: %+v, %v", r.Warnings, err)
	}
	got, _ = s.Links("bob", "x")
	if want := []LinkOut{{Path: "a"}, {Path: "nothing"}}; !slices.Equal(got.Out, want) {
		t.Errorf("after trashing, x links to: %+v", got.Out)
	}
}

func TestUndoPutsMovedPagesBack(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	start := time.Now().Add(-time.Minute)
	s.mustCreate(t, "alice", "moved", "one")
	s.mustCreate(t, "alice", "edited", "one")
	s.mustCreate(t, "alice", "binned", "one")
	s.mustCreate(t, "alice", "blocked", "one")
	// bob moves one page; moves and edits another; moves and trashes a third;
	// moves a fourth, whose old path someone else then takes.
	mustDo := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	mustDo(second(s.Move("bob", "moved", 1, "m2")))
	mustDo(second(s.Move("bob", "edited", 1, "e2")))
	mustDo(second(s.Update("bob", "e2", 1, store.Change{Content: str("two")})))
	mustDo(second(s.Move("bob", "binned", 1, "b2")))
	mustDo(second(s.Delete("bob", "b2", 1)))
	mustDo(second(s.Move("bob", "blocked", 1, "x2")))
	s.mustCreate(t, "alice", "blocked", "a new page here")
	// bob brings back a page alice trashed, and moves it: it goes back to the
	// trash, where it is. And a page bob made, moved and trashed stays there.
	s.mustCreate(t, "alice", "restored", "one")
	gone, err := s.Delete("alice", "restored", 1)
	mustDo(err)
	mustDo(second(s.Restore("bob", gone.ID, "")))
	mustDo(second(s.Move("bob", "restored", 1, "r2")))
	mustDo(second(s.Create("bob", NewPage{Path: "c1", Title: "T"})))
	mustDo(second(s.Move("bob", "c1", 1, "c2")))
	mustDo(second(s.Delete("bob", "c2", 1)))

	steps, err := PlanUndo(s.store.Access, "bob", start)
	if err != nil {
		t.Fatal(err)
	}
	want := "m2:move moved | e2:revert 1 move edited | b2:restore move binned | x2:skip path_taken | r2:trash | c2:skip nothing"
	if got := plan(steps); got != want {
		t.Errorf("plan:\n%s\nwant\n%s", got, want)
	}
	if _, err := s.Undo("bob", start); err != nil {
		t.Fatal(err)
	}
	s.unchanged(t, "moved", 1, "one")
	s.unchanged(t, "edited", 3, "one")
	s.unchanged(t, "binned", 1, "one")
	s.unchanged(t, "x2", 1, "one")
	s.unchanged(t, "blocked", 1, "a new page here")
	// The person's moves leave redirects, as any move does, and are logged.
	if got, err := s.Read("alice", "m2"); err != nil || got.Path != "moved" {
		t.Errorf("m2: %+v, %v", got, err)
	}
	entries, _ := s.store.Activity(store.Person, 10)
	var moves []string
	for _, e := range entries {
		if e.Action == "move" {
			moves = append(moves, e.Path+" "+e.Detail)
		}
	}
	slices.Sort(moves)
	if want := []string{"binned from b2, undo of bob", "edited from e2, undo of bob", "moved from m2, undo of bob"}; !slices.Equal(moves, want) {
		t.Errorf("person's moves: %q", moves)
	}
	// Undoing again changes nothing: the person's work is the newest.
	steps, _ = PlanUndo(s.store.Access, "bob", start)
	for _, step := range steps {
		if step.Skip == "" {
			t.Errorf("a second undo would act: %+v", step)
		}
	}
}

// Undo never moves a page someone else changed after the agent.
func TestUndoLeavesAPageOthersMovedAlone(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	start := time.Now().Add(-time.Minute)
	s.mustCreate(t, "alice", "p", "one")
	if _, err := s.Move("bob", "p", 1, "q"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move("alice", "q", 1, "r"); err != nil {
		t.Fatal(err)
	}
	steps, _ := PlanUndo(s.store.Access, "bob", start)
	if got := plan(steps); got != "r:skip others alice" {
		t.Errorf("plan: %s", got)
	}
}

// A page made at an old path wins while it is there: links to that path are
// its own, so moving the old page again does not "fix" them, and the old
// page does not count them. Once the new page is trashed, the old path leads
// to the old page again and links through it work (open question 26: they
// gave 404, found by a test agent, 2026-12-02).
func TestAPageAtAnOldPathCoversItsRedirect(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	first := s.mustCreate(t, "alice", "p", "first")
	if _, err := s.Move("alice", "p", 1, "q"); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "bob", "notes", "See [it](/p).")
	if _, err := s.Create("bob", NewPage{Path: "p", Title: "T", Content: "second"}); err != nil {
		t.Fatal(err)
	}

	moved, err := s.Move("alice", "q", 1, "r")
	if err != nil || len(moved.LinksFixed) != 0 {
		t.Fatalf("moving the old page fixed links that mean the new one: %v %v", moved.LinksFixed, err)
	}
	links, err := s.Links("alice", "r")
	if err != nil || len(links.In) != 0 || !slices.Equal(links.OldPaths, []string{"q"}) {
		t.Errorf("while covered: linked from %v, old paths %v, %v", links.In, links.OldPaths, err)
	}

	if _, err := s.Delete("bob", "p", 1); err != nil {
		t.Fatal(err)
	}
	got, err := s.Read("alice", "p")
	if err != nil || got.ID != first.ID || got.MovedFrom != "p" {
		t.Errorf("p after the page there was trashed: %+v, %v", got, err)
	}
	links, err = s.Links("alice", "r")
	if err != nil || len(links.In) != 1 || links.In[0].Path != "notes" || !slices.Equal(links.OldPaths, []string{"p", "q"}) {
		t.Errorf("uncovered: linked from %v, old paths %v, %v", links.In, links.OldPaths, err)
	}
	if out, err := s.Links("bob", "notes"); err != nil || len(out.Out) != 1 || out.Out[0].MovedTo != "r" {
		t.Errorf("the link in notes: %+v, %v", out.Out, err)
	}
}
