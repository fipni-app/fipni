package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// brokenLinksText is page text with n links that lead to no page, written the
// way an imported wiki writes its own addresses.
func brokenLinksText(book string, n int) string {
	var text strings.Builder
	for i := range n {
		fmt.Fprintf(&text, "See [an old page](/books/%s/page/p%03d).\n", book, i)
	}
	return text.String()
}

// pageWithBrokenLinks writes a page straight into the store: many changes by
// one agent in a row would trip the brake.
func (s *Service) pageWithBrokenLinks(t *testing.T, path, book string, n int) {
	t.Helper()
	if _, err := s.store.Create(path, "T", brokenLinksText(book, n), nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
}

func (s *Service) mustHealth(t *testing.T) HealthReport {
	t.Helper()
	h, err := s.PersonHealth(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// The health page's broken links: at most maxTidy are listed, the first by
// the page's path, and the total says how many there are in all (finding 12
// of the M12.5 list).
func TestHealthListsAtMostFiftyBrokenLinksWithTheTotal(t *testing.T) {
	s := newService(t)
	if h := s.mustHealth(t); h.BrokenLinksTotal != 0 || h.BrokenLinks == nil || len(h.BrokenLinks) != 0 {
		t.Errorf("no pages: total %d, listed %v", h.BrokenLinksTotal, h.BrokenLinks)
	}
	for i := range 80 {
		s.pageWithBrokenLinks(t, fmt.Sprintf("import/%02d", i), fmt.Sprintf("b%02d", i), 3)
	}
	h := s.mustHealth(t)
	if h.BrokenLinksTotal != 240 || len(h.BrokenLinks) != maxTidy {
		t.Fatalf("240 broken links: total %d, listed %d; want 240 and %d", h.BrokenLinksTotal, len(h.BrokenLinks), maxTidy)
	}
	first, last := h.BrokenLinks[0], h.BrokenLinks[maxTidy-1]
	if first.From.Path != "import/00" || first.To != "books/b00/page/p000" || last.From.Path != "import/16" || last.To != "books/b16/page/p001" {
		t.Errorf("listed from %s -> %s to %s -> %s; want the first %d by the page's path", first.From.Path, first.To, last.From.Path, last.To, maxTidy)
	}
}

// Exactly maxTidy broken links are all listed; one more is counted and not
// listed.
func TestHealthBrokenLinksAtTheCut(t *testing.T) {
	s := newService(t)
	s.pageWithBrokenLinks(t, "notes", "b", maxTidy)
	if h := s.mustHealth(t); h.BrokenLinksTotal != maxTidy || len(h.BrokenLinks) != maxTidy {
		t.Errorf("%d broken links: total %d, listed %d", maxTidy, h.BrokenLinksTotal, len(h.BrokenLinks))
	}
	s.pageWithBrokenLinks(t, "other", "c", 1)
	h := s.mustHealth(t)
	if h.BrokenLinksTotal != maxTidy+1 || len(h.BrokenLinks) != maxTidy {
		t.Fatalf("%d broken links: total %d, listed %d", maxTidy+1, h.BrokenLinksTotal, len(h.BrokenLinks))
	}
	for _, l := range h.BrokenLinks {
		if l.From.Path != "notes" {
			t.Errorf("listed a link of %s, which comes after the first %d", l.From.Path, maxTidy)
		}
	}
}

// from lists the pages the broken links are in, in the order they are listed.
func from(listed []BrokenLink) []string {
	out := []string{}
	for _, l := range listed {
		out = append(out, l.From.Path)
	}
	return out
}

// The folder whose pages hold the fewest broken links comes first, in the
// counts and in the list: a link broken by hand is then listed before the
// many an import brought in (the maintainer's decision).
func TestHealthBrokenLinksStartWithTheFolderThatHasTheFewest(t *testing.T) {
	s := newService(t)
	// 1,816 in the pages of one folder, as on the live install, and 2 in
	// those of another, which comes later by its name.
	for i := range 227 {
		s.pageWithBrokenLinks(t, fmt.Sprintf("import/%03d", i), fmt.Sprintf("b%03d", i), 8)
	}
	s.pageWithBrokenLinks(t, "notes/plan", "n", 2)
	h := s.mustHealth(t)
	if h.BrokenLinksTotal != 1818 || len(h.BrokenLinks) != maxTidy {
		t.Fatalf("total %d, listed %d; want 1818 and %d", h.BrokenLinksTotal, len(h.BrokenLinks), maxTidy)
	}
	if want := []BrokenLinkFolder{{"notes", 2}, {"import", 1816}}; !slices.Equal(h.BrokenLinkFolders, want) {
		t.Errorf("folders %v, want %v", h.BrokenLinkFolders, want)
	}
	// The two of notes/ are the first rows, and the import's first 48 fill
	// the rest: six pages of eight.
	listed := h.BrokenLinks
	if listed[0].From.Path != "notes/plan" || listed[0].To != "books/n/page/p000" || listed[1].From.Path != "notes/plan" || listed[1].To != "books/n/page/p001" {
		t.Errorf("the first two rows are %s -> %s and %s -> %s, not the two of notes/plan", listed[0].From.Path, listed[0].To, listed[1].From.Path, listed[1].To)
	}
	if listed[2].From.Path != "import/000" || listed[2].To != "books/b000/page/p000" || listed[49].From.Path != "import/005" || listed[49].To != "books/b005/page/p007" {
		t.Errorf("after them: %s -> %s to %s -> %s; want the import's first 48 by the page's path", listed[2].From.Path, listed[2].To, listed[49].From.Path, listed[49].To)
	}
}

// Folders with as many broken links as each other go by name, the pages in
// no folder count together, and a page deep in a folder counts for the
// folder at the top of its path.
func TestHealthBrokenLinkFoldersInOrder(t *testing.T) {
	s := newService(t)
	s.pageWithBrokenLinks(t, "zeta/deep/down/page", "z", 1)
	s.pageWithBrokenLinks(t, "solo", "s", 2)
	s.pageWithBrokenLinks(t, "alone", "a", 1)
	wantFolders := []BrokenLinkFolder{{"zeta", 1}, {"", 3}}
	wantFrom := []string{"zeta/deep/down/page", "alone", "solo", "solo"}
	// Eight folders with three each, written in another order than their
	// names'.
	for _, f := range []string{"d", "h", "a", "f", "c", "g", "b", "e"} {
		s.pageWithBrokenLinks(t, f+"/two", f+"2", 1)
		s.pageWithBrokenLinks(t, f+"/one/more", f+"1", 2)
	}
	for _, f := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		wantFolders = append(wantFolders, BrokenLinkFolder{f, 3})
		wantFrom = append(wantFrom, f+"/one/more", f+"/one/more", f+"/two")
	}
	h := s.mustHealth(t)
	if !slices.Equal(h.BrokenLinkFolders, wantFolders) {
		t.Errorf("folders %v\nwant    %v", h.BrokenLinkFolders, wantFolders)
	}
	if got := from(h.BrokenLinks); !slices.Equal(got, wantFrom) || h.BrokenLinksTotal != len(wantFrom) {
		t.Errorf("total %d, listed from %v\nwant %d, from       %v", h.BrokenLinksTotal, got, len(wantFrom), wantFrom)
	}
}

// The 50 that are listed are filled folder by folder: all of the folder with
// fewer, then the first of the next.
func TestHealthBrokenLinksAreCutAcrossFolders(t *testing.T) {
	s := newService(t)
	s.pageWithBrokenLinks(t, "x/page", "x", 40)
	s.pageWithBrokenLinks(t, "y/page", "y", 30)
	h := s.mustHealth(t)
	if want := []BrokenLinkFolder{{"y", 30}, {"x", 40}}; !slices.Equal(h.BrokenLinkFolders, want) || h.BrokenLinksTotal != 70 || len(h.BrokenLinks) != maxTidy {
		t.Fatalf("folders %v, total %d, listed %d", h.BrokenLinkFolders, h.BrokenLinksTotal, len(h.BrokenLinks))
	}
	for i, l := range h.BrokenLinks {
		want := BrokenLink{To: fmt.Sprintf("books/y/page/p%03d", i)}
		want.From.Path = "y/page"
		if i >= 30 {
			want.From.Path, want.To = "x/page", fmt.Sprintf("books/x/page/p%03d", i-30)
		}
		if l.From.Path != want.From.Path || l.To != want.To {
			t.Fatalf("row %d is %s -> %s, want %s -> %s", i+1, l.From.Path, l.To, want.From.Path, want.To)
		}
	}
}

// No broken link: no folder is counted.
func TestHealthCountsNoFolderWithoutBrokenLinks(t *testing.T) {
	s := newService(t)
	if _, err := s.store.Create("notes/plan", "T", "No link here.", nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	if h := s.mustHealth(t); h.BrokenLinksTotal != 0 || len(h.BrokenLinkFolders) != 0 || len(h.BrokenLinks) != 0 {
		t.Errorf("total %d, folders %v, listed %v", h.BrokenLinksTotal, h.BrokenLinkFolders, h.BrokenLinks)
	}
}
