package core

import (
	"slices"
	"strings"
	"unicode"

	"github.com/fipni-app/fipni/internal/links"
	"github.com/fipni-app/fipni/internal/store"
)

// What can be wrong with the quote of a source that was just sent (M14 step 5).
// Value is the source's number and Path the page it names. The page is saved
// all the same.
const (
	WarningQuoteNotThere = "quote_not_there" // the words are not on that page
	WarningQuoteTrash    = "quote_trash"     // that page is in the trash
	// WarningQuoteNoPage: "from" starts with "/" and no page was ever there, so
	// nothing was looked for. It may be a file, so only a save says it.
	WarningQuoteNoPage = "quote_no_page"
)

// MissingQuote is a source whose quote is not, or no longer, on the page it
// names.
type MissingQuote struct {
	Page    store.Record // the page that has the source
	Source  store.Source
	InTrash bool // the page it names is in the trash
}

// quoteCheck looks for quotes on the pages their sources name. It reads each
// of those pages once.
type quoteCheck struct {
	// saved returns the text Fipni last saved of the page in use at a path: what
	// was changed outside Fipni does not count. inUse is true when a page is
	// there; ok is false when its text cannot be read, or none is there.
	saved func(pagePath string) (text string, ok, inUse bool)
	// movedTo says where the page an old path leads to is now, or "".
	movedTo func(oldPath string) string
	// trashed reports whether the page that was at a path is in the trash.
	trashed func(pagePath string) bool
	read    map[string]links.PageWords // by path
}

// look returns what is wrong with a source's quote, as a warning code, and the
// path of the page it names; "" when nothing is, or nothing was looked for.
func (c *quoteCheck) look(src store.Source) (problem, pagePath string) {
	// What was redacted cannot be found, and a warning would be a reason to
	// write the secret again.
	if src.Quote == "" || strings.Contains(src.Quote, Redacted) {
		return "", ""
	}
	pagePath, fromTop := namedPage(src.From)
	if pagePath != "" {
		now := pagePath
		text, ok, inUse := c.saved(now)
		if !inUse {
			if now = c.movedTo(pagePath); now != "" {
				text, ok, inUse = c.saved(now)
			}
		}
		switch {
		case inUse && !ok:
			return "", "" // "fipni check" reports a page that cannot be read
		case inUse:
			words, seen := c.read[now]
			if !seen {
				words = links.WordsOf(text)
				if c.read == nil {
					c.read = map[string]links.PageWords{}
				}
				c.read[now] = words
			}
			if words.Has(src.Quote) {
				return "", ""
			}
			return WarningQuoteNotThere, pagePath
		case c.trashed(pagePath):
			return WarningQuoteTrash, pagePath
		}
	}
	if fromTop {
		return WarningQuoteNoPage, strings.TrimSpace(src.From)
	}
	return "", ""
}

// namedPage reads a source's "from" as the path of a page, with or without the
// "/" that links start with, as reading a page gives its path without. It is
// "" when the whole of it cannot be one, such as a sentence that names a page;
// whether a page is there is for the caller to look up. fromTop is true when it
// is one word that starts with "/", so that a page or a file was meant.
func namedPage(from string) (pagePath string, fromTop bool) {
	from = strings.TrimSpace(from)
	fromTop = strings.HasPrefix(from, "/") && !strings.ContainsFunc(from, unicode.IsSpace)
	if l, ok := links.PageAddress([]byte("/" + strings.TrimPrefix(from, "/"))); ok {
		pagePath = l.Path
	}
	return pagePath, fromTop
}

// trashedAt reports whether the page that a path leads to, there or through an
// old path, is in the trash. A failure to read counts as no.
func trashedAt(a *store.Access, pagePath string) bool {
	if here, err := a.LivePageAt(pagePath); err != nil || here {
		return false
	}
	if moved, err := a.Redirect(pagePath); err == nil {
		return moved.Deleted()
	}
	there, err := a.TrashedPageAt(pagePath)
	return err == nil && there
}

// quoteWarnings says which quotes of the sources that were just sent are not on
// the pages they name.
func (s *Service) quoteWarnings(sources []store.Source) []Warning {
	check := quoteCheck{
		saved: func(p string) (string, bool, bool) {
			text, inUse, err := s.store.SavedText(p)
			return text, err == nil, inUse
		},
		movedTo: func(p string) string { return livePageFrom(s.store.Access, p) },
		trashed: func(p string) bool { return trashedAt(s.store.Access, p) },
	}
	var out []Warning
	for i, src := range sources {
		if problem, pagePath := check.look(src); problem != "" {
			out = append(out, Warning{Code: problem, Value: i + 1, Path: pagePath})
		}
	}
	return out
}

// missingQuotes lists the quotes that are not, or no longer, on the page they
// name, by the path of the page that has them.
func missingQuotes(in tidyInput) []MissingQuote {
	texts := map[string]string{}
	for _, t := range in.texts {
		texts[t.Path] = t.Content
	}
	check := quoteCheck{movedTo: in.movedTo, trashed: in.trashed, saved: func(p string) (string, bool, bool) {
		// A page in use whose saved copy is damaged has no text here, and so
		// seems not to be there: that is never listed.
		text, ok := texts[p]
		return text, ok, ok
	}}
	out := []MissingQuote{}
	for _, page := range in.pages {
		for _, src := range page.Sources {
			if problem, _ := check.look(src); problem == WarningQuoteNotThere || problem == WarningQuoteTrash {
				out = append(out, MissingQuote{Page: page.Record, Source: src, InTrash: problem == WarningQuoteTrash})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b MissingQuote) int { return strings.Compare(a.Page.Path, b.Page.Path) })
	return out
}
