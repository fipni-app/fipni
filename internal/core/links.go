package core

import (
	"slices"

	"github.com/fipni-app/fipni/internal/links"
	"github.com/fipni-app/fipni/internal/store"
)

// maxLinkedFrom is the most pages Links lists as linking to a page; it says
// how many there are in all. A variable only so tests can make it small.
var maxLinkedFrom = 500

// WarningLinked says how many pages link to a page that was just trashed.
const WarningLinked = "linked"

// LinkOut is a page that a page links to.
type LinkOut struct {
	Path  string
	Found bool // the link leads to a page in use
	// MovedTo is where the page is now, when the link leads there through
	// a redirect from an old path.
	MovedTo string
}

// PageLinks is what a page links to, and what links to it.
type PageLinks struct {
	Path string
	// Found is true when a page is in use at Path. Links to a path with no
	// page are still listed, so an agent can see what would break.
	Found bool
	// MovedTo is set when Path is an old path of a page in use: where it is.
	MovedTo string
	Out     []LinkOut // in the order they first appear in the page
	// In are the pages that link to Path, or to one of the old paths of the
	// page at Path, by path; at most maxLinkedFrom.
	In []store.Record
	// InTotal is how many pages link there, even past maxLinkedFrom.
	InTotal int
	// OldPaths are the paths that lead to the page at Path, if one is there.
	OldPaths []string
}

// Links says which pages a page links to and which pages link to it. The
// pages are read when asked, so the answer is never out of date.
func (s *Service) Links(who, pagePath string) (PageLinks, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return PageLinks{Path: pagePath, Out: []LinkOut{}, In: []store.Record{}, OldPaths: []string{}}, err
	}
	return LinksOf(s.store.Access, pagePath)
}

// LinksOf is Links without the check on who asks: for the person's
// "fipni links", which reads only the database and works while the server runs.
func LinksOf(a *store.Access, pagePath string) (PageLinks, error) {
	out := PageLinks{Path: pagePath, Out: []LinkOut{}, In: []store.Record{}, OldPaths: []string{}}
	if err := store.ValidPath(pagePath); err != nil {
		return out, err
	}
	pages, err := a.Texts()
	if err != nil {
		return out, err
	}
	inUse := map[string]bool{}
	for _, p := range pages {
		inUse[p.Path] = true
	}
	targets := []string{pagePath}
	for _, p := range pages {
		if p.Path != pagePath {
			continue
		}
		out.Found = true
		for _, target := range links.Targets(p.Content) {
			l := LinkOut{Path: target, Found: inUse[target]}
			if !l.Found {
				l.MovedTo = livePageFrom(a, target)
				l.Found = l.MovedTo != ""
			}
			out.Out = append(out.Out, l)
		}
		old, err := a.RedirectsTo(p.ID)
		if err != nil {
			return out, err
		}
		out.OldPaths = old
		targets = append(targets, old...)
	}
	if !out.Found {
		out.MovedTo = livePageFrom(a, pagePath)
	}
	for _, p := range pages {
		if p.Path != pagePath && linksToAny(p.Content, targets) {
			out.InTotal++
			if len(out.In) < maxLinkedFrom {
				out.In = append(out.In, p.Record)
			}
		}
	}
	return out, nil
}

// livePageFrom returns where the page an old path leads to is now, if it is
// in use, or "".
func livePageFrom(a *store.Access, oldPath string) string {
	target, err := a.Redirect(oldPath)
	if err != nil || target.Deleted() {
		return ""
	}
	return target.Path
}

func linksToAny(content string, paths []string) bool {
	return slices.ContainsFunc(links.Find(content), func(l links.Link) bool { return slices.Contains(paths, l.Path) })
}

// linkedFrom counts the pages in use that link to a page that was just
// trashed, at its path or one of its old paths. It is only for a warning, so
// a failure to read counts as none. The page is in the trash by now, so its
// links to itself are not counted.
func (s *Service) linkedFrom(r store.Record) int {
	pages, err := s.store.Texts()
	if err != nil {
		return 0
	}
	targets, err := s.store.RedirectsTo(r.ID)
	if err != nil {
		return 0
	}
	targets = append(targets, r.Path)
	n := 0
	for _, p := range pages {
		if linksToAny(p.Content, targets) {
			n++
		}
	}
	return n
}
