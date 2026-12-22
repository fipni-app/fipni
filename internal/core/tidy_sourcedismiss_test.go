package core

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// A dismissed old source stays hidden until the source itself changes: where it
// is from, the day it was checked, or its quote (M14 step 8b).

// setSources puts these sources on a page in place of the ones it has, as alice.
func (s *Service) setSources(t *testing.T, path string, list ...store.Source) {
	t.Helper()
	p, err := s.store.Get(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", path, p.Revision, store.Change{Sources: &list}); err != nil {
		t.Fatal(err)
	}
}

// manual is a source from the manual.
func manual(day, quote string) store.Source {
	return store.Source{From: "the manual", Checked: day, Quote: quote}
}

// sourcePage is an install with one page, "p", that has these sources.
type sourcePage struct {
	*Service
	dir      string
	settings config.Config
	now      time.Time
}

func newSourcePage(t *testing.T, list ...store.Source) *sourcePage {
	t.Helper()
	s, dir, settings := tidyInstall(t)
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "The pump runs at night.", Sources: list}); err != nil {
		t.Fatal(err)
	}
	return &sourcePage{s, dir, settings, time.Now()}
}

func (p *sourcePage) set(t *testing.T, list ...store.Source) {
	t.Helper()
	p.setSources(t, "p", list...)
}

// old are the old sources shown, and how many warnings are hidden. The agents'
// check must say the same as the person's.
func (p *sourcePage) old(t *testing.T) ([]OldSource, int) {
	t.Helper()
	r, err := PersonTidyOf(p.store.Access, p.dir, p.Settings(), p.now)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := p.Tidy("alice", p.now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tidyCodes(agents), tidyCodes(r)) || agents.Dismissed != r.Dismissed {
		t.Errorf("agents see %v and %d dismissed, the person %v and %d", tidyCodes(agents), agents.Dismissed, tidyCodes(r), r.Dismissed)
	}
	return r.OldSources, r.Dismissed
}

// want checks how many are hidden, and which are shown: "day quote", the oldest
// first.
func (p *sourcePage) want(t *testing.T, when string, hidden int, shown ...string) {
	t.Helper()
	old, dismissed := p.old(t)
	var got []string
	for _, o := range old {
		got = append(got, strings.TrimSpace(o.Source.Checked+" "+o.Source.Quote))
	}
	if !slices.Equal(got, shown) || dismissed != hidden {
		t.Errorf("%s: %q shown and %d hidden, want %q and %d", when, got, dismissed, shown, hidden)
	}
}

// code is the code of the first old source shown.
func (p *sourcePage) code(t *testing.T) string {
	t.Helper()
	old, _ := p.old(t)
	if len(old) == 0 {
		t.Fatal("no old source is shown")
	}
	return old[0].Code()
}

func (p *sourcePage) dismiss(t *testing.T, code string) {
	t.Helper()
	got, err := dismissOne(p.store.Access, p.dir, p.Settings(), code, p.now)
	if err != nil || got.Kind != TidyOldSource || got.About != "p" || got.Already || got.Lasting {
		t.Fatalf("dismiss: %+v %v", got, err)
	}
}

// Edits that leave the source alone leave it hidden, also one to another source
// of the page, or where it stands in the list.
func TestDismissedSourceOutlivesOtherEdits(t *testing.T) {
	for name, quote := range map[string]string{"no quote": "", "with a quote": "Runs at night."} {
		t.Run(name, func(t *testing.T) {
			it := manual("2020-01-01", quote)
			p := newSourcePage(t, it)
			p.dismiss(t, p.code(t))
			p.want(t, "just dismissed", 1)
			for range 2 {
				p.edit(t, "p")
				p.want(t, "a line added", 1)
			}
			p.set(t, store.Source{From: "Ana"}, it)
			p.want(t, "another source put before it", 1)
			p.set(t, it, store.Source{From: "Ana", Checked: "2021-01-01"})
			p.want(t, "another old source, from elsewhere", 1, "2021-01-01")
			p.set(t, it)
			page, err := p.store.Get("p")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.Move("alice", "p", page.Revision, "z/moved"); err != nil {
				t.Fatal(err)
			}
			p.want(t, "moved", 1)
			if _, err := p.TransferOwner("alice", "bob", ""); err != nil {
				t.Fatal(err)
			}
			p.want(t, "given to another owner", 1)
		})
	}
}

// A change to any part of the source brings it back, and the source as it was
// hides it again. Dismissed as it is now, it follows the same rule.
func TestDismissedSourceComesBackWhenItChanges(t *testing.T) {
	for _, c := range []struct {
		name          string
		before, after store.Source
	}{
		{"checked later, and old again", manual("2020-01-01", ""), manual("2021-01-01", "")},
		{"an earlier day", manual("2020-01-01", ""), manual("2019-01-01", "")},
		{"another quote", manual("2020-01-01", "Runs at night."), manual("2020-01-01", "Runs at noon.")},
		{"a quote added", manual("2020-01-01", ""), manual("2020-01-01", "Runs at night.")},
		{"the quote taken away", manual("2020-01-01", "Runs at night."), manual("2020-01-01", "")},
		{"another day, the same quote", manual("2020-01-01", "Runs at night."), manual("2021-01-01", "Runs at night.")},
		{"from elsewhere", manual("2020-01-01", ""), store.Source{From: "the manual, page 4", Checked: "2020-01-01"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newSourcePage(t, c.before)
			code := p.code(t)
			p.dismiss(t, code)
			p.set(t, c.after)
			p.want(t, "after the change", 0, strings.TrimSpace(c.after.Checked+" "+c.after.Quote))
			if same := p.code(t) == code; same != (c.before.From == c.after.From) {
				t.Errorf("the code was %s and is %s", code, p.code(t))
			}
			p.set(t, c.before)
			p.want(t, "as it was", 1)
			p.set(t, c.after)
			p.dismiss(t, p.code(t))
			p.edit(t, "p")
			p.want(t, "dismissed again, then a line added", 1)
		})
	}
}

// Checked again, it is off the list and is not counted as hidden; once the new
// day is too old as well, it shows again.
func TestDismissedSourceCheckedAgain(t *testing.T) {
	p := newSourcePage(t, manual("2020-01-01", ""))
	p.dismiss(t, p.code(t))
	today := p.now.Format(sourceDateShape)
	p.set(t, manual(today, ""))
	p.want(t, "checked today", 0)
	p.now = p.now.AddDate(0, 0, p.Settings().SourceMaxAgeDays+2)
	p.want(t, "the new day is too old", 0, today)
}

// One page may name the same place more than once. They share a code, and one
// dismissal hides them all; each then comes back by itself.
func TestDismissedSourcesFromOnePlace(t *testing.T) {
	for name, second := range map[string]string{"two days": "2021-01-01", "one day": "2020-01-01"} {
		t.Run(name, func(t *testing.T) {
			one, two := manual("2020-01-01", "one"), manual(second, "two")
			p := newSourcePage(t, one, two)
			p.want(t, "at first", 0, "2020-01-01 one", second+" two")
			code := p.code(t)
			p.dismiss(t, code)
			p.want(t, "dismissed", 2)
			if got, err := dismissOne(p.store.Access, p.dir, p.Settings(), code, p.now); err != nil || !got.Already {
				t.Errorf("dismissed twice: %+v %v", got, err)
			}
			p.edit(t, "p")
			p.want(t, "a line added", 2)
			p.set(t, two, one)
			p.want(t, "in another order", 2)

			p.set(t, one)
			p.want(t, "only the first is left", 1)
			if got, err := dismissOne(p.store.Access, p.dir, p.Settings(), code, p.now); err != nil || !got.Already {
				t.Errorf("the one left, dismissed again: %+v %v", got, err)
			}
			p.set(t, manual("2020-01-01", "one, reworded"), two)
			p.want(t, "the first changed", 1, "2020-01-01 one, reworded")
			p.set(t, one, manual(second, "two, reworded"))
			p.want(t, "the second changed", 1, second+" two, reworded")
			p.set(t, one, two, manual("2022-01-01", "three"))
			p.want(t, "a third", 2, "2022-01-01 three")
			p.dismiss(t, code)
			p.want(t, "all three", 3)

			if _, err := undismissOne(p.store.Access, code); err != nil {
				t.Fatal(err)
			}
			p.want(t, "undismissed", 0, "2020-01-01 one", second+" two", "2022-01-01 three")
		})
	}
}

// One that was not old yet when the other was dismissed shows once it is.
func TestDismissedSourceDoesNotHideALaterOne(t *testing.T) {
	today := time.Now().Format(sourceDateShape)
	p := newSourcePage(t, manual("2020-01-01", ""), manual(today, ""))
	p.dismiss(t, p.code(t))
	p.want(t, "dismissed", 1)
	p.now = p.now.AddDate(0, 0, p.Settings().SourceMaxAgeDays+2)
	p.want(t, "the other is old too", 1, today)
	p.dismiss(t, p.code(t))
	p.want(t, "dismissed too", 2)
}

// Dismissals saved by an earlier Fipni hold the fingerprint of the whole page,
// and need no upgrade: they hold until the next edit of the page, also through
// a change of owner, and the warning shows once more. Dismissed again, it
// follows the new rule.
func TestSourceDismissedByAnEarlierFipni(t *testing.T) {
	for name, list := range map[string][]store.Source{
		"one source":         {manual("2020-01-01", "")},
		"two from one place": {manual("2020-01-01", "one"), manual("2021-01-01", "two")},
	} {
		t.Run(name, func(t *testing.T) {
			p := newSourcePage(t, list...)
			page, err := p.store.Get("p")
			if err != nil {
				t.Fatal(err)
			}
			if err := p.store.DismissTidy(store.TidyDismissal{Code: p.code(t), Kind: TidyOldSource, About: "p", Fingerprints: page.Hash}); err != nil {
				t.Fatal(err)
			}
			p.want(t, "dismissed by an earlier Fipni", len(list))
			for _, owners := range [][2]string{{"alice", "bob"}, {"bob", "alice"}} {
				if _, err := p.TransferOwner(owners[0], owners[1], ""); err != nil {
					t.Fatal(err)
				}
				p.want(t, "given to "+owners[1], len(list))
			}
			p.edit(t, "p")
			if old, dismissed := p.old(t); len(old) != len(list) || dismissed != 0 {
				t.Errorf("a line added: %d shown and %d hidden, want all %d shown", len(old), dismissed, len(list))
			}
			p.dismiss(t, p.code(t))
			p.edit(t, "p")
			p.want(t, "dismissed again, then a line added", len(list))
		})
	}
}
