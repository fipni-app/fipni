package core

import (
	"slices"
	"time"

	"github.com/fipni-app/fipni/internal/links"
	"github.com/fipni-app/fipni/internal/store"
)

// What can be wrong with a "replaced" mark (links.Mark) in a page that was just
// saved. Each names the mark's line in Value. The page is saved all the same.
const (
	WarningMarkDay    = "mark_day"     // it has no day, or one not written as 2026-12-19
	WarningMarkFuture = "mark_future"  // its day has not come yet; Path holds the day
	WarningMarkLink   = "mark_link"    // no link to a page follows the day
	WarningMarkNoPage = "mark_no_page" // its link leads to no page in use; Path is where
	WarningMarkPlace  = "mark_place"   // it is not where Fipni can tell what it is about
	WarningMarkMore   = "mark_more"    // Value warnings are listed, and there are more
)

// maxMarkWarnings is the most warnings about marks that one save answers with.
// A variable only so tests can make it small.
var maxMarkWarnings = 10

// latestDay is the last day that has begun, or is about to, anywhere in the
// world at a moment. Clocks run up to 14 hours ahead of UTC, so an agent may
// rightly write tomorrow's day as Fipni's computer sees it: one day more than
// the day in UTC allows for that, wherever the computer is.
func latestDay(now time.Time) string {
	return now.UTC().AddDate(0, 0, 1).Format(sourceDateShape)
}

// markWarnings says what is wrong with the "replaced" marks in a page's text,
// for the agent that just saved it.
func markWarnings(a *store.Access, content string, now time.Time) []Warning {
	var out []Warning
	found := map[string]bool{} // the pages already looked up
	for _, m := range links.Marks(content) {
		if day, err := time.Parse(sourceDateShape, m.Day); err != nil {
			out = append(out, Warning{Code: WarningMarkDay, Value: m.Line})
		} else if day.Format(sourceDateShape) > latestDay(now) {
			out = append(out, Warning{Code: WarningMarkFuture, Value: m.Line, Path: m.Day})
		}
		if !m.Linked {
			out = append(out, Warning{Code: WarningMarkLink, Value: m.Line})
		} else {
			inUse, seen := found[m.Link.Path]
			if !seen {
				inUse = leadsToPage(a, m.Link.Path)
				found[m.Link.Path] = inUse
			}
			if !inUse {
				out = append(out, Warning{Code: WarningMarkNoPage, Value: m.Line, Path: m.Link.Path})
			}
		}
		if !m.Placed {
			out = append(out, Warning{Code: WarningMarkPlace, Value: m.Line})
		}
		if len(out) > maxMarkWarnings {
			return append(out[:maxMarkWarnings], Warning{Code: WarningMarkMore, Value: maxMarkWarnings})
		}
	}
	return out
}

// leadsToPage reports whether a link to a path reaches a page in use, there or
// where that page has moved to. It is only for a warning, so a failure to read
// the path counts as yes.
func leadsToPage(a *store.Access, pagePath string) bool {
	here, err := a.LivePageAt(pagePath)
	return err != nil || here || livePageFrom(a, pagePath) != ""
}

// Replaced says that a whole page no longer holds, as the mark at its top
// does. What is wrong with that mark is left out here rather than repeated:
// the page is replaced all the same, and whoever saved it was warned.
type Replaced struct {
	Day string // the day it was replaced; "" when the mark has no day that can be right
	// Newer is where the newer page is now, also when it moved since; "" when
	// the mark leads to no other page in use.
	Newer string
}

// replacedPage says whether a whole page was replaced, or nil.
func replacedPage(a *store.Access, p store.Page, now time.Time) *Replaced {
	m, found := links.WholePage(p.Content)
	if !found {
		return nil
	}
	r := &Replaced{}
	if _, err := time.Parse(sourceDateShape, m.Day); err == nil && m.Day <= latestDay(now) {
		r.Day = m.Day
	}
	if m.Linked {
		r.Newer = m.Link.Path
		if here, err := a.LivePageAt(m.Link.Path); err != nil || !here {
			r.Newer = livePageFrom(a, m.Link.Path)
		}
		if r.Newer == p.Path {
			r.Newer = "" // a page cannot be its own newer page
		}
	}
	return r
}

// replacedAmong says which of these pages were replaced, by page ID, for a
// list that shows pages without their text. It looks in the version that the
// list is about, as Fipni saved it: lists are made from what Fipni saved, so what
// was done to a page's file outside Fipni neither adds a mark nor hides one. It
// never fails the list: a page whose saved copy is damaged is left out.
func (s *Service) replacedAmong(records []store.Record) map[string]*Replaced {
	out := map[string]*Replaced{}
	for _, r := range records {
		if text, ok := s.store.SavedVersion(r); ok {
			if replaced := replacedPage(s.store.Access, store.Page{Record: r, Content: text}, s.store.Now()); replaced != nil {
				out[r.ID] = replaced
			}
		}
	}
	return out
}

// notReplaced are the pages the tidy-up check has warnings about: all but the
// ones replaced as a whole.
func notReplaced(pages []store.Page) []store.Page {
	var out []store.Page
	for _, p := range pages {
		if _, replaced := links.WholePage(p.Content); !replaced {
			out = append(out, p)
		}
	}
	return out
}

// withoutReplacedFacts are the pages as the tidy-up check compares them with
// each other: without the facts that no longer hold. An old fact is meant to
// look like the newer one.
func withoutReplacedFacts(pages []store.Page) []store.Page {
	out := slices.Clone(pages)
	for i := range out {
		out[i].Content = links.WithoutReplaced(out[i].Content)
	}
	return out
}

// shown is the result of a page that someone reads: result, and whether the
// whole page was replaced.
func (s *Service) shown(p store.Page) Result {
	r := s.result(p)
	r.Replaced = replacedPage(s.store.Access, p, s.store.Now())
	return r
}

// saved is the result of a page that was just saved from what an agent sent:
// result, and what is wrong with the marks in its text.
func (s *Service) saved(p store.Page) Result {
	r := s.result(p)
	r.Warnings = append(r.Warnings, markWarnings(s.store.Access, p.Content, s.store.Now())...)
	return r
}
