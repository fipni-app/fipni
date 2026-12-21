package store

import (
	"path/filepath"
	"testing"
)

// When a crash leaves a save half done and the page file then matches neither
// version, Fipni keeps a note of the change and blocks the page until a person
// accepts or reverts it. fipni reindex must pass over such a page: the note
// stays, fipni check still says the change was interrupted, and accept still
// works, setting aside the unfinished copy.
func TestReindexKeepsTheNoteOfAnUnfinishedSave(t *testing.T) {
	dir := t.TempDir()
	cutAndTamper(t, dir)
	s := open(t, dir)
	wantProblems(t, s, ProblemUnfinished)

	_, problems, err := s.Reindex()
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || problems[0].Kind != ProblemUnfinished {
		t.Errorf("reindex reports %+v, want the interrupted change", problems)
	}
	if pending := must[[]intent](t)(s.intents()); len(pending) != 1 {
		t.Fatalf("notes after reindex: %d, want 1", len(pending))
	}
	wantProblems(t, s, ProblemUnfinished)
	_, err = s.Update("p", 1, Change{Content: text("x")})
	wantErr(t, err, ErrBlocked)
	// Nothing is built from the page while its change is unsettled: it is not
	// added back to the search index.
	if found := must[SearchResult](t)(s.Search(SearchQuery{Text: "one", Limit: 10})); len(found.Hits) != 0 {
		t.Errorf("a page with an unfinished change was indexed: %+v", found.Hits)
	}

	if _, _, err := s.Accept("p"); err != nil {
		t.Fatalf("accept after reindex: %v", err)
	}
	aside := must[[]string](t)(filepath.Glob(filepath.Join(dir, "conflicts", "*-unfinished-*")))
	if len(aside) != 1 {
		t.Errorf("unfinished version not set aside: %v", aside)
	}
	wantProblems(t, s)
	if _, err := s.Update("p", 2, Change{Content: text("a later edit")}); err != nil {
		t.Errorf("a later edit: %v", err)
	}
	if found := must[SearchResult](t)(s.Search(SearchQuery{Text: "later", Limit: 10})); len(found.Hits) != 1 {
		t.Errorf("the page is not back in the search index: %+v", found.Hits)
	}
	wantProblems(t, s)
}

// Only finishing a change clears its note. Saving a record for any other
// reason (filling the search index, adding a record) leaves it alone.
func TestOnlyFinishingAChangeClearsItsNote(t *testing.T) {
	dir := t.TempDir()
	cutAndTamper(t, dir)
	s := open(t, dir)
	pending := must[[]intent](t)(s.intents())
	if len(pending) != 1 {
		t.Fatalf("notes: %d, want 1", len(pending))
	}
	r := must[Record](t)(s.byID(pending[0].After.ID))
	if err := s.put(r, nil, 0, "", false); err != nil {
		t.Fatal(err)
	}
	if pending := must[[]intent](t)(s.intents()); len(pending) != 1 {
		t.Errorf("notes after saving the record: %d, want 1", len(pending))
	}
	wantProblems(t, s, ProblemUnfinished)
}
