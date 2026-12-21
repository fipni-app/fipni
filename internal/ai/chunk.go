package ai

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/links"
)

// A page is cut into pieces ("chunks"), and each is sent to the model by
// itself, so that all of a page counts, however long it is. Changing any of
// the sizes here, or the way of cutting, needs a migration that empties
// ai_vectors: pages done the old way would otherwise stay that way.

// MaxTokens is the most tokens one chunk may have, by the estimate below. A
// token is the piece of text a model counts in: a short word, part of a long
// one, or a single sign. Ollama runs nomic-embed-text with room for 2,048 and
// cuts the rest without saying so, and MaxText characters of a log or of
// Chinese are more than that (measured). So ordinary
// text is held by MaxText, and dense text by this. The rest of the 2,048 is
// room for the model's prefix and for an estimate that is a little low.
const MaxTokens = 1900

// maxBefore is the most characters that each of these may take in a chunk: the
// title, the heading, and half of what is repeated from before the chunk.
// Together they stay under half a chunk, so there is always room for its own
// text.
const maxBefore = 200

// Chunk is one piece of a page.
type Chunk struct {
	// Start and End are where the chunk's own text is in the page's text, in
	// bytes. Each chunk starts where the one before it ends.
	Start, End int
	// HeadingAt is where the nearest heading starts, at the chunk's start or
	// before it; -1 means there is none.
	HeadingAt int
	// Text is what is sent: the title, the nearest heading, some of the text
	// from before the chunk, then its own text.
	Text string
}

// Chunks cuts a page into pieces that each fit in MaxText characters and
// MaxTokens estimated tokens. A page that fits whole is one chunk: its title,
// a blank line and its text. The same page always gives the same chunks, and
// there is always at least one.
func Chunks(title, content string) []Chunk {
	headings := links.Headings(content)
	if whole := title + "\n\n" + content; fits(whole) {
		return []Chunk{{0, len(content), nearest(headings, skipSpace(content, 0)), whole}}
	}
	title = cutText(title, maxBefore) + "\n\n"
	end := len(strings.TrimRightFunc(content, unicode.IsSpace))
	var chunks []Chunk
	for start := 0; ; {
		// Only the first chunk can start with spaces: every other one starts
		// after them.
		own := skipSpace(content, start)
		heading := nearest(headings, own)
		before, from := title, own
		if start > 0 {
			from = overlapFrom(content, start)
			if heading >= 0 && heading < from { // else it is in the text below
				before += cutText(HeadingText(content, heading), maxBefore) + "\n\n"
			}
		}
		var size meter
		size.addText(before + content[from:own])
		cut := cutAt(content, own, max(own, end), headings, size)
		// Spaces after the cut belong to this chunk, but are not sent.
		next := skipSpace(content, cut)
		chunks = append(chunks, Chunk{start, next, heading, before + strings.TrimRightFunc(content[from:cut], unicode.IsSpace)})
		if next == len(content) {
			return chunks
		}
		start = next
	}
}

// cutAt is where the chunk whose own text starts at own ends. size already
// holds what is sent before that text.
//
// It finds the furthest point that fits. If that is not the end, it cuts at
// the last heading in the second half of what fits (so that short sections
// share a chunk); else between paragraphs; and only inside a paragraph that is
// itself too long, at the end of a line, of a sentence or of a word, or, when
// there is none, between two characters.
func cutAt(content string, own, end int, headings []int, size meter) int {
	var paragraph, line, sentence, word int // the last of each that fits; 0: none
	fit := own
	previous := ' '
	for fit < end {
		r, width := utf8.DecodeRuneInString(content[fit:])
		if unicode.IsSpace(r) && !unicode.IsSpace(previous) {
			word = fit
			if endsSentence(content[own:fit]) {
				sentence = fit
			}
			switch strings.Count(content[fit:skipSpace(content, fit)], "\n") {
			case 0:
			case 1:
				line = fit
			default:
				paragraph = fit
			}
		}
		if size.add(r); !size.fits() {
			break
		}
		fit += width
		if strings.ContainsRune(wideStops, r) {
			sentence = fit // no space follows these
		}
		previous = r
	}
	if fit == end {
		return end
	}
	if h := nearest(headings, skipSpace(content, fit)); h > own && h >= own+(fit-own)/2 {
		return h
	}
	for _, cut := range []int{paragraph, line, sentence, word} {
		if cut > 0 {
			return cut
		}
	}
	return fit
}

// overlapFrom is where the text repeated from before a chunk starts: a place
// in the 400 characters before it, so that a sentence cut in two, or one that
// leans on the one before it, is whole in one of them. It is the first start
// of a line, else of a sentence, else of a word, in the first half of those;
// with none there, all of them.
func overlapFrom(content string, start int) int {
	half, from := start, start
	for i := 0; i < 2*maxBefore && from > 0; i++ {
		_, width := utf8.DecodeLastRuneInString(content[:from])
		from -= width
		if i < maxBefore {
			half = from
		}
	}
	line, sentence, word := -1, -1, -1
	for i := skipSpace(content, from); i <= half && i < start; {
		text := strings.TrimRightFunc(content[:i], unicode.IsSpace)
		if text == "" || strings.Contains(content[len(text):i], "\n") {
			line = i
			break
		}
		if sentence < 0 && len(text) < i && endsSentence(text) {
			sentence = i
		}
		if word < 0 && len(text) < i {
			word = i
		}
		// On to the next word.
		space := strings.IndexFunc(content[i:start], unicode.IsSpace)
		if space < 0 {
			break
		}
		i = skipSpace(content, i+space)
	}
	for _, at := range []int{line, sentence, word} {
		if at >= 0 {
			return at
		}
	}
	return min(skipSpace(content, from), start)
}

// HeadingText is the words of the heading that starts at a place in a page's
// text, without the marks around them.
func HeadingText(content string, at int) string {
	line, _, _ := strings.Cut(content[at:], "\n")
	line = strings.TrimLeft(line, "> \t") // a heading inside a quote
	if inList := strings.TrimLeft(line, "*+- \t"); strings.HasPrefix(inList, "#") {
		line = inList
	}
	line = strings.TrimSpace(strings.TrimLeft(line, "#"))
	// "## Restore ##" may close with more marks; "## C#" does not.
	if open := strings.TrimRight(line, "#"); strings.HasSuffix(open, " ") {
		return strings.TrimSpace(open)
	}
	return line
}

// nearest is the last of headings at or before a place; -1 if there is none.
func nearest(headings []int, at int) int {
	if i, _ := slices.BinarySearch(headings, at+1); i > 0 {
		return headings[i-1]
	}
	return -1
}

// skipSpace is the first place from at on that holds no space.
func skipSpace(text string, at int) int {
	return len(text) - len(strings.TrimLeftFunc(text[at:], unicode.IsSpace))
}

// wideStops end a sentence in Chinese and Japanese, with no space after them.
const wideStops = "。！？"

// endsSentence says whether text ends a sentence, quotes and brackets after
// the stop included.
func endsSentence(text string) bool {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimRight(text, "\"')]}*_`»”’"))
	return strings.ContainsRune(".!?…"+wideStops, r)
}

// cutText is the first n characters of text.
func cutText(text string, n int) string {
	for i := range text {
		if n == 0 {
			return text[:i]
		}
		n--
	}
	return text
}

// meter counts a text's characters and estimates its tokens, one character at
// a time. The estimate was made for nomic-embed-text: at about 2,048 real
// tokens it came out level or higher for seven kinds of text, from English to
// hexadecimal. It is not a promise for every text.
type meter struct {
	characters int
	tokens     int  // in thirteenths of a token (oneToken)
	run        int  // Latin letters and digits since the last other character
	digits     bool // whether there is a digit among them
}

// oneToken makes the estimate's sums exact: a letter is 1/2.6 of a token, five
// thirteenths, and a letter or digit of a code is 1/1.3, ten thirteenths.
const oneToken = 13

// lastLatin is the last of Unicode's Latin letters that languages such as
// Spanish use. Beyond it a character counts as a token of its own.
const lastLatin = 0x24F

func (m *meter) add(r rune) {
	m.characters++
	if r <= lastLatin && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
		m.run++
		m.digits = m.digits || unicode.IsDigit(r)
		return
	}
	m.tokens += m.runTokens()
	m.run, m.digits = 0, false
	if r > lastLatin || !unicode.IsSpace(r) {
		m.tokens += oneToken // a mark, a symbol, or another alphabet
	}
}

func (m *meter) addText(text string) {
	for _, r := range text {
		m.add(r)
	}
}

// runTokens is the estimate for the letters and digits since the last other
// character. A model knows common words, but spells out numbers and codes, so a
// run with a digit in it, or a very long one, costs more.
func (m *meter) runTokens() int {
	switch {
	case m.run == 0:
		return 0
	case m.digits || m.run > 20:
		return max(oneToken, 10*m.run)
	default:
		return max(oneToken, 5*m.run)
	}
}

func (m *meter) fits() bool {
	return m.characters <= MaxText && m.tokens+m.runTokens() <= MaxTokens*oneToken
}

// fits says whether a text may be sent whole.
func fits(text string) bool {
	var m meter
	for _, r := range text {
		if m.add(r); !m.fits() {
			return false
		}
	}
	return true
}
