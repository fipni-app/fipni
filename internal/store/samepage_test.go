package store

import (
	"errors"
	"testing"
)

// A change may name the page it is for, by its ID. Then it is carried out on
// that page or not at all: when another page is at the path, even at the same
// revision, the change is refused and that page stays as it was.
func TestAChangeThatNamesItsPageTouchesNoOther(t *testing.T) {
	changes := map[string]func(s *Store, id string) error{
		"update": func(s *Store, id string) error {
			_, err := s.Update("notes/p", 1, Change{Content: text("new text"), By: "alice", PageID: id})
			return err
		},
		"delete": func(s *Store, id string) error {
			_, err := s.Delete("notes/p", 1, Author{Name: "alice", PageID: id})
			return err
		},
		"move": func(s *Store, id string) error {
			_, err := s.Move("notes/p", 1, "notes/q", Author{Name: "alice", PageID: id})
			return err
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			s := open(t, t.TempDir())
			first := must[Page](t)(s.Create("notes/p", "First", "first text", nil, Author{Name: "alice"}))
			// The first page leaves its path, and another takes it. Both are
			// at revision 1.
			must[Record](t)(s.Move("notes/p", 1, "notes/elsewhere", Author{Name: "alice"}))
			second := must[Page](t)(s.Create("notes/p", "Second", "second text", nil, Author{Name: "bob"}))

			err := change(s, first.ID)
			if !errors.Is(err, ErrOtherPage) || !errors.Is(err, ErrRevision) {
				t.Fatalf("a change for the first page: %v", err)
			}
			now := must[Page](t)(s.Get("notes/p"))
			if now.ID != second.ID || now.Revision != 1 || now.Content != "second text" || now.Owner != "bob" || now.Hash != second.Hash {
				t.Errorf("the page at the path changed: %+v", now)
			}
			if away := must[Page](t)(s.Get("notes/elsewhere")); away.ID != first.ID || away.Revision != 1 || away.Content != "first text" {
				t.Errorf("the first page changed: %+v", away)
			}
			if _, err := s.Get("notes/q"); !errors.Is(err, ErrNotFound) {
				t.Errorf("something is at notes/q: %v", err)
			}
			wantProblems(t, s)

			// The same change for the page that is there is carried out.
			if err := change(s, second.ID); err != nil {
				t.Errorf("a change for the page that is there: %v", err)
			}
		})
	}
}

// A change that names no page is for whichever page is at the path, as
// before: the person's own commands and older callers rely on it.
func TestAChangeThatNamesNoPageIsForThePageAtThePath(t *testing.T) {
	s := open(t, t.TempDir())
	must[Page](t)(s.Create("notes/p", "First", "first text", nil, Author{Name: "alice"}))
	if got := must[Page](t)(s.Update("notes/p", 1, Change{Content: text("two")})); got.Revision != 2 {
		t.Errorf("update: %+v", got)
	}
	must[Record](t)(s.Move("notes/p", 2, "notes/q", Author{}))
	must[Record](t)(s.Delete("notes/q", 2, Author{}))
}
