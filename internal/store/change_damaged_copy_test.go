package store

import (
	"errors"
	"testing"
)

// While a version is current, Fipni holds it twice: the page file and its saved
// copy under revisions/. If the copy is damaged (a failing disk, a hand edit),
// an ordinary change must not go ahead: an edit would replace the page file,
// the last good copy of that version, and a move or a trashing would carry the
// damage along out of sight. Each is refused, nothing is repaired, and both
// files stay as they were for the person to put right (docs/problems.md).
func TestChangesRefuseADamagedCopyOfTheCurrentVersion(t *testing.T) {
	text := "line one\nline two"
	damaged := []byte("---\ntitle: A\n---\nline one\nthe DAMAGED line")
	content := "new text"

	cases := []struct {
		name    string
		trashed bool // the change is to a page in the trash
		change  func(s *Store, r Record) error
	}{
		{"edit", false, func(s *Store, r Record) error {
			_, err := s.Update("notes/a", 1, Change{Content: &content, By: "alice"})
			return err
		}},
		{"link fix", false, func(s *Store, r Record) error {
			_, err := s.Update("notes/a", 1, Change{Content: &content, By: "alice", FixLinks: true, PageID: r.ID})
			return err
		}},
		{"move", false, func(s *Store, r Record) error {
			_, err := s.Move("notes/a", 1, "notes/b", Author{Name: "alice"})
			return err
		}},
		{"trash", false, func(s *Store, r Record) error {
			_, err := s.Delete("notes/a", 1, Author{Name: "alice"})
			return err
		}},
		{"restore", true, func(s *Store, r Record) error {
			_, err := s.Restore(r.ID, "", Author{Name: "alice"})
			return err
		}},
	}
	for _, c := range cases {
		for _, missing := range []bool{false, true} {
			name := c.name + ", damaged copy"
			if missing {
				name = c.name + ", missing copy"
			}
			t.Run(name, func(t *testing.T) {
				s := open(t, t.TempDir())
				p, err := s.Create("notes/a", "A", text, nil, Author{Name: "alice"})
				if err != nil {
					t.Fatal(err)
				}
				r := p.Record
				if c.trashed {
					if r, err = s.Delete("notes/a", 1, Author{Name: "alice"}); err != nil {
						t.Fatal(err)
					}
				}
				copyName := revisionFile(r.ID, 1)
				if missing {
					err = s.root.Remove(copyName)
				} else {
					err = safeWrite(s.root, copyName, damaged)
				}
				if err != nil {
					t.Fatal(err)
				}
				pageBefore, _, _ := readFile(s.root, r.file())
				copyBefore, copyFound, _ := readFile(s.root, copyName)

				err = c.change(s, r)
				if !errors.Is(err, ErrOutsideChange) {
					t.Errorf("%s: %v, want a refusal (ErrOutsideChange)", c.name, err)
				}
				pageAfter, pageFound, _ := readFile(s.root, r.file())
				copyAfter, copyFoundAfter, _ := readFile(s.root, copyName)
				if !pageFound || string(pageAfter) != string(pageBefore) {
					t.Error("the page file was changed or moved")
				}
				if copyFoundAfter != copyFound || string(copyAfter) != string(copyBefore) {
					t.Error("the saved copy was changed: nothing may be repaired without asking")
				}
				now, err := s.byID(r.ID)
				if err != nil || now.Revision != 1 || now.Path != "notes/a" || now.Deleted() != c.trashed {
					t.Errorf("the record changed: %+v %v", now, err)
				}
				if problems, err := s.Check(); err != nil || len(problems) != 1 || problems[0].Kind != ProblemCopy {
					t.Errorf("fipni check should still report the copy: %+v %v", problems, err)
				}
			})
		}
	}
}

// The check costs one more read; it must not stop ordinary changes to a page
// whose copy is good, and the copy it checks is always the current version's.
func TestChangesGoAheadWithAGoodCopy(t *testing.T) {
	s := open(t, t.TempDir())
	if _, err := s.Create("notes/a", "A", "one", nil, Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	two := "two"
	if _, err := s.Update("notes/a", 1, Change{Content: &two, By: "alice"}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Move("notes/a", 2, "notes/b", Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	// An older version's copy is not the current one: damage there does not
	// stop a change (fipni check does not report it either).
	if err := safeWrite(s.root, revisionFile(r.ID, 1), []byte("damaged")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("notes/b", 2, Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(r.ID, "", Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	three := "three"
	if _, err := s.Update("notes/b", 2, Change{Content: &three, By: "alice"}); err != nil {
		t.Fatal(err)
	}
	if problems, err := s.Check(); err != nil || len(problems) != 0 {
		t.Errorf("problems after ordinary changes: %+v %v", problems, err)
	}
}
