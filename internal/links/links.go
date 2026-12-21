// Package links finds links between pages in page text, and changes them when
// a page moves. It also finds a page's headings, with the same reader.
//
// Fipni understands one form of link: a Markdown link whose address is a page's
// path from the top, such as [the plan](/garden/plan) or
// [watering](/garden/plan#watering). Other forms, such as ../plan or web
// addresses, are left alone. Links are found with a real Markdown reader
// (goldmark), so an address inside a code example is not a link.
package links

import (
	"bytes"
	"net/url"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/fipni-app/fipni/internal/store"
)

// markdown reads page text the way the web page (M9) will show it: GitHub's
// flavour, with HTML written in a page kept as it is, so that a change to it
// shows when two versions are compared.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(html.WithUnsafe()))

// Link is one link to a page.
type Link struct {
	Path    string `json:"path"`              // the page's path, without the leading "/"
	Section string `json:"section,omitempty"` // what follows "#", if anything
}

// Find returns the links to pages in a page's text, in the order they appear,
// repeats included.
func Find(content string) []Link {
	source := []byte(content)
	doc := markdown.Parser().Parse(text.NewReader(source))
	var out []Link
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if link, ok := n.(*ast.Link); ok && entering {
			if l, ok := PageAddress(link.Destination); ok {
				out = append(out, l)
			}
		}
		return ast.WalkContinue, nil
	})
	return out
}

// Headings returns where each heading of a page's text starts, in bytes, in
// order: its line's first character that is not a space. A "#" line inside a
// code example is not a heading.
func Headings(content string) []int {
	source := []byte(content)
	doc := markdown.Parser().Parse(text.NewReader(source))
	var out []int
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if _, ok := n.(*ast.Heading); !ok || !entering || n.Lines().Len() == 0 {
			return ast.WalkContinue, nil // Lines is empty for a "#" with no words
		}
		// The reader gives where the heading's words start, after the "#".
		words := n.Lines().At(0).Start
		line := bytes.LastIndexByte(source[:words], '\n') + 1
		for line < words && (source[line] == ' ' || source[line] == '\t') {
			line++
		}
		out = append(out, line)
		return ast.WalkSkipChildren, nil
	})
	return out
}

// PageAddress reads a link's address: ok is true when it leads to a page, that
// is "/" followed by a valid page path, then optionally "#" and a section. The
// address is read as Markdown reads it: backslash escapes, character
// references and %-codes are undone first. Find uses it, and so does the web
// page, to send page links to its own page view by the same rule.
func PageAddress(destination []byte) (l Link, ok bool) {
	d := util.UnescapePunctuations(destination)
	d = util.ResolveNumericReferences(d)
	d = util.ResolveEntityNames(d)
	address, section, _ := strings.Cut(string(d), "#")
	rest, fromTop := strings.CutPrefix(address, "/")
	if !fromTop {
		return Link{}, false
	}
	// ValidPath also refuses "?", a second "/" at the start, and a "/" at
	// the end.
	decoded, err := url.PathUnescape(rest)
	if err != nil || store.ValidPath(decoded) != nil {
		return Link{}, false
	}
	return Link{Path: decoded, Section: section}, true
}

// LinksTo reports whether content has a link to the page at pagePath.
func LinksTo(content, pagePath string) bool {
	return slices.ContainsFunc(Find(content), func(l Link) bool { return l.Path == pagePath })
}

// Targets returns each page path content links to, once, in the order they
// first appear.
func Targets(content string) []string {
	var out []string
	// A map, not a search of out: a page may hold tens of thousands of
	// different links, and searching out for each would grow with the square.
	seen := map[string]bool{}
	for _, l := range Find(content) {
		if !seen[l.Path] {
			seen[l.Path] = true
			out = append(out, l.Path)
		}
	}
	return out
}

// Rewrite changes every link to the page at from into a link to the page at
// to, keeping any "#section". Only the addresses change: Fipni reads the text
// again after each change and keeps it only if the page reads exactly the same
// apart from those addresses. If any link to from is still there at the end,
// for example one written in a way Fipni cannot find in the text, nothing is
// changed and ok is false. A page with no link to from comes back as it was,
// with ok true.
func Rewrite(content, from, to string) (string, bool) {
	if !LinksTo(content, from) {
		return content, true
	}
	starts := candidates(content, from)
	// First try every place at once: the usual case, one reading of the page.
	all := content
	for _, c := range slices.Backward(starts) {
		all = all[:c.at] + "/" + to + all[c.at+c.length:]
	}
	before := render(content)
	if onlyAddresses(before, render(all), from, to) && !LinksTo(all, from) {
		return all, true
	}
	// Otherwise one place at a time, keeping only the changes that are safe.
	current, currentHTML := content, before
	for _, c := range slices.Backward(starts) {
		try := current[:c.at] + "/" + to + current[c.at+c.length:]
		tryHTML := render(try)
		if onlyAddresses(currentHTML, tryHTML, from, to) {
			current, currentHTML = try, tryHTML
		}
	}
	if LinksTo(current, from) {
		return content, false
	}
	return current, true
}

type place struct{ at, length int }

// candidates finds where the address of a link to from may be written: "/" and
// the path (as it is, or with %-codes), coming after "(", "<" or a space, and
// followed by something that cannot be part of a path. Most are links; the
// others are refused by Rewrite's check. The conditions on what comes before
// and after only save time: the check is what decides.
func candidates(content, from string) []place {
	var out []place
	forms := []string{"/" + from}
	if escaped := "/" + EscapePath(from); escaped != forms[0] {
		forms = append(forms, escaped)
	}
	for _, form := range forms {
		for i := 0; ; {
			n := strings.Index(content[i:], form)
			if n < 0 {
				break
			}
			at := i + n
			i = at + 1
			if at == 0 || !strings.ContainsRune("(< \t\n", rune(content[at-1])) {
				continue
			}
			if end := at + len(form); end < len(content) && pathByte(content[end]) {
				continue
			}
			out = append(out, place{at, len(form)})
		}
	}
	slices.SortFunc(out, func(a, b place) int { return a.at - b.at })
	return out
}

// pathByte reports whether b can continue a page path (or a %-code in one).
// Bytes of letters such as ñ count, so "/notas/a" is not found inside
// "/notas/año".
func pathByte(b byte) bool {
	return b >= 0x80 || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
		strings.IndexByte("-_./%", b) >= 0
}

// EscapePath writes a page path as it goes in an address: %-codes for
// anything other than plain letters, digits and "-_./", as goldmark does.
func EscapePath(p string) string {
	return string(util.URLEscape([]byte(p), false))
}

func render(content string) string {
	var out bytes.Buffer
	if err := markdown.Convert([]byte(content), &out); err != nil {
		return "\x00" + err.Error() // never equal to a real page
	}
	return out.String()
}

// onlyAddresses reports whether after differs from before only in that some
// links to from now go to to, and at least one does.
func onlyAddresses(before, after, from, to string) bool {
	b, changedBefore := retarget(before, from, to)
	a, changedAfter := retarget(after, from, to)
	return a == b && changedAfter < changedBefore
}

// retarget points every link to from in rendered HTML at to, and counts them.
func retarget(rendered, from, to string) (string, int) {
	old := `href="` + string(util.EscapeHTML(util.URLEscape([]byte("/"+from), true)))
	replacement := `href="` + string(util.EscapeHTML(util.URLEscape([]byte("/"+to), true)))
	var out strings.Builder
	count := 0
	for {
		i := strings.Index(rendered, old)
		if i < 0 {
			out.WriteString(rendered)
			return out.String(), count
		}
		end := i + len(old)
		if end < len(rendered) && (rendered[end] == '"' || rendered[end] == '#') {
			out.WriteString(rendered[:i] + replacement)
			count++
		} else {
			out.WriteString(rendered[:end])
		}
		rendered = rendered[end:]
	}
}
