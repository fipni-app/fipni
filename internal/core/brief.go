package core

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/links"
	"github.com/fipni-app/fipni/internal/store"
)

// The "current work" brief is the text of the pages tagged TagCurrentWork,
// which an agent gets when it starts a session, so that a new chat knows what
// is going on before it looks anything up. They are ordinary pages, and the
// agents keep them up to date.

const (
	// TagCurrentWork marks a page as part of the brief.
	TagCurrentWork = "current-work"
	// BriefMax is the most characters of page text in the brief, all pages
	// together. Paths, titles and days are not counted.
	BriefMax = 2000
)

// Brief is up to SessionListMax pages, newest change first, and how many there
// are in all. Pages replaced as a whole are left out.
type Brief struct {
	Pages []BriefPage
	Total int
}

// BriefPage is one page of the brief, as Fipni last saved it.
type BriefPage struct {
	store.Record
	Text string // what there was room for; "" when the page is only named
	Cut  bool   // the page holds more than Text: read it for the rest
}

// currentWork builds the brief. The newest page takes all the room it needs,
// and the next ones what is left.
//
// It reads the text Fipni saved, as search does, and not the page's file: what
// was written outside Fipni went past its checks, and this text goes to every
// agent unasked.
func (s *Service) currentWork() (Brief, error) {
	tagged, _, err := s.store.TaggedSince(TagCurrentWork, time.Time{}, math.MaxInt)
	if err != nil {
		return Brief{}, err
	}
	return s.briefOf(tagged), nil
}

// briefOf builds the brief of these pages. Each text is the one of the very
// version listed: a page can be moved or edited meanwhile, and another one can
// then be at its path, or its tag be gone.
func (s *Service) briefOf(tagged []store.Record) Brief {
	out := Brief{Pages: []BriefPage{}, Total: len(tagged)}
	room := BriefMax
	for _, r := range tagged {
		// The pages after the last one listed are only counted, not opened, so
		// a replaced one among them still counts.
		if len(out.Pages) == SessionListMax {
			break
		}
		text, ok := s.store.SavedVersion(r)
		if !ok { // its saved copy is damaged; fipni check reports that
			out.Pages = append(out.Pages, BriefPage{Record: r, Cut: true})
			continue
		}
		if _, replaced := links.WholePage(text); replaced {
			out.Total--
			continue
		}
		shown, cut := fitLines(text, room, room == BriefMax)
		room -= utf8.RuneCountInString(shown)
		out.Pages = append(out.Pages, BriefPage{r, shown, cut})
	}
	return out
}

// fitLines gives the whole lines at the start of a text that fit in room
// characters, without the empty lines around them, and whether anything was
// cut. When not even the first line fits, it gives nothing or, with
// breakLine, the words of that line that fit.
func fitLines(text string, room int, breakLine bool) (shown string, cut bool) {
	fits, upTo, all := firstChars(text, room)
	if all {
		return fits, false
	}
	if i := strings.LastIndexByte(upTo, '\n'); i >= 0 {
		if lines := strings.TrimRight(upTo[:i], " \t\r\n"); lines != "" {
			return lines, true
		}
	}
	if !breakLine {
		return "", true
	}
	return wholeWords(fits, upTo), true
}

// fitWords gives the words at the start of a text that fit in room characters,
// over as many lines as they take, and whether anything was cut.
func fitWords(text string, room int) (shown string, cut bool) {
	fits, upTo, all := firstChars(text, room)
	if all {
		return fits, false
	}
	return wholeWords(fits, upTo), true
}

// firstChars gives what fits in room characters of a text without the empty
// lines around it, and whether that is all of it. upTo is one character longer:
// it may be the end of a line or of a word.
func firstChars(text string, room int) (fits, upTo string, all bool) {
	text = strings.TrimRight(strings.TrimLeft(text, "\r\n"), " \t\r\n")
	end, n := len(text), 0
	for i := range text {
		if n == room {
			end = i
			break
		}
		n++
	}
	_, size := utf8.DecodeRuneInString(text[end:])
	return text[:end], text[:end+size], end == len(text)
}

// wholeWords leaves out a word that was cut, unless there is no other.
func wholeWords(fits, upTo string) string {
	if i := strings.LastIndexAny(upTo, " \t\n"); i >= 0 {
		if words := strings.TrimRight(upTo[:i], " \t\r\n"); words != "" {
			return words
		}
	}
	return fits
}
