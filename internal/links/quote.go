package links

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// PageWords is a page's text made ready to look for quotes in. It is kept in
// two ways, as whoever quotes a page may copy either.
type PageWords struct {
	read    string // as it reads: without Markdown's marks
	written string // as it is written, with them
	// places gives both again, with where in the page they come from. Most
	// pages never need it, so it is made when first asked for.
	places func() (read, written placed)
}

// WordsOf makes a page's text ready to look for quotes in.
func WordsOf(content string) PageWords {
	both := func() (read, written placed) { return oneSpaced(reading(content)), oneSpaced(asWritten(content)) }
	read, written := both()
	return PageWords{read.text, written.text, sync.OnceValues(both)}
}

// Has reports whether a quote's exact words are on the page. Line breaks, extra
// spaces and Markdown's marks do not matter; every word, number and full stop
// does, and so do capitals and whether a task is ticked. Only whole words count:
// "costs 10" is not on a page that says "costs 100". The address of a link does
// not: Fipni changes it in the page when the page it leads to moves.
func (p PageWords) Has(quote string) bool {
	q := WordsOf(quote)
	return hasWhole(p.read, q.read, nil) || hasWhole(p.read, q.written, nil) || hasWhole(p.written, q.written, p.readsWhole)
}

// readsWhole reports whether words found in the text as it is written cut no
// word or number where the page is read. "**can**not" has a mark after "can",
// but reads "cannot".
func (p PageWords) readsWhole(start, end int) bool {
	read, written := p.places()
	from, to := read.find(written.at[start]), read.find(written.at[end-1]+1)
	// Words that are not read at all, such as a link's address, have nothing
	// beside them to be cut from.
	return from == to || !cuts(read.text[:from], read.text[from:]) && !cuts(read.text[:to], read.text[to:])
}

// placed is text taken from a page, with the byte of the page that each of its
// bytes comes from. They are in the order of the page.
type placed struct {
	text string
	at   []int
}

// find returns the first byte of text that comes from a place in the page or
// from after it.
func (p placed) find(at int) int {
	n, _ := slices.BinarySearch(p.at, at)
	return n
}

// asWritten is all of a page's text.
func asWritten(content string) placed {
	at := make([]int, len(content))
	for i := range at {
		at[i] = i
	}
	return placed{content, at}
}

// oneSpaced puts one space between the words of p, and leaves out the marks of
// lists, quote blocks, headings and tables that stand alone between spaces: a
// quote over several list items has them in the middle of its line.
func oneSpaced(p placed) placed {
	var text strings.Builder
	at := make([]int, 0, len(p.at))
	from := 0 // where in p the next word is looked for
	for w := range strings.FieldsSeq(p.text) {
		start := from + strings.Index(p.text[from:], w)
		from = start + len(w)
		if w == "-" || w == "*" || w == "+" || w == ">" || w == "|" || strings.Trim(w, "#") == "" {
			continue
		}
		if text.Len() > 0 {
			text.WriteByte(' ')
			at = append(at, p.at[start-1])
		}
		text.WriteString(w)
		at = append(at, p.at[start:from]...)
	}
	return placed{text.String(), at}
}

// listNumber is the mark of an item in a numbered list.
var listNumber = regexp.MustCompile(`^\d{1,9}[.)]$`)

// escaped is what Markdown reads as another character: a mark behind a
// backslash, or a character written by its name or number.
var escaped = regexp.MustCompile(`\\[!-/:-@\[-\x60{-~]|&#?[0-9A-Za-z]+;`)

// piece is what is read of one block of a page.
type piece struct {
	at    int // the byte of the page where it starts
	words []byte
	from  []int // the byte of the page that each byte of words comes from
}

// add adds words that stand in the page as they are read, from a place on.
func (p *piece) add(words []byte, at int) {
	p.words = append(p.words, words...)
	for i := range words {
		p.from = append(p.from, at+i)
	}
}

// addFor adds words that the page has something else for at a place.
func (p *piece) addFor(words string, at int) {
	p.words = append(p.words, words...)
	for range len(words) {
		p.from = append(p.from, at)
	}
}

// addSegment adds a part of the page as it is.
func (p *piece) addSegment(source []byte, part text.Segment) {
	words := part.Value(source)
	p.addFor(string(words[:part.Padding]), part.Start)
	p.add(words[part.Padding:], part.Start)
}

func (p *piece) addSegments(source []byte, parts *text.Segments) {
	for _, part := range parts.Sliced(0, parts.Len()) {
		p.addSegment(source, part)
	}
}

// addEscaped adds a part of the page with what is escaped in it as it is read.
func (p *piece) addEscaped(source []byte, part text.Segment) {
	done := part.Start
	for _, m := range escaped.FindAllIndex(source[part.Start:part.Stop], -1) {
		start, stop := part.Start+m[0], part.Start+m[1]
		p.add(source[done:start], done)
		p.addFor(string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(source[start:stop])))), start)
		done = stop
	}
	p.add(source[done:part.Stop], done)
}

// reading returns the words of a page without Markdown's marks, a space
// between one block and the next. A numbered list keeps its numbers, and a
// list of tasks its boxes: a quote with another number, or with a box that is
// ticked where the page's is not, is not what the page says.
func reading(content string) placed {
	source := []byte(content)
	doc := markdown.Parser().Parse(text.NewReader(source))
	pieces := []piece{{}}
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if n.Type() == ast.TypeBlock {
			next := piece{at: pieces[len(pieces)-1].at}
			if lines := n.Lines(); lines != nil && lines.Len() > 0 {
				next.at = lines.At(0).Start
				if n.Kind() != east.KindTableCell {
					// Before a block's own words its line holds only the marks
					// of what it stands in.
					line := bytes.LastIndexByte(source[:next.at], '\n') + 1
					for _, mark := range bytes.Fields(source[line:next.at]) {
						if listNumber.Match(mark) {
							next.addFor(string(mark)+" ", line)
						}
					}
				}
			}
			switch n := n.(type) {
			case *ast.CodeBlock, *ast.FencedCodeBlock:
				next.addSegments(source, n.Lines())
			case *ast.HTMLBlock:
				next.addSegments(source, n.Lines())
				if n.HasClosure() {
					next.addSegment(source, n.ClosureLine)
				}
			}
			pieces = append(pieces, next)
			return ast.WalkContinue, nil
		}
		here := &pieces[len(pieces)-1]
		switch n := n.(type) {
		case *ast.Text:
			if n.Parent().Kind() == ast.KindCodeSpan {
				here.addSegment(source, n.Segment)
			} else {
				here.addEscaped(source, n.Segment)
			}
			if n.SoftLineBreak() || n.HardLineBreak() {
				here.addFor(" ", n.Segment.Stop)
			}
		case *ast.AutoLink:
			label := n.Label(source)
			here.add(label, n.Pos()+max(bytes.Index(source[n.Pos():], label), 0))
		case *ast.RawHTML:
			here.addSegments(source, n.Segments)
		case *east.TaskCheckBox:
			box := "[ ] "
			if n.IsChecked {
				box = "[x] "
			}
			here.addFor(box, n.Pos())
		}
		return ast.WalkContinue, nil
	})
	// The reader does not always give a table and the text around it in the
	// order they are written.
	slices.SortStableFunc(pieces, func(a, b piece) int { return a.at - b.at })
	out := &piece{}
	for _, p := range pieces {
		if len(p.words) > 0 {
			out.words = append(append(out.words, p.words...), ' ')
			out.from = append(append(out.from, p.from...), p.from[len(p.from)-1])
		}
	}
	return placed{string(out.words), out.from}
}

// hasWhole reports whether words are in s with no word or number cut at either
// end. also is one more check on a place they are at, or nil.
func hasWhole(s, words string, also func(start, end int) bool) bool {
	if words == "" {
		return false
	}
	for from := 0; ; {
		n := strings.Index(s[from:], words)
		if n < 0 {
			return false
		}
		start := from + n
		end := start + len(words)
		if !cuts(s[:start], s[start:]) && !cuts(s[:end], s[end:]) && (also == nil || also(start, end)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(s[start:])
		from = start + size
	}
}

// cuts reports whether the place between left and right is inside a word or a
// number: "ba|ckup", "10|.50", "03:|00", "can|'t", "-|5".
func cuts(left, right string) bool {
	a, size := utf8.DecodeLastRuneInString(left)
	before, _ := utf8.DecodeLastRuneInString(left[:len(left)-size])
	b, size := utf8.DecodeRuneInString(right)
	after, _ := utf8.DecodeRuneInString(right[size:])
	switch {
	case inWord(a) && inWord(b), joined(a, b, after), joined(before, a, b):
		return true
	}
	return (a == '-' || a == '−') && unicode.IsDigit(b) && !inWord(before)
}

// joined reports whether mark makes one word or number of what is on its two
// sides.
func joined(left, mark, right rune) bool {
	if unicode.IsDigit(left) && unicode.IsDigit(right) {
		return strings.ContainsRune(".,:/-'’", mark)
	}
	return unicode.IsLetter(left) && unicode.IsLetter(right) && (mark == '\'' || mark == '’')
}

// inWord reports whether r is part of a word. Languages written without spaces
// between words have no such thing to cut.
func inWord(r rune) bool {
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) {
		return false
	}
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}
