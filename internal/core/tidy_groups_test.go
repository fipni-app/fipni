package core

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// The tidy-up check's facts since M13 (finding 7): one warning for each
// sentence, however many pages it is on, and lines on BoilerplateAt pages or
// more in a list of their own.

// tidyBanner is the line an import puts on every page.
const tidyBanner = "This page was brought in from the old wiki and may be out of date."

// bannerPages are n pages with text of their own, so that no two are near
// copies, each with line(i) at the end.
func bannerPages(n int, line func(i int) string) []store.Page {
	pages := make([]store.Page, n)
	for i := range pages {
		var own []string
		for k := range 40 {
			own = append(own, fmt.Sprintf("p%dw%d", i, k))
		}
		pages[i] = page(fmt.Sprintf("import/page-%04d", i), strings.Join(own, " ")+".\n\n"+line(i))
	}
	return pages
}

// tidyAllocated runs the check on these pages and says how many bytes it
// asked for while it ran, in all, and how long it took.
func tidyAllocated(pages []store.Page) (TidyReport, uint64, time.Duration) {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	r := tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	return r, after.TotalAlloc - before.TotalAlloc, took
}

// One line on 1,500 pages is one warning, not a fact written twice on each of
// the 1,124,250 pairs of pages, and the check's memory stays small: before
// M13 this made over a million warnings and asked for gigabytes.
func TestALineOn1500PagesIsOneWarning(t *testing.T) {
	pages := bannerPages(1500, func(int) string { return tidyBanner })
	r, allocated, took := tidyAllocated(pages)
	t.Logf("1,500 pages sharing one line: %v, %.1f MB asked for", took, float64(allocated)/1e6)
	if r.FactsTwiceTotal != 0 || len(r.FactsTwice) != 0 {
		t.Errorf("%d facts written twice", r.FactsTwiceTotal)
	}
	if allocated > 200<<20 {
		t.Errorf("asked for %.1f MB", float64(allocated)/1e6)
	}
}

// The same with the line a little different on each page (its date): every
// wording is still compared with the others, so it takes longer, but the
// pairs are merged as they are found and memory stays small.
func TestALineReworded1500TimesIsOneWarning(t *testing.T) {
	day := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)
	pages := bannerPages(1500, func(i int) string {
		return "This page was brought in from the old wiki on " + day.AddDate(0, 0, i).Format("2006-01-02") +
			" and may be out of date."
	})
	r, allocated, took := tidyAllocated(pages)
	t.Logf("1,500 pages, each with its own wording of one line: %v, %.1f MB asked for", took, float64(allocated)/1e6)
	if r.FactsTwiceTotal != 0 || r.BoilerplateTotal != 1 {
		t.Fatalf("%d facts, %d lines of boilerplate", r.FactsTwiceTotal, r.BoilerplateTotal)
	}
	// Dates such as 2022-01-02 and 2022-02-01 hold the same words, so there
	// are fewer wordings than pages.
	if b := r.Boilerplate[0]; len(b.Pages) != 1500 || b.WordingsTotal < 1000 || !strings.HasPrefix(b.Wording, "This page was brought in") {
		t.Errorf("%d pages, %d wordings, %q", len(b.Pages), b.WordingsTotal, b.Wording)
	}
	if allocated > 200<<20 {
		t.Errorf("asked for %.1f MB", float64(allocated)/1e6)
	}
	if took > 30*time.Second {
		t.Errorf("took %v", took)
	}
}

// A line on BoilerplateAt pages or more is boilerplate, listed once with
// every page it is on; on fewer it is a fact written twice, naming every
// page. A fact on BoilerplateAt-1 pages and a line on exactly BoilerplateAt
// pages fall on either side.
//
// Lines on more pages come first: a footer on every page before the banner.
func TestBoilerplateOrFact(t *testing.T) {
	fourFact := "The garden hose must be drained before the first frost or the pipe will crack."
	footer := "Ask the person who looks after this wiki before you change anything on this page."
	pages := bannerPages(BoilerplateAt+BoilerplateAt-1, func(i int) string {
		if i < BoilerplateAt {
			return tidyBanner + "\n\n" + footer
		}
		return fourFact + "\n\n" + footer
	})
	r := tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	if r.BoilerplateTotal != 2 || r.FactsTwiceTotal != 1 {
		t.Fatalf("%d lines of boilerplate, %d facts", r.BoilerplateTotal, r.FactsTwiceTotal)
	}
	if r.Boilerplate[0].Wording != footer || len(r.Boilerplate[0].Pages) != len(pages) {
		t.Errorf("first: %q on %d pages", r.Boilerplate[0].Wording, len(r.Boilerplate[0].Pages))
	}
	b, f := r.Boilerplate[1], r.FactsTwice[0]
	if len(b.Pages) != BoilerplateAt || b.Wording != tidyBanner || b.WordingsTotal != 1 ||
		fmt.Sprint(paths(b.Examples())) != "[import/page-0000 import/page-0001 import/page-0002]" {
		t.Errorf("boilerplate: %d pages, %q, %d wordings, examples %v", len(b.Pages), b.Wording, b.WordingsTotal, paths(b.Examples()))
	}
	if len(f.Pages) != BoilerplateAt-1 || !slices.Equal(f.Wordings, []string{fourFact}) || f.Pages[0].Path != "import/page-0005" {
		t.Errorf("fact: %v %v", paths(f.Pages), f.Wordings)
	}
	if !strings.HasPrefix(b.Code(), "b-") || !strings.HasPrefix(f.Code(), "f-") {
		t.Errorf("codes %s %s", b.Code(), f.Code())
	}
}

// Slightly different wordings of one fact are one warning: each wording is
// shown, most pages first, with how alike the least alike pair is. A page
// that says it three times counts once, and a sentence on one page only is no
// warning, however often that page says it.
func TestOneFactManyWordings(t *testing.T) {
	drained := "The garden hose must be drained before the first frost or the pipe will crack."
	emptied := "The garden hose must be emptied before the first frost or the pipe will crack."
	alone := "The attic window sticks in winter and needs a firm push to open it."
	pages := bannerPages(3, func(i int) string {
		if i == 0 {
			return drained + " " + drained + " " + drained + " " + alone + " " + alone
		}
		return emptied
	})
	r := tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	if r.FactsTwiceTotal != 1 || r.BoilerplateTotal != 0 {
		t.Fatalf("%d facts, %d boilerplate: %+v", r.FactsTwiceTotal, r.BoilerplateTotal, r.FactsTwice)
	}
	f := r.FactsTwice[0]
	if len(f.Pages) != 3 || !slices.Equal(f.Wordings, []string{emptied, drained}) || f.WordingsTotal != 2 || f.LeastAlike != 0.857 {
		t.Errorf("%v %q %d %v", paths(f.Pages), f.Wordings, f.WordingsTotal, f.LeastAlike)
	}
}

// At most maxWordings wordings of a fact are shown, with how many there are;
// a page with several of them is named once. The least alike is the lowest
// of all the alike pairs, wherever they are in the group: a chain of
// wordings, each a word away from the next, is one fact.
func TestAtMost4WordingsShown(t *testing.T) {
	line := func(words ...string) string {
		return "The " + strings.Join(words, " ") + " hose must be drained before the first frost or the pipe cracks."
	}
	chain := []string{line("garden"), line("green", "garden"), line("green", "long", "garden"),
		line("green", "long", "old", "garden"), line("green", "long", "old", "rubber", "garden")}
	pages := bannerPages(2, func(i int) string {
		if i == 0 {
			return chain[0] + " " + chain[2] + " " + chain[4]
		}
		return chain[1] + " " + chain[3]
	})
	r := tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	if r.FactsTwiceTotal != 1 {
		t.Fatalf("%d facts: %+v", r.FactsTwiceTotal, r.FactsTwice)
	}
	f := r.FactsTwice[0]
	lowest := 1.0
	for i := range chain {
		for j := i + 1; j < len(chain); j++ {
			x, y := sentences(chain[i])[0].words, sentences(chain[j])[0].words
			if inter, union := overlap(x, y); inter*1000 >= factTwiceAtMilli*union {
				lowest = min(lowest, share(inter, union))
			}
		}
	}
	if len(f.Pages) != 2 || f.WordingsTotal != 5 || len(f.Wordings) != 4 || f.LeastAlike != lowest || lowest >= 0.9 {
		t.Errorf("%v, %d of %d wordings, least alike %v, not %v", paths(f.Pages), len(f.Wordings), f.WordingsTotal, f.LeastAlike, lowest)
	}
}

// A fact whose pages are all near copies of each other is left out, as a
// pair was before; one page that is not a near copy of the others brings the
// whole fact back.
func TestFactOnNearCopiesIsLeftOut(t *testing.T) {
	pages := []store.Page{page("a", tidyBase), page("b", tidyNearLineAdded()), page("c", tidyNearReworded())}
	r := tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	if r.FactsTwiceTotal != 0 || r.NearCopiesTotal != 3 {
		t.Fatalf("all near copies: %d facts, %d near copies", r.FactsTwiceTotal, r.NearCopiesTotal)
	}
	pages = append(pages, page("d", tidyUnrelated+"\n\nNever restore over the live folder: restore into an empty folder and run the full check first."))
	r = tidyOf(tidyInput{pages: pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
	var withD []FactTwice
	for _, f := range r.FactsTwice {
		if slices.Contains(paths(f.Pages), "d") {
			withD = append(withD, f)
		}
	}
	if len(withD) != 1 || fmt.Sprint(paths(withD[0].Pages)) != "[a b c d]" {
		t.Errorf("with a page that is no copy: %+v", r.FactsTwice)
	}
}

// A line of boilerplate stays dismissed whatever pages gain or lose it
// (the maintainer's answer); undismissed, it shows again. A fact written twice
// still shows again when its words change on one of its pages. A dismissal of a pair of
// pages made before M13 matches no fact: the fact shows.
func TestTidyDismissBoilerplateAndOldPairs(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	for i := range BoilerplateAt + 1 {
		s.mustCreate(t, "alice", fmt.Sprintf("import/%d", i), ownLine(fmt.Sprintf("own%d", i))+"\n\n"+tidyBanner)
	}
	s.mustCreate(t, "alice", "c", tidyFactHost)
	s.mustCreate(t, "alice", "d", fmt.Sprintf(tidyChecklist, tidyFact))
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
	if r.BoilerplateTotal != 1 || r.FactsTwiceTotal != 1 {
		t.Fatalf("%d boilerplate, %d facts", r.BoilerplateTotal, r.FactsTwiceTotal)
	}
	line, fact := r.Boilerplate[0].Code(), r.FactsTwice[0].Code()

	// A dismissal made before M13, for the pair c and d, under the pair's
	// code: it hides nothing now.
	c, _ := s.store.Get("c")
	d, _ := s.store.Get("d")
	old := pairMark(TidyFactTwice, c.Record, d.Record)
	if err := s.store.DismissTidy(store.TidyDismissal{Code: old.Code, Kind: old.Kind, About: old.About, Fingerprints: old.Fingerprints}); err != nil {
		t.Fatal(err)
	}
	if r := person(); r.FactsTwiceTotal != 1 || r.Dismissed != 0 || old.Code == fact {
		t.Errorf("an old pair's dismissal: %d facts, %d dismissed", r.FactsTwiceTotal, r.Dismissed)
	}

	got, err := dismissOne(s.store.Access, dir, settings, line, at)
	if err != nil || got.Kind != TidyBoilerplate || !got.Lasting || got.About != "import/0 import/1 import/2 +3" {
		t.Fatalf("dismiss: %+v %v", got, err)
	}
	if got, err := dismissOne(s.store.Access, dir, settings, fact, at); err != nil || got.Lasting {
		t.Fatalf("dismiss the fact: %+v %v", got, err)
	}
	if r := person(); r.BoilerplateTotal != 0 || r.FactsTwiceTotal != 0 || r.Dismissed != 2 {
		t.Fatalf("dismissed: %d boilerplate, %d facts, %d dismissed", r.BoilerplateTotal, r.FactsTwiceTotal, r.Dismissed)
	}
	// A page gains the line and another loses it; the fact's words change on a page.
	s.mustCreate(t, "alice", "import/new", ownLine("newpage")+"\n\n"+tidyBanner)
	zero, _ := s.store.Get("import/0")
	if _, err := s.Update("alice", "import/0", zero.Revision, store.Change{Content: str(ownLine("own0"))}); err != nil {
		t.Fatal(err)
	}
	s.reword(t, "d", "fourteen", "twenty")
	r = person()
	if r.BoilerplateTotal != 0 || r.FactsTwiceTotal != 1 || r.Dismissed != 1 {
		t.Errorf("after changes: %d boilerplate, %d facts, %d dismissed", r.BoilerplateTotal, r.FactsTwiceTotal, r.Dismissed)
	}
	if _, err := undismissOne(s.store.Access, line); err != nil {
		t.Fatal(err)
	}
	if r := person(); r.BoilerplateTotal != 1 || r.Boilerplate[0].Code() != line || len(r.Boilerplate[0].Pages) != BoilerplateAt+1 {
		t.Errorf("undismissed: %d boilerplate", r.BoilerplateTotal)
	}
}
