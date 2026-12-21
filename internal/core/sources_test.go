package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

func TestSourcesComeBackWithThePage(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	given := []store.Source{{From: "ss -ltnp on this PC", Checked: "2026-12-01"}, {From: "the router's manual, page 12"}}
	made, err := s.Create("alice", NewPage{Path: "network/ports", Title: "Ports", Content: "8765 is Fipni.", Sources: given})
	if err != nil || !slices.Equal(made.Sources, given) {
		t.Fatalf("made: %+v, %v", made.Sources, err)
	}
	read, _ := s.Read("alice", "network/ports")
	if !slices.Equal(read.Sources, given) {
		t.Errorf("read: %+v", read.Sources)
	}
	// Leaving sources out of a change keeps them; an empty list removes them;
	// sources alone are a change.
	if r, err := s.Update("alice", "network/ports", 1, store.Change{Content: str("8765 and 8766.")}); err != nil || !slices.Equal(r.Sources, given) {
		t.Errorf("kept: %+v, %v", r.Sources, err)
	}
	more := append(slices.Clone(given), store.Source{From: "/network/firewall", Checked: "2026-11-30"})
	if r, err := s.Update("alice", "network/ports", 2, store.Change{Sources: &more}); err != nil || !slices.Equal(r.Sources, more) {
		t.Errorf("changed: %+v, %v", r.Sources, err)
	}
	if r, err := s.Update("alice", "network/ports", 3, store.Change{Sources: &[]store.Source{}}); err != nil || len(r.Sources) != 0 || r.Sources == nil {
		t.Errorf("removed: %#v, %v", r.Sources, err)
	}
	// Each version keeps its own.
	if old, _ := s.Revision("alice", made.ID, 3); !slices.Equal(old.Sources, more) {
		t.Errorf("revision 3: %+v", old.Sources)
	}
}

func TestSourcesAreChecked(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "p", "one")
	many := make([]store.Source, MaxSources+1)
	for i := range many {
		many[i].From = "somewhere"
	}
	for why, list := range map[string][]store.Source{
		"too many":       many,
		"empty":          {{From: "  "}},
		"too long":       {{From: strings.Repeat("é", 301)}},
		"two lines":      {{From: "one\ntwo"}},
		"line separator": {{From: "one two"}},
		"not a day":      {{From: "x", Checked: "yesterday"}},
		"no such day":    {{From: "x", Checked: "2026-13-01"}},
		"day and time":   {{From: "x", Checked: "2026-12-01T10:00:00Z"}},
		"not text":       {{From: "\xff"}},
	} {
		_, err := s.Create("alice", NewPage{Path: "new", Title: "T", Sources: list})
		want(t, err, ErrInvalid)
		_, err = s.Update("alice", "p", 1, store.Change{Sources: &list})
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", why, err)
		}
	}
	// Exactly at the limits is fine.
	most := make([]store.Source, MaxSources)
	for i := range most {
		most[i].From = strings.Repeat("é", 300)
	}
	if _, err := s.Update("alice", "p", 1, store.Change{Sources: &most}); err != nil {
		t.Errorf("at the limits: %v", err)
	}
	// A secret in a source is refused, saying which source, never the value.
	secret := []store.Source{{From: "fine"}, {From: fakeSecret()}}
	_, err := s.Update("alice", "p", 2, store.Change{Sources: &secret})
	if !errors.Is(err, ErrSecretLike) || !strings.Contains(err.Error(), "in the sources, line 2") || strings.Contains(err.Error(), "Zq7") {
		t.Errorf("secret: %v", err)
	}
	_, err = s.Create("alice", NewPage{Path: "new", Title: "T", Sources: secret})
	want(t, err, ErrSecretLike)
	if _, err := s.read("new"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a refused page was made: %v", err)
	}
	if got, _ := s.read("p"); got.Revision != 2 {
		t.Errorf("p changed: %+v", got.Record)
	}
}

// Sources on another agent's page wait for approval like the rest of it, and
// what is applied is what was asked.
func TestSourcesThroughApproval(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalAllChanges })
	s.joinAll(t, "alice")
	given := []store.Source{{From: "a book", Checked: "2026-01-02"}}
	_, err := s.Create("alice", NewPage{Path: "p", Title: "T", Sources: given})
	request := waiting(t, err)
	if what, _ := DecodeRequested(request); what.Sources == nil || !slices.Equal(*what.Sources, given) {
		t.Errorf("stored: %+v", what)
	}
	s.decide(t, request.ID, true)
	made, err := s.ApplyApproval("alice", request.ID)
	if err != nil || !slices.Equal(made.Sources, given) {
		t.Fatalf("made: %+v, %v", made.Sources, err)
	}
	// A change that leaves sources alone keeps them, through approval too.
	_, err = s.Update("alice", "p", 1, store.Change{Content: str("new text")})
	request = waiting(t, err)
	if what, _ := DecodeRequested(request); what.Sources != nil {
		t.Errorf("stored sources for a change without them: %+v", what.Sources)
	}
	s.decide(t, request.ID, true)
	if r, err := s.ApplyApproval("alice", request.ID); err != nil || !slices.Equal(r.Sources, given) {
		t.Errorf("kept: %+v, %v", r.Sources, err)
	}
	none := []store.Source{}
	_, err = s.Update("alice", "p", 2, store.Change{Sources: &none})
	request = waiting(t, err)
	s.decide(t, request.ID, true)
	if r, err := s.ApplyApproval("alice", request.ID); err != nil || len(r.Sources) != 0 {
		t.Errorf("removed: %+v, %v", r.Sources, err)
	}
}

func TestUndoPutsSourcesBack(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	start := time.Now().Add(-time.Minute)
	given := []store.Source{{From: "a book"}}
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Sources: given}); err != nil {
		t.Fatal(err)
	}
	wrong := []store.Source{{From: "made up"}}
	if _, err := s.Update("bob", "p", 1, store.Change{Sources: &wrong}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo("bob", start); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.read("p"); !slices.Equal(got.Sources, given) || got.Revision != 3 {
		t.Errorf("after undo: %+v", got.Page)
	}
}
