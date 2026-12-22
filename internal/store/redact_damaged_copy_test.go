package store

import (
	"errors"
	"testing"
)

// A redaction of the current version builds the new version from that
// version's saved copy. If the copy is damaged (a failing disk, a hand edit),
// the damage would become the page; so the redaction is refused, and the page
// file and the copy are left as they are for the person to put right, as
// docs/problems.md describes.
func TestRedactRefusesADamagedCopyOfTheCurrentVersion(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	r, err := s.Create("notes/a", "A", "line one\nthe secret line\nline three", nil, Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	copyName := revisionFile(r.ID, 1)
	if err := safeWrite(s.root, copyName, []byte("---\ntitle: A\n---\nline one\nthe DAMAGED line\nline three")); err != nil {
		t.Fatal(err)
	}
	pageBefore, _, _ := readFile(s.root, r.file())
	copyBefore, _, _ := readFile(s.root, copyName)

	_, err = s.Redact(r.ID, 1, "A", "line one\n[redacted]\nline three", nil, nil, 1)
	if !errors.Is(err, ErrCopyDamaged) {
		t.Errorf("redact with a damaged copy: %v, want ErrCopyDamaged", err)
	}
	pageAfter, _, _ := readFile(s.root, r.file())
	copyAfter, _, _ := readFile(s.root, copyName)
	if string(pageAfter) != string(pageBefore) || string(copyAfter) != string(copyBefore) {
		t.Error("the page file or the copy was changed")
	}
	if now, err := s.Get("notes/a"); err != nil || now.Revision != 1 {
		t.Errorf("a new version was made: %+v %v", now.Record, err)
	}
	if problems, err := s.Check(); err != nil || len(problems) != 1 || problems[0].Kind != ProblemCopy {
		t.Errorf("fipni check should still report the copy: %+v %v", problems, err)
	}

	// A missing copy is refused the same way.
	if err := s.root.Remove(copyName); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redact(r.ID, 1, "A", "line one\n[redacted]\nline three", nil, nil, 1); !errors.Is(err, ErrCopyDamaged) {
		t.Errorf("redact with no copy: %v, want ErrCopyDamaged", err)
	}
}
