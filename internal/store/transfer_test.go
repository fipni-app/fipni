package store

import (
	"slices"
	"testing"
)

// dismissed is every dismissal's fingerprints, by code.
func dismissed(t *testing.T, s *Store) map[string]string {
	t.Helper()
	return must[map[string]string](t)(s.TidyDismissals())
}

// dismiss saves a dismissal with these fingerprints.
func dismiss(t *testing.T, s *Store, code, fingerprints string) {
	t.Helper()
	if err := s.DismissTidy(TidyDismissal{Code: code, Kind: "near_copy", About: "a b", Fingerprints: fingerprints}); err != nil {
		t.Fatal(err)
	}
}

// transfer gives a page to another owner, as a person's transfer does.
func transfer(s *Store, path string, base int, to string) (Page, error) {
	return s.Update(path, base, Change{Owner: &to, By: Person, Note: "owner alice to " + to, TransferOwner: true})
}

// After a page is given to another owner, the dismissals that held still hold:
// the page's new fingerprint stands where the old one did, and nothing else in
// them changes. One that had already stopped holding still does not hold. Any
// other change of the page touches none of them.
func TestATransferCarriesTheDismissals(t *testing.T) {
	s := open(t, t.TempDir())
	a := must[Page](t)(s.Create("a", "A", "text a", nil, Author{Name: "alice"}))
	b := must[Page](t)(s.Create("b", "B", "text b", nil, Author{Name: "alice"}))
	dismiss(t, s, "n-00000001", a.Hash+" "+b.Hash)
	dismiss(t, s, "s-00000002", a.Hash)
	dismiss(t, s, "n-00000003", "an-older-fingerprint "+b.Hash)
	dismiss(t, s, "t-00000004", "version 1")
	dismiss(t, s, "b-00000005", "")

	a2 := must[Page](t)(transfer(s, "a", 1, "bob"))
	if a2.Hash == a.Hash || a2.Owner != "bob" || a2.Content != "text a" || a2.Revision != 2 {
		t.Fatalf("after the transfer: %+v", a2)
	}
	want := map[string]string{"n-00000001": a2.Hash + " " + b.Hash, "s-00000002": a2.Hash,
		"n-00000003": "an-older-fingerprint " + b.Hash, "t-00000004": "version 1", "b-00000005": ""}
	same := func(when string) {
		t.Helper()
		got := dismissed(t, s)
		for code, fingerprints := range want {
			if got[code] != fingerprints {
				t.Errorf("%s: %s is %q, want %q", when, code, got[code], fingerprints)
			}
		}
	}
	same("after the first page")
	b2 := must[Page](t)(transfer(s, "b", 1, "bob"))
	want["n-00000001"], want["n-00000003"] = a2.Hash+" "+b2.Hash, "an-older-fingerprint "+b2.Hash
	same("after the second page")

	// A real edit, and a change of owner that an agent made, carry nothing.
	must[Page](t)(s.Update("a", 2, Change{Content: text("another text"), By: "bob"}))
	owner := "alice"
	must[Page](t)(s.Update("b", 2, Change{Owner: &owner, By: "bob"}))
	same("after two ordinary changes")
}

// The power goes at each step of a transfer. After a restart the page and its
// dismissals are both as before, or both as after: never one without the
// other.
func TestATransferCutOffKeepsPageAndDismissalsInStep(t *testing.T) {
	for _, step := range []string{stepNoted, stepCopied, stepFiles} {
		t.Run("cut after "+step, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			old := must[Page](t)(s.Create("a", "A", "text a", nil, Author{Name: "alice"}))
			dismiss(t, s, "s-00000001", old.Hash)
			reached := false
			s.crash = func(now string) error {
				if now == step {
					reached = true
					return errPowerCut
				}
				return nil
			}
			_, err := transfer(s, "a", 1, "bob")
			wantErr(t, err, errPowerCut)
			if !reached {
				t.Fatal("the step was never reached")
			}
			s.Close()

			s = open(t, dir)
			wantProblems(t, s)
			page := must[Page](t)(s.Get("a"))
			owner := "alice"
			if step == stepFiles {
				owner = "bob" // the files changed, so the restart finishes it
			}
			if page.Owner != owner {
				t.Errorf("the owner is %q, want %q", page.Owner, owner)
			}
			if got := dismissed(t, s)["s-00000001"]; got != page.Hash {
				t.Errorf("the dismissal no longer holds: %q, the page is %q", got, page.Hash)
			}
			if step == stepFiles {
				return
			}
			again := must[Page](t)(transfer(s, "a", 1, "bob"))
			if got := dismissed(t, s)["s-00000001"]; got != again.Hash || again.Owner != "bob" {
				t.Errorf("after doing it again: owner %q, dismissal %q, page %q", again.Owner, got, again.Hash)
			}
		})
	}
}

// A transfer has an action of its own in the log. Undo counts it as later work,
// page history shows it, and the brake does not count it.
func TestATransferInTheLog(t *testing.T) {
	s := open(t, t.TempDir())
	page := must[Page](t)(s.Create("a", "A", "text a", nil, Author{Name: "alice"}))
	must[Page](t)(transfer(s, "a", 1, "bob"))
	actions := func(entries []Entry) (out []string) {
		for _, e := range entries {
			out = append(out, e.Agent+" "+e.Action+" "+e.Detail)
		}
		return out
	}
	history := must[[]Entry](t)(s.PageLog(page.ID))
	if got := actions(history); !slices.Equal(got, []string{"alice create ", "person transfer_owner owner alice to bob"}) || history[1].Revision != 2 {
		t.Errorf("history: %q", got)
	}
	if got := actions(must[[]Entry](t)(s.PageChangesAfter(page.ID, history[0].ID))); !slices.Equal(got, []string{"person transfer_owner owner alice to bob"}) {
		t.Errorf("later work: %q", got)
	}
	if n := must[int](t)(s.RecentChanges(Person, 1<<40)); n != 0 {
		t.Errorf("the brake counts %d changes by a transfer", n)
	}
}

// PagesInUse is every page but those in the trash, with only the database open.
func TestPagesInUse(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Page](t)(s.Create("b", "B", "x", nil, Author{Name: "alice"}))
	must[Page](t)(s.Create("a", "A", "x", nil, Author{Name: "alice"}))
	must[Page](t)(s.Create("gone", "G", "x", nil, Author{Name: "alice"}))
	must[Record](t)(s.Delete("gone", 1, Author{Name: "alice"}))
	a := must[*Access](t)(OpenAccess(dir))
	defer a.Close()
	var paths []string
	for _, r := range must[[]Record](t)(a.PagesInUse()) {
		paths = append(paths, r.Path+" "+r.Owner)
	}
	if !slices.Equal(paths, []string{"a alice", "b alice"}) {
		t.Errorf("pages in use: %q", paths)
	}
}
