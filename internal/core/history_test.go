package core

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// Page history takes a page's ID. Given its path, it says so and names the
// ID (agents did this twice in M8); other lookups that find nothing say only
// that.
func TestHistoryGivenAPathSaysItTakesTheID(t *testing.T) {
	s := newService(t)
	s.mustJoin(t, "alice")
	page, err := s.Create("alice", NewPage{Path: "notes/p", Title: "T", Content: "one"})
	if err != nil {
		t.Fatal(err)
	}
	_, listErr := s.History("alice", "notes/p")
	_, readErr := s.Revision("alice", "notes/p", 1)
	for name, err := range map[string]error{"list": listErr, "read": readErr} {
		if !errors.Is(err, store.ErrNotFound) || !strings.Contains(err.Error(), `"notes/p" is a path; page history takes the page's ID, which is `+page.ID) {
			t.Errorf("%s by path: %v", name, err)
		}
	}
	// Not a path either, or a version that does not exist: as before.
	_, err = s.History("alice", "nothing")
	if !errors.Is(err, store.ErrNotFound) || strings.Contains(err.Error(), "path") {
		t.Errorf("unknown ID: %v", err)
	}
	_, err = s.Revision("alice", page.ID, 9)
	if !errors.Is(err, store.ErrNotFound) || strings.Contains(err.Error(), "path") {
		t.Errorf("unknown version: %v", err)
	}
	// By ID it works, even when another page's path is spelled like that ID.
	if _, err := s.Create("alice", NewPage{Path: page.ID, Title: "Odd", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	if versions, err := s.History("alice", page.ID); err != nil || len(versions) != 1 {
		t.Errorf("by ID: %v %v", versions, err)
	}
	if p, err := s.Revision("alice", page.ID, 1); err != nil || p.Content != "one" {
		t.Errorf("one version by ID: %v", err)
	}
}

// Page history says who saved each version, when, and why (open question
// 27): the change that made it, with an approval or undo named, then what
// kept its number (a redaction, a move, the trash). Asking and deciding are
// left out, and so is every other page.
func TestHistoryShowsWhoWhenAndWhy(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	page, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "alice's text"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Create("alice", NewPage{Path: "other", Title: "T", Content: "See [p](/p)."})
	if err != nil {
		t.Fatal(err)
	}
	since := time.Now()
	_, err = s.Update("bob", "p", 1, store.Change{Content: str("bob's text")})
	request := waiting(t, err)
	s.decide(t, request.ID, true)
	if _, err := s.ApplyApproval("bob", request.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo("bob", since); err != nil {
		t.Fatal(err)
	}
	// A person scrubs bob's version: it keeps its number and its author.
	if _, err := s.store.Redact(page.ID, 2, "T", "bob's [redacted]", nil, nil, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move("alice", "p", 3, "q"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("alice", "q", 3); err != nil {
		t.Fatal(err)
	}

	versions, err := s.History("alice", page.ID) // in the trash, and still there
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i, v := range versions {
		line := fmt.Sprintf("%d by %s:", v.Revision, v.UpdatedBy)
		for _, e := range v.Changes {
			line += fmt.Sprintf(" %s %s %q;", e.Agent, e.Action, e.Detail)
		}
		got = append(got, line)
		// When that version was saved, not when the page last was.
		saved, err := s.Revision("alice", page.ID, v.Revision)
		if err != nil || v.Updated.IsZero() || !v.Updated.Equal(saved.Updated) || (i > 0 && !v.Updated.After(versions[i-1].Updated)) {
			t.Errorf("version %d saved at %v, its file says %v (%v)", v.Revision, v.Updated, saved.Updated, err)
		}
	}
	want := []string{
		`1 by alice: alice create "";`,
		fmt.Sprintf(`2 by bob: bob update "approval %d"; `+store.Person+` redact "revision 2: 1 taken out";`, request.ID),
		`3 by ` + store.Person + `: ` + store.Person + ` update "undo of bob"; alice move "from p"; alice delete "";`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("history:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// The page that linked to p got a new version when p moved: saved under
	// the mover's name, and said why.
	linking, err := s.History("alice", other.ID)
	if err != nil || len(linking) != 2 || linking[1].UpdatedBy != "alice" || len(linking[1].Changes) != 1 ||
		linking[1].Changes[0].Action != store.ActionFixLinks {
		t.Errorf("the linking page's history: %+v %v", linking, err)
	}
}
