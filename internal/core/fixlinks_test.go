package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// fakeSecret builds a password-shaped line while the test runs, so no file
// holds one.
func fakeSecret() string { return "pass" + "word=" + strings.Repeat("Zq7", 4) }

func TestMoveFixesLinksEverywhere(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, config.Default())
	s.joinAll(t, "alice", "bob", "carol")

	s.mustCreate(t, "alice", "plan0", "")
	if _, err := s.Move("alice", "plan0", 1, "garden/plan"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "garden/plan", 1, store.Change{Content: str("[me](/garden/plan)")}); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "bob", "notes", "[plan](/garden/plan) and [beds](/garden/plan#beds)\n")
	s.mustCreate(t, "carol", "older", "Written with the first path: [plan](/plan0).")
	s.mustCreate(t, "carol", "unsure", "[a](/garden/plan) [b](/garden&#47;plan)")
	s.mustCreate(t, "carol", "code", "`[plan](/garden/plan)`")
	s.mustCreate(t, "carol", "other", "[rake](/tools/rake)")
	// Two pages saved before the checks they would now fail: one with a
	// secret-looking line, one whose file was then edited by hand.
	if _, err := st.Create("legacy", "T", fakeSecret()+"\n[plan](/garden/plan)", nil, store.Author{Name: "carol"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Create("edited", "T", "[plan](/garden/plan)", nil, store.Author{Name: "carol"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "edited.md"), []byte("by hand"), 0o600); err != nil {
		t.Fatal(err)
	}
	// And one whose page file is good but whose saved copy was damaged: it is
	// left for the person, as an edit of it would be.
	damaged, err := st.Create("damaged", "T", "[plan](/garden/plan)", nil, store.Author{Name: "carol"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "revisions", damaged.ID, "1.md"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}

	moved, err := s.Move("alice", "garden/plan", 2, "garden/2027/plan")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"garden/2027/plan", "notes", "older"}; !slices.Equal(moved.LinksFixed, want) {
		t.Errorf("fixed: %v, want %v", moved.LinksFixed, want)
	}
	wantNot := []NotFixed{{"damaged", NotFixedOutside}, {"edited", NotFixedOutside}, {"legacy", NotFixedSecret}, {"unsure", NotFixedUnsure}}
	if !slices.Equal(moved.LinksNotFixed, wantNot) {
		t.Errorf("not fixed: %v", moved.LinksNotFixed)
	}
	// The moved page's own link, read back from the result.
	if moved.Content != "[me](/garden/2027/plan)" || moved.Revision != 3 {
		t.Errorf("moved page: %+v", moved.Page)
	}
	s.unchanged(t, "notes", 2, "[plan](/garden/2027/plan) and [beds](/garden/2027/plan#beds)\n")
	s.unchanged(t, "older", 2, "Written with the first path: [plan](/garden/2027/plan).")
	s.unchanged(t, "unsure", 1, "[a](/garden/plan) [b](/garden&#47;plan)")
	s.unchanged(t, "code", 1, "`[plan](/garden/plan)`")
	s.unchanged(t, "other", 1, "[rake](/tools/rake)")
	s.unchanged(t, "damaged", 1, "[plan](/garden/plan)")
	if p, _ := st.Revision(mustRecord(t, s, "legacy").ID, 2); p.Content != "" {
		t.Error("the legacy page was changed")
	}

	// Fixed pages keep their owners, are saved under alice's name, and are
	// logged as link fixes; nobody was asked to approve bob's page.
	notes, _ := s.read("notes")
	if notes.Owner != "bob" || notes.UpdatedBy != "alice" {
		t.Errorf("notes: %+v", notes.Record)
	}
	if open, _ := st.Approvals(false, 10); len(open) != 0 {
		t.Errorf("requests were made: %+v", open)
	}
	var fixes []string
	entries, _ := st.Activity("alice", 20)
	for _, e := range entries {
		if e.Action == store.ActionFixLinks {
			fixes = append(fixes, e.Path+": "+e.Detail)
		}
	}
	slices.Sort(fixes)
	note := "links fixed: garden/plan moved to garden/2027/plan"
	// The first move had no links to fix: nothing linked to plan0 then.
	if want := []string{"garden/2027/plan: " + note, "notes: " + note, "older: " + note}; !slices.Equal(fixes, want) {
		t.Errorf("log: %q", fixes)
	}
	// The links that were not changed still reach the page.
	if got, err := s.Links("carol", "unsure"); err != nil || got.Out[0].MovedTo != "garden/2027/plan" {
		t.Errorf("unsure links: %+v, %v", got.Out, err)
	}
}

func mustRecord(t *testing.T, s *Service, path string) store.Record {
	t.Helper()
	r, err := s.store.Get(path)
	if err != nil {
		t.Fatal(err)
	}
	return r.Record
}

// Link fixes follow from a move, which counts toward the brake: they do not.
func TestLinkFixesDoNotTripTheBrake(t *testing.T) {
	s := newService(t, brakeAt(7))
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "a", "")
	for _, p := range []string{"l1", "l2", "l3", "l4"} {
		s.mustCreate(t, "alice", p, "[a](/a)")
	}
	moved, err := s.Move("alice", "a", 1, "b")
	if err != nil || len(moved.LinksFixed) != 4 {
		t.Fatalf("%v, %v", moved.LinksFixed, err)
	}
	// Five pages and a move are six changes; the four fixes do not count, so
	// a seventh change is allowed, and only an eighth is refused.
	if _, err := s.Create("alice", NewPage{Path: "c", Title: "T"}); err != nil {
		t.Fatalf("the seventh change: %v", err)
	}
	_, err = s.Create("alice", NewPage{Path: "d", Title: "T"})
	want(t, err, ErrPaused)
}

// An approved move fixes links too, under the agent that asked.
func TestApprovedMoveFixesLinks(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "a", "")
	s.mustCreate(t, "alice", "l", "[a](/a)")
	_, err := s.Move("bob", "a", 1, "b")
	request := waiting(t, err)
	s.unchanged(t, "l", 1, "[a](/a)")
	s.decide(t, request.ID, true)
	moved, err := s.ApplyApproval("bob", request.ID)
	if err != nil || !slices.Equal(moved.LinksFixed, []string{"l"}) {
		t.Fatalf("%+v, %v", moved, err)
	}
	if l, _ := s.read("l"); l.Content != "[a](/b)" || l.UpdatedBy != "bob" || l.Owner != "alice" {
		t.Errorf("l: %+v", l.Page)
	}
}

// Undoing the agent that moved a page puts the page and its links back.
func TestUndoPutsLinksBack(t *testing.T) {
	s := newService(t, approvalsOff) // alice may move bob's page here
	s.joinAll(t, "alice", "bob")
	start := time.Now().Add(-time.Minute)
	s.mustCreate(t, "bob", "a", "")
	s.mustCreate(t, "bob", "mine", "[a](/a)")
	s.mustCreate(t, "bob", "later", "[a](/a)")
	if _, err := s.Move("alice", "a", 1, "b"); err != nil {
		t.Fatal(err)
	}
	// bob changes one of the fixed pages afterwards: undo leaves it alone,
	// and its link reaches the page through the redirect.
	if _, err := s.Update("bob", "later", 2, store.Change{Content: str("[a](/b) and more")}); err != nil {
		t.Fatal(err)
	}
	steps, err := PlanUndo(s.store.Access, "alice", start)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan(steps); got != "b:move a | later:skip others bob | mine:revert 1" {
		t.Errorf("plan: %s", got)
	}
	if _, err := s.Undo("alice", start); err != nil {
		t.Fatal(err)
	}
	s.unchanged(t, "a", 1, "")
	s.unchanged(t, "mine", 3, "[a](/a)")
	s.unchanged(t, "later", 3, "[a](/b) and more")
	if got, err := s.Links("bob", "later"); err != nil || got.Out[0].MovedTo != "a" {
		t.Errorf("later's link: %+v, %v", got.Out, err)
	}
}

// An agent whose page had its links fixed sees it at its next start.
func TestLinkFixesShowAtSessionStart(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.StartSession("bob", "en"); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "alice", "a", "")
	s.mustCreate(t, "bob", "mine", "[a](/a)")
	if _, err := s.Move("alice", "a", 1, "b"); err != nil {
		t.Fatal(err)
	}
	got, err := s.StartSession("bob", "en")
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, e := range got.Changes {
		seen = append(seen, e.Agent+" "+e.Action+" "+e.Path)
	}
	if want := []string{"alice fix_links mine", "alice move b", "alice create a"}; !slices.Equal(seen, want) {
		t.Errorf("changes: %q", seen)
	}
}
