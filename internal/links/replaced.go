package links

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Mark is a "replaced" mark: ordinary text in a page which says that a fact,
// or the whole page, no longer holds, since when, and where the newer one is:
//
//	The backup runs at 02:00. **Replaced 2026-12-19:** [the new times](/backups/times)
//
// At the end of a paragraph, a list item or a table cell it is about what
// stands there. As the first thing on the page it is about the whole page.
type Mark struct {
	Line int    // the line of the page's text it starts on, from 1
	Day  string // the day as it was written; "" when there is none
	// Link is the page it points to. Linked is false when no link to a page
	// comes right after the day.
	Link   Link
	Linked bool
	Whole  bool // it is the first thing on the page: about the whole page
	// Placed is false when it is neither the first thing on the page nor at
	// the end of something, so nobody can tell what it is about.
	Placed bool
}

var (
	// markWords is how the bold text of a mark starts, in English or Spanish
	// whatever language Fipni is set to, as agents may write in either. What
	// follows is the day.
	markWords = regexp.MustCompile(`(?i)^(?:replaced(?:\s+on)?|sustituid[oa](?:\s+el)?)(?:[\s:]+|$)`)
	// dayLike is text meant as a day, right or wrong: three numbers.
	dayLike = regexp.MustCompile(`^\d{1,4}[-/.]\d{1,2}[-/.]\d{1,4}`)
)

// Marks returns the "replaced" marks in a page's text, in order, the badly
// written ones too. Bold text that starts with the word is taken as a mark
// only when a day or a link comes with it: "**Replaced the fan**" is just
// words. Like a link, a mark inside a code example does not count.
func Marks(content string) []Mark {
	var out []Mark
	eachMark(content, func(m Mark, _ ast.Node) { out = append(out, m) })
	return out
}

// WholePage returns the mark that says the whole page no longer holds, if
// there is one, badly written or not.
func WholePage(content string) (m Mark, found bool) {
	eachMark(content, func(one Mark, _ ast.Node) {
		if one.Whole {
			m, found = one, true
		}
	})
	return m, found
}

// WithoutReplaced returns a page's text without what its marks say no longer
// holds: each paragraph, list item's line or table cell that ends in one, the
// mark included. A mark about the whole page, or out of place, takes nothing
// away.
func WithoutReplaced(content string) string {
	var out strings.Builder
	kept := 0 // what comes before this byte was kept or left out already
	eachMark(content, func(m Mark, block ast.Node) {
		if m.Whole || !m.Placed {
			return
		}
		lines := block.Lines()
		start := lines.At(0).Start
		end := lines.At(lines.Len() - 1).Stop
		// Its line keeps its end, so that the next one stays a line of its own.
		end = start + len(strings.TrimRight(content[start:end], " \t\r\n"))
		out.WriteString(content[kept:start])
		kept = end
	})
	out.WriteString(content[kept:])
	return out.String()
}

// eachMark gives see every "replaced" mark in a page's text, in order, with
// the block it stands in.
func eachMark(content string, see func(m Mark, block ast.Node)) {
	// Most pages have no mark. Looking for its words first saves reading
	// every page found by a search as Markdown.
	if small := strings.ToLower(content); !strings.Contains(small, "replaced") && !strings.Contains(small, "sustituid") {
		return
	}
	source := []byte(content)
	doc := markdown.Parser().Parse(text.NewReader(source))
	type placed struct {
		Mark
		at    int // the byte of source where its words start
		block ast.Node
	}
	var found []placed
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		bold, ok := n.(*ast.Emphasis)
		if !ok || !entering || bold.Level != 2 {
			return ast.WalkContinue, nil
		}
		words, at := plainText(bold, source)
		start := markWords.FindString(words)
		if start == "" {
			return ast.WalkContinue, nil
		}
		m := Mark{Day: strings.TrimRight(words[len(start):], ": \t\n")}
		link, after := linkAfter(bold, source)
		if link == nil && !dayLike.MatchString(m.Day) {
			return ast.WalkContinue, nil
		}
		if link != nil {
			m.Link, m.Linked = PageAddress(link.Destination)
		}
		m.Whole = firstOnPage(bold)
		m.Placed = m.Whole || endsBlock(bold, after, source)
		found = append(found, placed{m, at, bold.Parent()})
		return ast.WalkContinue, nil
	})
	// The reader does not always give a table and the text around it in the
	// order they are written.
	slices.SortStableFunc(found, func(a, b placed) int { return a.at - b.at })
	line, counted := 1, 0 // the line that the byte at counted is on
	for _, m := range found {
		line += bytes.Count(source[counted:m.at], []byte("\n"))
		counted = m.at
		m.Line = line
		see(m.Mark, m.block)
	}
}

// plainText returns the words directly inside n, up to the first thing that is
// not plain words, and where in source they start.
func plainText(n ast.Node, source []byte) (words string, at int) {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		t, ok := c.(*ast.Text)
		if !ok {
			break
		}
		if b.Len() == 0 {
			at = t.Segment.Start
		}
		b.Write(t.Segment.Value(source))
		if t.SoftLineBreak() || t.HardLineBreak() {
			b.WriteByte('\n')
		}
	}
	return b.String(), at
}

// linkAfter returns the link that comes right after a mark's bold text, with
// at most a colon and spaces between them, or nil; and what follows the mark.
func linkAfter(bold ast.Node, source []byte) (link *ast.Link, after ast.Node) {
	next := bold.NextSibling()
	for next != nil && onlyOf(next, source, ": \t") {
		next = next.NextSibling()
	}
	if l, ok := next.(*ast.Link); ok {
		return l, l.NextSibling()
	}
	return nil, next
}

// onlyOf reports whether n is plain text made only of the given characters.
func onlyOf(n ast.Node, source []byte, chars string) bool {
	t, ok := n.(*ast.Text)
	return ok && len(bytes.Trim(t.Segment.Value(source), chars)) == 0
}

// endsBlock reports whether a mark stands at the end of a paragraph, a list
// item or a table cell, after something that it can be about. A full stop or a
// closing bracket may follow it. A heading does not count: it names what comes
// below it, and says nothing that could be replaced.
func endsBlock(bold, after ast.Node, source []byte) bool {
	block := bold.Parent()
	if block.Type() != ast.TypeBlock || block.Kind() == ast.KindHeading || bold.PreviousSibling() == nil {
		return false
	}
	for ; after != nil; after = after.NextSibling() {
		if !onlyOf(after, source, ".,;)] \t") {
			return false
		}
	}
	return true
}

// firstOnPage reports whether nothing comes before n on the page, except the
// page's title (a heading of the first level). It may stand in a quote block,
// as notices often do.
func firstOnPage(n ast.Node) bool {
	for ; n.PreviousSibling() == nil; n = n.Parent() {
		switch n.Parent().Kind() {
		case ast.KindDocument:
			return true
		case ast.KindParagraph, ast.KindBlockquote:
		default:
			return false
		}
	}
	title, ok := n.PreviousSibling().(*ast.Heading)
	return ok && title.Level == 1 && title.PreviousSibling() == nil && title.Parent().Kind() == ast.KindDocument
}
