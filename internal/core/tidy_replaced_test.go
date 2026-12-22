package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// A page replaced as a whole is kept to be read, not to be kept up: it is no
// orphan, has no old source and no missing quote (M14 step 8c).

// oldPage is an install with "times" and "old", a page that nothing links to,
// with an old source whose quote is not on "times".
type oldPage struct {
	*Service
	dir      string
	settings config.Config
}

func newOldPage(t *testing.T, content string) oldPage {
	t.Helper()
	s, dir, settings := tidyInstall(t)
	s.mustCreate(t, "alice", "times", "The pump runs at night. [Itself](/times)")
	s.mustCreate(t, "alice", "hub", "[The times](/times) [Itself](/hub)")
	if _, err := s.Create("alice", NewPage{Path: "old", Title: "T", Content: content,
		Sources: []store.Source{{From: "/times", Checked: "2020-01-01", Quote: "The pump runs at noon."}}}); err != nil {
		t.Fatal(err)
	}
	return oldPage{s, dir, settings}
}

// says puts other text on "old".
func (o oldPage) says(t *testing.T, content string) {
	t.Helper()
	p, err := o.store.Get("old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.Update("alice", "old", p.Revision, store.Change{Content: &content}); err != nil {
		t.Fatal(err)
	}
}

// want checks which kinds of warning there are about "old", and how many are
// hidden, in what the person, the health page and the agents get.
func (o oldPage) want(t *testing.T, when string, hidden int, kinds ...string) {
	t.Helper()
	now := time.Now()
	person, err := PersonTidyOf(o.store.Access, o.dir, o.Settings(), now)
	if err != nil {
		t.Fatal(err)
	}
	health, err := o.PersonTidy(now)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := o.Tidy("alice", now)
	if err != nil {
		t.Fatal(err)
	}
	for who, r := range map[string]TidyReport{"person": person, "health page": health, "agents": agents} {
		var got []string
		if slices.Contains(paths(r.Orphans), "old") {
			got = append(got, TidyOrphan)
		}
		for _, x := range r.OldSources {
			if x.Page.Path == "old" {
				got = append(got, TidyOldSource)
			}
		}
		for _, x := range r.MissingQuotes {
			if x.Page.Path == "old" {
				got = append(got, TidyMissingQuote)
			}
		}
		if !slices.Equal(got, kinds) || r.Dismissed != hidden || r.OldSourcesTotal != len(r.OldSources) || r.MissingQuotesTotal != len(r.MissingQuotes) {
			t.Errorf("%s, %s: %v and %d hidden, want %v and %d", when, who, got, r.Dismissed, kinds, hidden)
		}
	}
}

var allThree = []string{TidyOrphan, TidyOldSource, TidyMissingQuote}

// With the mark, in either language and also a badly written one, it is in none
// of the lists; with the mark taken away, in all three again. A page with only
// a replaced fact is in all three.
func TestReplacedPageGetsNoWarnings(t *testing.T) {
	plain := "The pump runs at noon, they say."
	o := newOldPage(t, plain)
	o.want(t, "not replaced", 0, allThree...)
	for name, top := range map[string]string{
		"replaced":       mark("2026-01-05", "/times"),
		"in Spanish":     "**Sustituido el 2026-01-05:** [lo nuevo](/times)",
		"with no day":    "**Replaced:** [the new times](/times)",
		"with a bad day": mark("2026-13-45", "/times"),
		"a dead link":    mark("2026-01-05", "/nowhere"),
	} {
		o.says(t, top+"\n\n"+plain)
		o.want(t, name, 0)
		o.says(t, plain)
		o.want(t, name+", then the mark taken away", 0, allThree...)
	}
	o.says(t, "Notes.\n\nThe pump runs at noon. "+mark("2026-01-05", "/times")+"\n\nMore notes.")
	o.want(t, "one fact replaced", 0, allThree...)
}

// Warnings dismissed before the page was replaced are no longer there, so they
// are not counted as hidden and cannot be dismissed; they can be undismissed.
// With the mark taken away, those still dismissed are still hidden.
func TestReplacedPageAndItsDismissedWarnings(t *testing.T) {
	plain := "The pump runs at noon, they say."
	o := newOldPage(t, plain)
	r, err := o.PersonTidy(time.Now())
	if err != nil || len(r.OldSources) != 1 || len(r.MissingQuotes) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	page, err := o.store.Get("old")
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{OrphanCode(page.Record), r.OldSources[0].Code(), r.MissingQuotes[0].Code()}
	if _, err := DismissTidy(o.store.Access, o.dir, o.Settings(), codes, time.Now()); err != nil {
		t.Fatal(err)
	}
	o.want(t, "dismissed", 3)
	o.says(t, mark("2026-01-05", "/times")+"\n\n"+plain)
	o.want(t, "replaced", 0)
	for _, code := range codes {
		if _, err := dismissOne(o.store.Access, o.dir, o.Settings(), code, time.Now()); err == nil || !strings.Contains(err.Error(), ErrNoTidyCode.Error()) {
			t.Errorf("%s: dismissed though it is in no list: %v", code, err)
		}
	}
	if _, err := undismissOne(o.store.Access, codes[0]); err != nil {
		t.Errorf("undismiss: %v", err)
	}
	o.says(t, plain)
	o.want(t, "the mark taken away", 2, TidyOrphan)
}

// The maintainer's answer: the links on a replaced page still count, the mark's own
// and any other, so what they lead to is no orphan.
func TestLinksOnAReplacedPageStillCount(t *testing.T) {
	movedTo := func(old string) string { return map[string]string{"before": "after"}[old] }
	pages := []store.Page{page("new", "New."), page("other", "Other."), page("after", "Moved."), page("alone", "Alone."),
		page("old", mark("2026-01-05", "/new")+"\n\nSee [another](/other) and [a moved one](/before).")}
	r := tidyOf(tidyInput{pages: pages, movedTo: movedTo}, 30, 180, time.Now())
	if got := paths(r.Orphans); !slices.Equal(got, []string{"alone"}) || r.OrphansTotal != 1 || r.OrphansAloneTotal != 1 {
		t.Errorf("orphans %v, %d in all", got, r.OrphansTotal)
	}
}

// The maintainer's answer: a folder's line counts only the pages that still hold, in
// both its numbers, and so does the rule that gives it a line.
func TestReplacedPagesAreNotCountedInAFolder(t *testing.T) {
	start := time.Now().Add(-time.Hour)
	replaced := func(folder string, n int) []store.Page {
		out := orphanPages(folder, n, start)
		for i := range out {
			out[i].Content = mark("2026-01-05", "/hub") + "\n\nOld."
		}
		return out
	}
	for _, c := range []struct {
		name                      string
		orphans, linked, replaced int
		want                      string
	}{
		{"every page that holds", 12, 0, 5, "import 12/12"},
		{"half of those that hold", 10, 10, 5, "import 10/20"},
		{"less than half of them", 10, 11, 5, "10 alone"},
		{"too few without the replaced ones", 9, 0, 5, "9 alone"},
		{"only replaced ones", 0, 0, 12, "0 alone"},
	} {
		linked := orphanPages("import/linked", c.linked, start)
		pages := slices.Concat(orphanPages("import", c.orphans, start), linked, replaced("import/old", c.replaced),
			[]store.Page{hub("hub", linked)})
		r := tidyPagesOf(pages)
		got := fmt.Sprintf("%d alone", r.OrphansAloneTotal)
		if len(r.OrphanFolders) == 1 {
			f := r.OrphanFolders[0]
			got = fmt.Sprintf("%s %d/%d", f.Folder, len(f.Pages), f.InFolder)
		}
		if got != c.want || r.OrphansTotal != c.orphans {
			t.Errorf("%s: %s, %d orphans in all; want %s and %d", c.name, got, r.OrphansTotal, c.want, c.orphans)
		}
	}
}

// A page that quotes a replaced page is checked as before: the old words are
// still there to be quoted, and others are not.
func TestQuoteOfAReplacedPageIsStillChecked(t *testing.T) {
	s, _, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "new", "The pump runs at night.")
	s.mustCreate(t, "alice", "old", mark("2026-01-05", "/new")+"\n\nThe pump runs at noon.")
	s.quoting(t, "right", "/old", "The pump runs at noon.")
	s.quoting(t, "wrong", "/old", "The pump runs at dawn.")
	r, err := s.PersonTidy(time.Now())
	if err != nil || len(r.MissingQuotes) != 1 || r.MissingQuotes[0].Page.Path != "wrong" {
		t.Errorf("%+v %v", r.MissingQuotes, err)
	}
}
