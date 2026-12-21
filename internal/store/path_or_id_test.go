package store

import (
	"errors"
	"testing"
)

// A page's path may be 32 hex digits, just like an ID: revert and the
// commands that use Find look the word up as a path first, then as an ID.
func TestAPathThatLooksLikeAnID(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	const hexPath = "0123456789abcdef0123456789abcdef"
	page := must[Page](t)(s.Create(hexPath, "T", "one", nil, Author{}))

	if r, err := s.Find(hexPath); err != nil || r.ID != page.ID {
		t.Errorf("find by its path: %+v %v", r, err)
	}
	put(t, dir, "pages/"+hexPath+".md", "unwanted")
	if r, _, err := s.Revert(hexPath); err != nil || r.ID != page.ID {
		t.Fatalf("revert by its path: %+v %v", r, err)
	}
	if got := must[Page](t)(s.Get(hexPath)); got.Content != "one" || got.ChangedOutside {
		t.Errorf("after revert: %+v", got)
	}

	// An ID still finds a page, in use or in the trash.
	other := must[Page](t)(s.Create("notes/other", "T", "two", nil, Author{}))
	if r, err := s.Find(other.ID); err != nil || r.Path != "notes/other" {
		t.Errorf("find by ID: %+v %v", r, err)
	}
	must[Record](t)(s.Delete("notes/other", other.Revision, Author{}))
	if r, err := s.Find(other.ID); err != nil || r.DeletedAt.IsZero() {
		t.Errorf("find a trashed page by ID: %+v %v", r, err)
	}
	if r, _, err := s.Revert(other.ID); err != nil || r.ID != other.ID {
		t.Errorf("revert a trashed page by ID: %+v %v", r, err)
	}
	// A word that is neither finds nothing, and a path of the wrong shape
	// is refused as such, not looked up.
	_, err := s.Find("fedcba9876543210fedcba9876543210")
	wantErr(t, err, ErrNotFound)
	if _, err := s.Find("a//b"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("a path of the wrong shape: %v", err)
	}
}
