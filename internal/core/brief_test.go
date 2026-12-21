package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// briefLine is the brief in one line: each page's path, how many characters of
// it are shown and "+" if it was cut, then how many pages there are in all.
func briefLine(b Brief) string {
	var out []string
	for _, p := range b.Pages {
		line := fmt.Sprintf("%s:%d", p.Path, utf8.RuneCountInString(p.Text))
		if p.Cut {
			line += "+"
		}
		out = append(out, line)
	}
	return fmt.Sprintf("%s of %d", strings.Join(out, " "), b.Total)
}

func (s *Service) work(t *testing.T, path, content string) Result {
	t.Helper()
	r, err := s.Create("alice", NewPage{Path: path, Title: "T", Content: content, Tags: []string{TagCurrentWork}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// letters is n characters, each of them two bytes long.
func letters(n int) string { return strings.Repeat("é", n) }

// The milestone: a new chat knows the current work from its first call, at
// every start and not only when it changed.
func TestBriefReachesEveryStart(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if got := s.start(t, "bob").CurrentWork; got.Pages == nil || len(got.Pages) != 0 || got.Total != 0 {
		t.Errorf("no such page: %#v", got)
	}
	s.work(t, "work/shed", "\n\n# The shed\n\nThe roof is next.\n\n")
	if _, err := s.Create("alice", NewPage{Path: "other", Title: "T", Content: "x", Tags: []string{"current-work-old", "work"}}); err != nil {
		t.Fatal(err)
	}
	s.work(t, "binned", "x")
	if _, err := s.Delete("alice", "binned", 1); err != nil {
		t.Fatal(err)
	}
	for _, start := range []string{"first", "second"} {
		got := s.start(t, "bob").CurrentWork
		if briefLine(got) != "work/shed:29 of 1" || got.Pages[0].Text != "# The shed\n\nThe roof is next." ||
			got.Pages[0].Title != "T" || got.Pages[0].Updated.IsZero() {
			t.Errorf("%s start: %s %+v", start, briefLine(got), got.Pages)
		}
	}
}

// The limit counts characters, not bytes, over all pages together. The page
// changed last takes what it needs, the next ones what is left.
func TestBriefRoomIsShared(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	brief := func() string { t.Helper(); return briefLine(s.start(t, "alice").CurrentWork) }

	s.work(t, "a", letters(BriefMax)+"\n")
	if got := brief(); got != "a:2000 of 1" {
		t.Errorf("one that just fits: %s", got)
	}
	s.work(t, "b", letters(1200)+"\n"+letters(700))
	if got := brief(); got != "b:1901 a:0+ of 2" {
		t.Errorf("the older one is only named: %s", got)
	}
	s.work(t, "c", letters(500)+"\n"+letters(290))
	if got := brief(); got != "c:791 b:1200+ a:0+ of 3" {
		t.Errorf("the older one is cut at a line: %s", got)
	}
	// A small page after one that did not fit still gets what is left.
	if _, err := s.Update("alice", "a", 1, store.Change{Content: str("short")}); err != nil {
		t.Fatal(err)
	}
	if got := brief(); got != "a:5 c:791 b:1200+ of 3" {
		t.Errorf("the one changed last comes first: %s", got)
	}
	s.work(t, "d", letters(1990))
	if got := brief(); got != "d:1990 a:5 c:0+ b:0+ of 4" {
		t.Errorf("a small one after a big one: %s", got)
	}
	// An empty page is whole, not cut.
	s.work(t, "e", "")
	if got := brief(); got != "e:0 d:1990 a:5 c:0+ b:0+ of 5" {
		t.Errorf("an empty one: %s", got)
	}
}

func TestFitLines(t *testing.T) {
	for _, c := range []struct {
		name, text string
		room       int
		breakLine  bool
		shown      string
		cut        bool
	}{
		{"all of it", "one\ntwo", 7, false, "one\ntwo", false},
		{"empty lines around it take no room", "\r\n\none\ntwo\n \n", 7, false, "one\ntwo", false},
		{"one letter too many", "one\ntwo", 6, false, "one", true},
		{"a line that ends where the room does", "one\ntwo", 3, false, "one", true},
		{"no empty lines before a cut", "one\n\n\ntwo", 6, false, "one", true},
		{"a line end of two characters", "one\r\ntwo", 4, false, "one", true},
		{"a first line that does not fit", "one two", 5, false, "", true},
		{"its words that fit", "one two", 5, true, "one", true},
		{"a word that ends where the room does", "one two", 3, true, "one", true},
		{"a tab between words", "one\ttwo", 5, true, "one", true},
		{"one long word", "éééééé", 4, true, "éééé", true},
		{"one long word after a space", " éééééé", 4, true, " ééé", true},
		{"whole lines before words", "one\ntwo three", 8, true, "one", true},
		{"an empty first line with spaces", "  \none two", 8, true, "  \none", true},
		{"an empty first line with spaces, no words", "  \none two", 8, false, "", true},
		{"no room at all", "one", 0, false, "", true},
		{"nothing to show", " \n", 0, false, "", false},
	} {
		if shown, cut := fitLines(c.text, c.room, c.breakLine); shown != c.shown || cut != c.cut {
			t.Errorf("%s: %q %v, want %q %v", c.name, shown, cut, c.shown, c.cut)
		}
	}
}

func TestFitWords(t *testing.T) {
	for _, c := range []struct {
		name, text string
		room       int
		shown      string
		cut        bool
	}{
		{"all of it", "one\ntwo", 7, "one\ntwo", false},
		{"empty lines around it take no room", "\r\n\none\ntwo\n \n", 7, "one\ntwo", false},
		{"one letter too many", "one two", 6, "one", true},
		{"a word that ends where the room does", "one two", 3, "one", true},
		{"a short first line and then the point", "one\ntwo three four", 14, "one\ntwo three", true},
		{"a line end between words", "one two\nthree", 9, "one two", true},
		{"a line end of two characters", "one two\r\nthree", 10, "one two", true},
		{"a tab between words", "one\ttwo", 5, "one", true},
		{"accented letters count as one", "éé éé éé", 5, "éé éé", true},
		{"one long word", "éééééé", 4, "éééé", true},
		{"nothing to show", "", 4, "", false},
	} {
		if shown, cut := fitWords(c.text, c.room); shown != c.shown || cut != c.cut {
			t.Errorf("%s: %q %v, want %q %v", c.name, shown, cut, c.shown, c.cut)
		}
	}
}

// The first line of the newest page is cut between words when it alone is too
// long, also behind a page that took no room. A later page is only named.
func TestBriefOfOneLongLine(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	long := strings.Repeat("word ", 600)
	s.work(t, "long", long)
	s.work(t, "empty", "")
	if got := briefLine(s.start(t, "alice").CurrentWork); got != "empty:0 long:1999+ of 2" {
		t.Errorf("alone: %s", got)
	}
	s.work(t, "newer", "x")
	if got := briefLine(s.start(t, "alice").CurrentWork); got != "newer:1 empty:0 long:0+ of 3" {
		t.Errorf("behind another: %s", got)
	}
}

// A page replaced as a whole is left out and takes no place. One with only a
// replaced fact stays, as it is.
func TestBriefLeavesOutReplacedPages(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeWindow = "off" })
	s.joinAll(t, "alice")
	s.work(t, "now", "The roof. **Replaced 2026-12-19:** [the door](/door)")
	for i := range SessionListMax {
		s.work(t, fmt.Sprintf("old/%02d", i), "**Replaced 2026-12-19:** [the new one](/now)\n\nThe floor.")
	}
	got := s.start(t, "alice").CurrentWork
	if briefLine(got) != "now:52 of 1" {
		t.Errorf("%s", briefLine(got))
	}
}

// At most SessionListMax pages are listed, shown and named together, and the
// rest are counted.
func TestBriefPagesAreCut(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeWindow = "off" })
	s.joinAll(t, "alice")
	for i := range SessionListMax + 3 {
		s.work(t, fmt.Sprintf("w/%02d", i), letters(150))
	}
	got := s.start(t, "alice").CurrentWork
	shown := 0
	for _, p := range got.Pages {
		if p.Text != "" {
			shown++
		}
	}
	if len(got.Pages) != SessionListMax || got.Total != SessionListMax+3 || shown != BriefMax/150 ||
		got.Pages[0].Path != fmt.Sprintf("w/%02d", SessionListMax+2) {
		t.Errorf("%d shown: %s", shown, briefLine(got))
	}
}

// What was written into a page's file outside Fipni does not reach agents: they
// get what Fipni saved last. With that copy damaged, the page is only named.
func TestBriefIsWhatFipniSaved(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, config.Default())
	s.joinAll(t, "alice")
	p := s.work(t, "shed", "The roof is next.")
	file := filepath.Join(dir, "pages", "shed.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), "The roof", "The door", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.start(t, "alice").CurrentWork; briefLine(got) != "shed:17 of 1" || got.Pages[0].Text != "The roof is next." {
		t.Errorf("changed outside: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "revisions", p.ID, "1.md"), []byte("spoilt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.start(t, "alice").CurrentWork; briefLine(got) != "shed:0+ of 1" {
		t.Errorf("a damaged copy: %+v", got)
	}
}

// Each text in the brief is of the version that was listed, also when the page
// is edited, moved or trashed right after. Another page that takes its path is
// not in the brief, and neither is what a page says since it lost its tag.
func TestBriefIsOfTheVersionListed(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	for _, path := range []string{"trashed", "moved", "edited"} {
		s.work(t, path, "The "+path+" work.")
	}
	listed, _, err := s.store.TaggedSince(TagCurrentWork, time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "edited", 1, store.Change{Content: str("Nothing for now."), Tags: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move("alice", "moved", 1, "away"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("alice", "trashed", 1); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"moved", "trashed"} {
		s.mustCreate(t, "alice", path, "A page with no tag.")
	}
	got := s.briefOf(listed)
	if len(got.Pages) != 3 || got.Total != 3 {
		t.Errorf("%s", briefLine(got))
	}
	for _, p := range got.Pages {
		if p.Text != "The "+p.Path+" work." || p.Cut {
			t.Errorf("%s: %q %v", p.Path, p.Text, p.Cut)
		}
	}
	// The next start has what holds by then.
	if got := s.start(t, "alice").CurrentWork; briefLine(got) != "away:15 of 1" {
		t.Errorf("the next start: %s", briefLine(got))
	}
}

// A key that may not read pages is not given their text, nor told they exist.
func TestBriefNeedsTheRightToReadPages(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.joinWith(t, "names", RightSecretNames)
	s.work(t, "shed", "The roof is next.")
	if got := s.start(t, "names").CurrentWork; got.Pages != nil || got.Total != 0 {
		t.Errorf("names: %+v", got)
	}
}
