package core

import (
	"fmt"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// M13, finding 9: an orphan page stays dismissed when it is edited, and the
// person can see every warning, uncut.

// An orphan page stays dismissed when it is edited, and when it is linked
// and unlinked again: its code alone decides. A dismissal saved before M13,
// with the page's fingerprint of then, still hides it after an edit; it was
// shown again under M12. Dismissing it again saves nothing.
func TestOrphanDismissalOutlivesAnEdit(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	s.mustCreate(t, "alice", "lonely", "Nothing links here.")
	s.mustCreate(t, "alice", "old", "Nothing links here either.")
	at := time.Now()
	person := func() TidyReport {
		t.Helper()
		r, err := PersonTidyOf(s.store.Access, dir, settings, at)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	lonely, _ := s.store.Get("lonely")
	got, err := dismissOne(s.store.Access, dir, settings, OrphanCode(lonely.Record), at)
	if err != nil || !got.Lasting || got.Already {
		t.Fatalf("dismiss: %+v %v", got, err)
	}
	s.edit(t, "lonely")
	if r := person(); fmt.Sprint(paths(r.Orphans)) != "[old]" || r.Dismissed != 1 {
		t.Errorf("after an edit: %v, dismissed %d", paths(r.Orphans), r.Dismissed)
	}
	s.mustCreate(t, "alice", "hub", "See [lonely](/lonely).")
	hub, _ := s.store.Get("hub")
	if _, err := s.Update("alice", "hub", hub.Revision, store.Change{Content: str("Links to nothing now.")}); err != nil {
		t.Fatal(err)
	}
	if r := person(); fmt.Sprint(paths(r.Orphans)) != "[old hub]" || r.Dismissed != 1 {
		t.Errorf("linked and unlinked: %v, dismissed %d", paths(r.Orphans), r.Dismissed)
	}

	old, _ := s.store.Get("old")
	if err := s.store.DismissTidy(store.TidyDismissal{Code: OrphanCode(old.Record), Kind: TidyOrphan, About: "old",
		Fingerprints: old.Hash}); err != nil {
		t.Fatal(err)
	}
	s.edit(t, "old")
	if r := person(); fmt.Sprint(paths(r.Orphans)) != "[hub]" || r.Dismissed != 2 {
		t.Errorf("a dismissal from before M13, after an edit: %v, dismissed %d", paths(r.Orphans), r.Dismissed)
	}
	if got, err := dismissOne(s.store.Access, dir, settings, OrphanCode(old.Record), at); err != nil || !got.Already {
		t.Errorf("dismissed again: %+v %v", got, err)
	}
}

// PersonTidyAll cuts no list: every page alone, and every page of a folder
// of orphans; PersonTidyOf, the health page's and the agents' check cut at 50,
// a folder line counting as one.
func TestPersonTidyAll(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	for i := range 60 {
		s.mustCreate(t, "alice", fmt.Sprintf("top-%02d", i), fmt.Sprintf("Page number %d.", i))
	}
	for i := range 12 {
		s.mustCreate(t, "alice", fmt.Sprintf("import/%02d", i), fmt.Sprintf("Old page number %d.", i))
	}
	at := time.Now()
	cut, err := PersonTidyOf(s.store.Access, dir, settings, at)
	if err != nil {
		t.Fatal(err)
	}
	all, err := PersonTidyAll(s.store.Access, dir, settings, at)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := s.Tidy("alice", at)
	if err != nil {
		t.Fatal(err)
	}
	for who, r := range map[string]TidyReport{"cut": cut, "agents": agents} {
		if len(r.OrphanFolders) != 1 || len(r.Orphans) != maxTidy-1 || r.OrphansAloneTotal != 60 || r.OrphansTotal != 72 {
			t.Errorf("%s: %d folders, %d of %d alone", who, len(r.OrphanFolders), len(r.Orphans), r.OrphansAloneTotal)
		}
	}
	if len(all.OrphanFolders) != 1 || len(all.OrphanFolders[0].Pages) != 12 || len(all.Orphans) != 60 || all.OrphansTotal != 72 {
		t.Errorf("all: %d folders, %d alone of %d", len(all.OrphanFolders), len(all.Orphans), all.OrphansAloneTotal)
	}
}
