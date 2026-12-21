package core

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// Reading a page says that the whole of it was replaced, since when and where
// the newer one is now. What is wrong with the mark is left out, never shown
// as if it were right.
func TestReadingAReplacedPage(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "times", "The new times.")
	s.mustCreate(t, "alice", "moved", "x")
	if _, err := s.Move("alice", "moved", 1, "backups/moved"); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "alice", "gone", "x")
	if _, err := s.Delete("alice", "gone", 1); err != nil {
		t.Fatal(err)
	}
	const day = "2026-01-05"
	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format(sourceDateShape)
	later := time.Now().UTC().AddDate(0, 0, 3).Format(sourceDateShape)
	for i, c := range []struct {
		name, text string
		want       *Replaced
	}{
		{"no mark", "# T\n\nStill so.", nil},
		{"a fact only", "# T\n\nOld. " + mark(day, "/times"), nil},
		{"out of place", "Words.\n\n" + mark(day, "/times"), nil},
		{"in code", "`" + mark(day, "/times") + "`", nil},
		{"good", "# T\n\n" + mark(day, "/times") + "\n\nOld.", &Replaced{day, "times"}},
		{"Spanish", "**Sustituida el 2026-01-05:** [nueva](/times)", &Replaced{day, "times"}},
		{"to a part of a page", mark(day, "/times#new"), &Replaced{day, "times"}},
		{"to a page that moved", mark(day, "/moved"), &Replaced{day, "backups/moved"}},
		{"to a page in the trash", mark(day, "/gone"), &Replaced{Day: day}},
		{"to no page", mark(day, "/nowhere"), &Replaced{Day: day}},
		{"to itself", mark(day, "/p8"), &Replaced{Day: day}},
		{"no link", "**Replaced 2026-01-05**", &Replaced{Day: day}},
		{"no day", "**Replaced:** [new](/times)", &Replaced{Newer: "times"}},
		{"no such day", mark("2026-02-30", "/times"), &Replaced{Newer: "times"}},
		{"tomorrow", mark(tomorrow, "/times"), &Replaced{tomorrow, "times"}},
		{"a day to come", mark(later, "/times"), &Replaced{Newer: "times"}},
	} {
		path := fmt.Sprintf("p%d", i)
		if c.name == "to itself" {
			c.text = mark(day, "/"+path)
		}
		s.mustCreate(t, "alice", path, c.text)
		r, err := s.Read("alice", path)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Replaced; (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// Found at its old path, a page that moved says it too.
	s.mustCreate(t, "alice", "old", mark(day, "/times"))
	if _, err := s.Move("alice", "old", 1, "archive/old"); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Read("alice", "old"); err != nil || r.MovedFrom != "old" || r.Replaced == nil || *r.Replaced != (Replaced{day, "times"}) {
		t.Errorf("at its old path: %+v, %v", r, err)
	}
}

// An agent that searches for an old decision is told which page replaced it,
// by words, by tag or by folder.
func TestSearchSaysWhatWasReplaced(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	for _, p := range []NewPage{
		{Path: "d/new", Title: "Port", Content: "The server listens on port 9000.", Tags: []string{"decision"}},
		{Path: "d/old", Title: "Port", Content: mark("2026-01-05", "/d/new") + "\n\nThe server listens on port 8000.", Tags: []string{"decision"}},
		{Path: "d/part", Title: "Notes", Content: "The server had port 7000. " + mark("2026-01-05", "/d/new"), Tags: []string{"decision"}},
	} {
		if _, err := s.Create("alice", p); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []store.SearchQuery{{Text: "server port"}, {Tag: "decision"}, {Folder: "d"}} {
		r, err := s.Search("bob", q)
		if err != nil || len(r.Hits) != 3 || len(r.Replaced) != 1 {
			t.Fatalf("%+v: %+v, %v", q, r, err)
		}
		for _, h := range r.Hits {
			if got := r.Replaced[h.ID]; (got != nil) != (h.Path == "d/old") || got != nil && *got != (Replaced{"2026-01-05", "d/new"}) {
				t.Errorf("%+v: %s: %+v", q, h.Path, got)
			}
		}
	}
}

// Search shows only what Fipni saved, so a mark that someone put in a page's
// file is not told to agents, and a page whose file is missing does not stop a
// search.
func TestSearchIgnoresMarksPutInFiles(t *testing.T) {
	s, dir, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "new", "x")
	s.mustCreate(t, "alice", "edited", "The pump is blue.")
	s.mustCreate(t, "alice", "missing", "The pump is red.")
	file := filepath.Join(dir, "pages", "edited.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data[:len(data)-len("The pump is blue.")]) + mark("2026-01-05", "/new") + "\n\nThe pump is blue."
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "pages", "missing.md")); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Search("alice", store.SearchQuery{Text: "pump"}); err != nil || len(r.Hits) != 2 || len(r.Replaced) != 0 {
		t.Errorf("%+v, %v", r, err)
	}
}

// A page that was replaced is said to be so also when its file was changed
// outside Fipni or is gone: the list shows what Fipni saved, mark and all. So
// does the session start.
func TestListsKeepTheMarkWhenTheFileChanged(t *testing.T) {
	s, dir, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "new", "The pump is red.")
	for _, path := range []string{"edited", "missing", "damaged"} {
		p := NewPage{Path: path, Title: "T", Content: mark("2026-01-05", "/new") + "\n\nThe pump is blue.", Tags: []string{TagDecision}}
		if _, err := s.Create("alice", p); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "pages", "edited.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(data, "\n\nAnother line.\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "pages", "missing.md")); err != nil {
		t.Fatal(err)
	}
	r, err := s.Search("alice", store.SearchQuery{Text: "pump blue"})
	if err != nil || len(r.Hits) != 3 {
		t.Fatalf("%+v, %v", r, err)
	}
	// With its saved copy damaged there is nothing to look in. The list stays.
	for _, h := range r.Hits {
		if h.Path == "damaged" {
			spoil(t, filepath.Join(dir, "revisions", h.ID, "1.md"), "blue", "gray")
		}
	}
	if r, err = s.Search("alice", store.SearchQuery{Text: "pump blue"}); err != nil {
		t.Fatal(err)
	}
	for name, l := range map[string]PageList{"search": {Pages: recordsOf(r.Hits), Replaced: r.Replaced}, "start": s.start(t, "alice").Decisions} {
		if len(l.Pages) != 3 {
			t.Errorf("%s: %+v", name, l.Pages)
		}
		for _, p := range l.Pages {
			got := l.Replaced[p.ID]
			if (got != nil) != (p.Path != "damaged") || got != nil && *got != (Replaced{"2026-01-05", "new"}) {
				t.Errorf("%s: %s: %+v", name, p.Path, got)
			}
		}
	}
}

// spoil changes a word in a file, so that it can still be read but is no longer
// what Fipni saved.
func spoil(t *testing.T, file, old, changed string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(data), old) {
		t.Fatalf("%s: %v", data, err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), old, changed, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func recordsOf(hits []store.Hit) []store.Record {
	var out []store.Record
	for _, h := range hits {
		out = append(out, h.Record)
	}
	return out
}

// What a list says about a page is about the version it lists, also when the
// page is edited, moved or trashed before its mark is looked for.
func TestTheMarkIsOfTheVersionListed(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "new", "x")
	for _, path := range []string{"edited", "moved", "trashed"} {
		s.mustCreate(t, "alice", path, mark("2026-01-05", "/new"))
	}
	listed, err := s.store.List()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "edited", 1, store.Change{Content: str("It holds again.")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move("alice", "moved", 1, "away"); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "alice", "moved", "Another page.")
	if _, err := s.Delete("alice", "trashed", 1); err != nil {
		t.Fatal(err)
	}
	if got := s.replacedAmong(listed); len(got) != 3 {
		t.Errorf("%+v", got)
	}
	if listed, err = s.store.List(); err != nil {
		t.Fatal(err)
	}
	if got := s.replacedAmong(listed); len(got) != 1 {
		t.Errorf("listed again: %+v", got)
	}
}

// The session start's decisions and mistakes say it too.
func TestSessionSaysWhatWasReplaced(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	for _, p := range []NewPage{
		{Path: "d/new", Title: "T", Content: "New.", Tags: []string{TagDecision}},
		{Path: "d/old", Title: "T", Content: mark("2026-01-05", "/d/new"), Tags: []string{TagDecision}},
		{Path: "m/old", Title: "T", Content: mark("2026-01-06", "/d/new"), Tags: []string{TagMistake}},
	} {
		if _, err := s.Create("alice", p); err != nil {
			t.Fatal(err)
		}
	}
	got := s.start(t, "bob")
	for path, l := range map[string]PageList{"d/old 2026-01-05": got.Decisions, "m/old 2026-01-06": got.Mistakes} {
		if len(l.Replaced) != 1 {
			t.Errorf("%s: %+v", path, l.Replaced)
		}
		for _, p := range l.Pages {
			if r := l.Replaced[p.ID]; r != nil && (p.Path+" "+r.Day != path || r.Newer != "d/new") {
				t.Errorf("%s: %s %+v", path, p.Path, r)
			}
		}
	}
}

// What was replaced is meant to look like what replaced it, so the tidy-up
// check does not call them near copies, or a fact written twice.
func TestTidyLeavesOutWhatWasReplaced(t *testing.T) {
	old := mark("2026-01-05", "/new")
	// own is text that only one page has, so that a fact on two pages does not
	// make them near copies.
	own := func(i int) string {
		return strings.Repeat(fmt.Sprintf("only%d ", i), 3) + fmt.Sprintf("a%d b%d c%d d%d e%d f%d g%d h%d i%d j%d k%d l%d.\n\n", i, i, i, i, i, i, i, i, i, i, i, i)
	}
	onFive := func(last string) []store.Page {
		var out []store.Page
		for i := range 4 {
			out = append(out, page(fmt.Sprintf("p%d", i), own(i)+tidyFact))
		}
		return append(out, page("p4", own(4)+tidyFact+last))
	}
	for _, c := range []struct {
		name                     string
		pages                    []store.Page
		near, facts, boilerplate int
		whole                    bool // a whole page is replaced, and leads to the other
	}{
		{"near copies", []store.Page{page("new", tidyBase), page("old", tidyNearLineAdded())}, 1, 0, 0, false},
		{"one of them replaced", []store.Page{page("new", tidyBase), page("old", old+"\n\n"+tidyNearLineAdded())}, 0, 0, 0, true},
		{"what they share is replaced", []store.Page{page("new", tidyBase), page("old", "Notes.\n\n"+tidyNearLineAdded()+" "+old+"\n\nMore notes.")}, 0, 0, 0, false},
		{"a fact twice", []store.Page{page("new", tidyFact), page("old", tidyFactHost)}, 0, 1, 0, false},
		{"one page replaced", []store.Page{page("new", tidyFact), page("old", old+"\n\n"+tidyFactHost)}, 0, 0, 0, true},
		{"one fact replaced", []store.Page{page("new", tidyFact), page("old", "Disk notes.\n\n"+tidyFact+" "+old+"\n\nMore.")}, 0, 0, 0, false},
		{"another fact replaced", []store.Page{page("new", own(2)+tidyFact), page("old", own(1)+tidyFact+"\n\nAnother fact. "+old)}, 0, 1, 0, false},
		{"a line on five pages", onFive(""), 0, 0, 1, false},
		{"replaced on one of them", onFive(" " + old), 0, 1, 0, false},
	} {
		r := tidyOf(tidyInput{pages: c.pages, movedTo: func(string) string { return "" }}, 30, 180, time.Now())
		if r.NearCopiesTotal != c.near || r.FactsTwiceTotal != c.facts || r.BoilerplateTotal != c.boilerplate {
			t.Errorf("%s: near copies %d, facts %d, boilerplate %d", c.name, r.NearCopiesTotal, r.FactsTwiceTotal, r.BoilerplateTotal)
		}
		// A page with only a replaced fact is in the rest of the report; one
		// replaced as a whole is not (tidy_replaced_test.go).
		if (r.OrphansTotal == 0) != c.whole {
			t.Errorf("%s: %d orphans", c.name, r.OrphansTotal)
		}
	}
	// Pairs the AI helper finds alike too.
	pages := []store.Page{page("a", "One."), page("b", old+"\n\nTwo."), page("c", "Three.")}
	in := tidyInput{pages: pages, movedTo: func(string) string { return "" }, aiOn: true,
		alike: []alikePair{{a: pages[0].ID, b: pages[1].ID, similarity: 0.95}, {a: pages[0].ID, b: pages[2].ID, similarity: 0.93}}}
	r := tidyOf(in, 30, 180, time.Now())
	if r.NearCopiesTotal != 1 || !slices.Equal([]string{r.NearCopies[0].A.Path, r.NearCopies[0].B.Path}, []string{"a", "c"}) {
		t.Errorf("by meaning: %+v", r.NearCopies)
	}
}
