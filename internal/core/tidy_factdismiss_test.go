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

// A dismissed fact written twice stays hidden until the fact itself changes
// (2026-12-19): other edits of its pages do not bring it back.

// factPages is an install where each page says its fact among words of its own,
// in a paragraph of its own.
type factPages struct {
	*Service
	dir      string
	settings config.Config
}

func newFactPages(t *testing.T, facts map[string]string) factPages {
	t.Helper()
	s, dir, settings := tidyInstall(t)
	for _, path := range []string{"p1", "p2", "p3", "p4"} {
		if fact, found := facts[path]; found {
			s.mustCreate(t, "alice", path, ownText(path)+"\n\n"+fact)
		}
	}
	return factPages{s, dir, settings}
}

// ownText is a paragraph that no other page shares a word with.
func ownText(path string) string {
	var out []string
	for _, w := range strings.Fields("apple brick candle drum engine feather glove hammer island jacket kettle ladder") {
		out = append(out, path+w)
	}
	return strings.Join(out, " ") + "."
}

// facts are the facts shown, and how many warnings are hidden. The agents'
// check must say the same as the person's.
func (f factPages) facts(t *testing.T) ([]FactTwice, int) {
	t.Helper()
	now := time.Now()
	r, err := PersonTidyOf(f.store.Access, f.dir, f.Settings(), now)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := f.Tidy("alice", now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tidyCodes(agents), tidyCodes(r)) || agents.Dismissed != r.Dismissed {
		t.Errorf("agents see %v and %d dismissed, the person %v and %d", tidyCodes(agents), agents.Dismissed, tidyCodes(r), r.Dismissed)
	}
	return r.FactsTwice, r.Dismissed
}

// one is the only fact shown.
func (f factPages) one(t *testing.T) FactTwice {
	t.Helper()
	facts, _ := f.facts(t)
	if len(facts) != 1 {
		t.Fatalf("%d facts shown, want 1: %+v", len(facts), facts)
	}
	return facts[0]
}

func (f factPages) dismiss(t *testing.T) {
	t.Helper()
	got, err := dismissOne(f.store.Access, f.dir, f.Settings(), f.one(t).Code(), time.Now())
	if err != nil || got.Already || got.Lasting {
		t.Fatalf("dismiss: %+v %v", got, err)
	}
	f.hidden(t, "just dismissed")
}

// dismissAsBefore saves what Fipni saved until 2026-12-19: the code, and the
// fingerprint of each page, in the order of their IDs.
func (f factPages) dismissAsBefore(t *testing.T) {
	t.Helper()
	fact := f.one(t)
	pages := slices.Clone(fact.Pages)
	slices.SortFunc(pages, func(a, b store.Record) int { return strings.Compare(a.ID, b.ID) })
	var hashes []string
	for _, p := range pages {
		hashes = append(hashes, p.Hash)
	}
	if err := f.store.DismissTidy(store.TidyDismissal{Code: fact.Code(), Kind: TidyFactTwice, About: "as before", Fingerprints: strings.Join(hashes, " ")}); err != nil {
		t.Fatal(err)
	}
	f.hidden(t, "dismissed by an earlier Fipni")
}

func (f factPages) hidden(t *testing.T, when string) {
	t.Helper()
	if facts, dismissed := f.facts(t); len(facts) != 0 || dismissed != 1 {
		t.Errorf("%s: %d facts shown, %d hidden, want 0 and 1", when, len(facts), dismissed)
	}
}

func (f factPages) shown(t *testing.T, when string) {
	t.Helper()
	if facts, dismissed := f.facts(t); len(facts) != 1 || dismissed != 0 {
		t.Errorf("%s: %d facts shown, %d hidden, want 1 and 0", when, len(facts), dismissed)
	}
}

const (
	factAt2 = "The nightly backup of the garden server starts at 02:00 and keeps seven copies."
	factAt5 = "The nightly backup of the garden server starts at 05:00 and keeps seven copies."
)

// same is one wording on n pages; mixed has p1 say another one.
func same(n int) map[string]string {
	facts := map[string]string{}
	for i := range n {
		facts[fmt.Sprintf("p%d", i+1)] = factAt2
	}
	return facts
}

func mixed(n int) map[string]string {
	facts := same(n)
	facts["p1"] = factAt5
	return facts
}

// Edits elsewhere on the pages, again and again on each, leave it hidden,
// whether the pages say it in one wording or in two.
func TestDismissedFactOutlivesOtherEdits(t *testing.T) {
	for name, facts := range map[string]map[string]string{"one wording, 2 pages": same(2), "one wording, 4 pages": same(4),
		"two wordings, 2 pages": mixed(2), "two wordings, 3 pages": mixed(3)} {
		t.Run(name, func(t *testing.T) {
			f := newFactPages(t, facts)
			f.dismiss(t)
			for path := range facts {
				for range 2 {
					f.edit(t, path)
					f.hidden(t, "a line added to "+path)
				}
				f.reword(t, path, path+"drum", path+"trumpet")
				f.hidden(t, "another sentence changed on "+path)
			}
		})
	}
}

// Nor do changes that leave each page saying the same words: capitals, or a
// page that moves, though both change the order the wordings and pages are
// found in.
func TestDismissedFactOutlivesCapitalsAndMoves(t *testing.T) {
	f := newFactPages(t, map[string]string{"p1": factAt5, "p2": strings.Replace(factAt2, "02:00", "06:00", 1), "p3": factAt2, "p4": factAt2})
	f.dismiss(t)
	f.reword(t, "p1", "The nightly", "the nightly")
	f.hidden(t, "capitals changed")
	p, err := f.store.Get("p3")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Move("alice", "p3", p.Revision, "z/moved"); err != nil {
		t.Fatal(err)
	}
	f.hidden(t, "a page moved")
}

// A change to the fact brings it back, on whichever page, also when its code
// stays the same: pages that stop agreeing must not stay hidden.
func TestDismissedFactComesBackWhenItChanges(t *testing.T) {
	gone := func(path string) func(*testing.T, factPages) {
		return func(t *testing.T, f factPages) { f.reword(t, path, factAt2, "") }
	}
	says := func(path, old, new string) func(*testing.T, factPages) {
		return func(t *testing.T, f factPages) { f.reword(t, path, old, new) }
	}
	for _, c := range []struct {
		name     string
		facts    map[string]string
		change   func(*testing.T, factPages)
		sameCode bool
	}{
		{"p1 of 2 says another time", same(2), says("p1", "02:00", "05:00"), true},
		{"p2 of 2 says another time", same(2), says("p2", "02:00", "05:00"), true},
		{"p2 of 2 says an earlier time", same(2), says("p2", "02:00", "01:00"), false},
		{"p3 of 3 says another time", same(3), says("p3", "02:00", "05:00"), true},
		{"two wordings, the rarer one changes", mixed(3), says("p1", "05:00", "06:00"), true},
		{"two wordings, another page takes the rarer one", mixed(4), says("p2", "02:00", "05:00"), true},
		{"two wordings, the pages swap them", mixed(2), func(t *testing.T, f factPages) {
			f.reword(t, "p1", "05:00", "02:00")
			f.reword(t, "p2", "02:00", "05:00")
		}, true},
		{"another page says it", same(2), func(t *testing.T, f factPages) {
			f.mustCreate(t, "alice", "p9", ownText("p9")+"\n\n"+factAt2)
		}, false},
		{"another page says it in other words", mixed(2), func(t *testing.T, f factPages) {
			f.mustCreate(t, "alice", "p9", ownText("p9")+"\n\n"+strings.Replace(factAt2, "seven", "eight", 1))
		}, false},
		{"one of 3 pages stops saying it", same(3), gone("p2"), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFactPages(t, c.facts)
			code := f.one(t).Code()
			f.dismiss(t)
			c.change(t, f)
			f.shown(t, "after the change")
			if got := f.one(t).Code(); (got == code) != c.sameCode {
				t.Errorf("the code was %s and is %s; the same: want %v", code, got, c.sameCode)
			}
			// Dismissed again, it follows the same rule.
			f.dismiss(t)
			f.edit(t, "p1")
			f.hidden(t, "dismissed again, then a line added")
		})
	}
}

// Pages that disagreed when it was dismissed, and now all say its most common
// wording, leave it hidden: nothing is left to settle. Disagreeing in another
// way brings it back.
func TestDismissedFactThatNowAgrees(t *testing.T) {
	f := newFactPages(t, mixed(3))
	f.dismiss(t)
	f.reword(t, "p1", "05:00", "02:00")
	f.hidden(t, "the pages agree")
	f.reword(t, "p2", "02:00", "08:00")
	f.shown(t, "they disagree again")
}

// Words put back as they were when it was dismissed hide it again.
func TestDismissedFactPutBack(t *testing.T) {
	for name, facts := range map[string]map[string]string{"one wording": same(3), "two wordings": mixed(3)} {
		t.Run(name, func(t *testing.T) {
			f := newFactPages(t, facts)
			f.dismiss(t)
			f.reword(t, "p2", "02:00", "07:00")
			f.shown(t, "changed")
			f.reword(t, "p2", "07:00", "02:00")
			f.hidden(t, "put back")
		})
	}
}

// Dismissals saved by an earlier Fipni need no upgrade. In one wording, they
// follow the new rule, so one that had come back after an edit is hidden
// again. In several, the row does not say which page said which: it holds
// while the pages are as they were, and comes back once.
func TestFactDismissedByAnEarlierFipni(t *testing.T) {
	t.Run("one wording", func(t *testing.T) {
		f := newFactPages(t, same(3))
		f.dismissAsBefore(t)
		f.edit(t, "p2")
		f.hidden(t, "a line added")
		f.reword(t, "p3", "02:00", "05:00")
		f.shown(t, "a page says another time")
	})
	t.Run("one wording, another page says it", func(t *testing.T) {
		f := newFactPages(t, same(2))
		f.dismissAsBefore(t)
		f.mustCreate(t, "alice", "p9", ownText("p9")+"\n\n"+factAt2)
		f.shown(t, "a page more")
	})
	t.Run("two wordings", func(t *testing.T) {
		f := newFactPages(t, mixed(3))
		f.dismissAsBefore(t)
		if _, err := f.TransferOwner("alice", "bob", ""); err != nil {
			t.Fatal(err)
		}
		f.hidden(t, "its pages changed owner")
		if _, err := f.TransferOwner("bob", "alice", ""); err != nil {
			t.Fatal(err)
		}
		f.edit(t, "p2")
		f.shown(t, "a line added")
		f.dismiss(t)
		f.edit(t, "p2")
		f.hidden(t, "dismissed again, then a line added")
	})
}
