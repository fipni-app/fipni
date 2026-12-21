package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// The tidy-up check's orphans since M13 (finding 8): a folder where most
// pages are orphans is one line, not one for each page.

// orphanPages are n pages in folder, each changed a minute after the one
// before, so the least recently changed is the first.
func orphanPages(folder string, n int, start time.Time) []store.Page {
	var out []store.Page
	for i := range n {
		p := page(fmt.Sprintf("%s/%03d", folder, i), "Nothing links here.")
		p.Updated = start.Add(time.Duration(i) * time.Minute)
		out = append(out, p)
	}
	return out
}

// hub is a page at the top that links to these pages, so they are no orphans.
func hub(name string, pages []store.Page) store.Page {
	var links []string
	for _, p := range pages {
		links = append(links, "[x](/"+p.Path+")")
	}
	return page(name, strings.Join(links, " "))
}

func tidyPagesOf(pages []store.Page) TidyReport {
	return tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
}

// 80 orphans in one folder are one line, with the 3 least recently changed
// named; pages at the top are always lines of their own. Totals count pages
// in all, folder lines and pages alone.
func TestOrphanFolderIsOneLine(t *testing.T) {
	start := time.Now().Add(-time.Hour)
	pages := orphanPages("import", 80, start)
	pages = append(pages, page("start", "Nothing links here."), page("notes", "Nothing links here either."))
	r := tidyPagesOf(pages)
	if r.OrphansTotal != 82 || r.OrphanFoldersTotal != 1 || r.OrphansAloneTotal != 2 || len(r.OrphanFolders) != 1 {
		t.Fatalf("%d orphans, %d folders, %d alone", r.OrphansTotal, r.OrphanFoldersTotal, r.OrphansAloneTotal)
	}
	f := r.OrphanFolders[0]
	if f.Folder != "import" || len(f.Pages) != 80 || f.InFolder != 80 ||
		fmt.Sprint(paths(f.Examples())) != "[import/000 import/001 import/002]" {
		t.Errorf("folder %q: %d of %d, %v", f.Folder, len(f.Pages), f.InFolder, paths(f.Examples()))
	}
	if got := paths(r.Orphans); len(got) != 2 || slices.Contains(got, "import/000") {
		t.Errorf("alone: %v", got)
	}
	if !strings.HasPrefix(f.Code(), "o-") || f.Code() != orphanFolderMark("import").Code || f.Code() == OrphanCode(f.Pages[0]) {
		t.Errorf("code %s", f.Code())
	}
}

// The rules: 10 orphans or more, at least half the folder's pages, its
// subfolders' counted with its own; the highest folder that qualifies gets
// the line.
func TestOrphanFolderRules(t *testing.T) {
	start := time.Now().Add(-time.Hour)
	var pages []store.Page
	pages = append(pages, orphanPages("nine", 9, start)...)  // 9 of 9: too few
	pages = append(pages, orphanPages("half", 10, start)...) // 10 of 20: half
	linkedHalf := orphanPages("half/linked", 10, start)
	pages = append(pages, linkedHalf...)
	pages = append(pages, orphanPages("less", 10, start)...) // 10 of 21: less than half
	linkedLess := orphanPages("less/linked", 11, start)
	pages = append(pages, linkedLess...)
	pages = append(pages, orphanPages("split/a", 6, start)...) // 6 and 7: one line for split
	pages = append(pages, orphanPages("split/b", 7, start)...)
	pages = append(pages, orphanPages("both/x", 10, start)...) // both/x qualifies, and so does both: one line for both
	pages = append(pages, orphanPages("both/y", 2, start)...)
	pages = append(pages, orphanPages("deep/sub", 10, start)...) // 10 of 30 in deep, 10 of 10 in deep/sub
	linkedDeep := orphanPages("deep/linked", 20, start)
	pages = append(pages, linkedDeep...)
	pages = append(pages, hub("hub", append(append(linkedHalf, linkedLess...), linkedDeep...)))
	r := tidyPagesOf(pages)
	var lines []string
	for _, f := range r.OrphanFolders {
		lines = append(lines, fmt.Sprintf("%s %d/%d", f.Folder, len(f.Pages), f.InFolder))
	}
	if want := []string{"split 13/13", "both 12/12", "deep/sub 10/10", "half 10/20"}; !slices.Equal(lines, want) {
		t.Errorf("folder lines %v, want %v", lines, want)
	}
	// Alone: 9 in nine/, 10 in less/, and the hub.
	if r.OrphansAloneTotal != 20 || r.OrphansTotal != 9+10+10+13+12+10+1 {
		t.Errorf("%d alone, %d in all", r.OrphansAloneTotal, r.OrphansTotal)
	}
}

// A folder line counts as one of the 50: folder lines first, then pages
// alone fill what is left.
func TestOrphanFoldersAndPagesShareTheCut(t *testing.T) {
	start := time.Now().Add(-time.Hour)
	var pages []store.Page
	for i := range 3 {
		pages = append(pages, orphanPages(fmt.Sprintf("f%d", i), OrphanFolderAt+i, start)...)
	}
	for i := range 60 {
		pages = append(pages, page(fmt.Sprintf("top-%02d", i), "Alone."))
	}
	r := tidyPagesOf(pages)
	if len(r.OrphanFolders) != 3 || len(r.Orphans) != maxTidy-3 || r.OrphansAloneTotal != 60 || r.OrphanFoldersTotal != 3 {
		t.Errorf("%d folders, %d of %d alone", len(r.OrphanFolders), len(r.Orphans), r.OrphansAloneTotal)
	}
	if r.OrphanFolders[0].Folder != "f2" {
		t.Errorf("the folder with the most orphans is not first: %s", r.OrphanFolders[0].Folder)
	}
}

// A page dismissed alone is taken out first, so its folder line counts one
// fewer. A dismissed folder hides its orphans, later ones too, and counts as
// one dismissed warning; undismissed, it shows again.
func TestTidyDismissOrphanFolder(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	for i := range 12 {
		s.mustCreate(t, "alice", fmt.Sprintf("import/%02d", i), "Nothing links here.")
	}
	s.mustCreate(t, "alice", "lonely", "Nothing links here.")
	at := time.Now()
	person := func() TidyReport {
		t.Helper()
		r, err := PersonTidyOf(s.store.Access, dir, settings, at)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := person()
	if len(r.OrphanFolders) != 1 || len(r.OrphanFolders[0].Pages) != 12 {
		t.Fatalf("folders: %+v", r.OrphanFolders)
	}
	folder := r.OrphanFolders[0].Code()
	first, _ := s.store.Get("import/00")
	if _, err := dismissOne(s.store.Access, dir, settings, OrphanCode(first.Record), at); err != nil {
		t.Fatal(err)
	}
	if r := person(); len(r.OrphanFolders) != 1 || len(r.OrphanFolders[0].Pages) != 11 || r.OrphanFolders[0].InFolder != 12 ||
		r.Dismissed != 1 || r.OrphansTotal != 12 {
		t.Errorf("one page dismissed: %+v, dismissed %d, total %d", r.OrphanFolders, r.Dismissed, r.OrphansTotal)
	}
	got, err := dismissOne(s.store.Access, dir, settings, folder, at)
	if err != nil || got.Kind != TidyOrphanFolder || got.About != "import/" || !got.Lasting {
		t.Fatalf("dismiss the folder: %+v %v", got, err)
	}
	s.mustCreate(t, "alice", "import/new", "Nothing links here, and it is new.")
	s.edit(t, "import/05")
	if r := person(); len(r.OrphanFolders) != 0 || fmt.Sprint(paths(r.Orphans)) != "[lonely]" || r.Dismissed != 2 || r.OrphansTotal != 1 {
		t.Errorf("folder dismissed: %v %v, dismissed %d, total %d", r.OrphanFolders, paths(r.Orphans), r.Dismissed, r.OrphansTotal)
	}
	if _, err := undismissOne(s.store.Access, folder); err != nil {
		t.Fatal(err)
	}
	if r := person(); len(r.OrphanFolders) != 1 || len(r.OrphanFolders[0].Pages) != 12 || r.Dismissed != 1 {
		t.Errorf("undismissed: %+v, dismissed %d", r.OrphanFolders, r.Dismissed)
	}
}
