package core

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// After a move, a look through the pages that fails is not "no link to
// change": the answer says Fipni could not look.
func TestAMoveSaysWhenItCouldNotLookForLinks(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, config.Default())
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "plan", "")
	s.mustCreate(t, "bob", "notes", "[plan](/plan)\n")
	s.mustCreate(t, "bob", "other", "no links\n")

	notLooked := func(r Result) bool {
		return slices.ContainsFunc(r.Warnings, func(w Warning) bool { return w.Code == WarningLinksNotLooked })
	}
	// An ordinary move: the link is changed, and no warning.
	r, err := s.Move("alice", "plan", 1, "garden/plan")
	if err != nil || notLooked(r) || !slices.Equal(r.LinksFixed, []string{"notes"}) {
		t.Fatalf("an ordinary move: %+v %v", r, err)
	}

	// One page's row can no longer be read: the look fails.
	db, err := sql.Open("sqlite", filepath.Join(dir, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE pages SET tags = 'not a list' WHERE path = 'other'"); err != nil {
		t.Fatal(err)
	}
	r, err = s.Move("alice", "garden/plan", 1, "garden/plan2")
	if err != nil {
		t.Fatalf("the move itself: %v", err)
	}
	if r.Path != "garden/plan2" || len(r.LinksFixed) != 0 || !notLooked(r) {
		t.Fatalf("the answer does not say Fipni could not look: %+v", r)
	}
	for lang, words := range map[string]string{"en": "could not look", "es": "no pudo buscar"} {
		if got := r.Warnings[len(r.Warnings)-1].Message(i18n.New(lang)); !strings.Contains(got, words) {
			t.Errorf("%s: %q", lang, got)
		}
	}
}
