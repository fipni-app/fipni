package store

import "strings"

// Search marks each match in a snippet with these two characters, from
// Unicode's private use area, which page text is not expected to hold (if it
// does, a stray ** shows). markSnippet then turns them into ** outside link
// addresses and drops them inside: marks inside "/test/**hello**-moved" made a
// wrong path for an agent copying it (found by a test agent).
const (
	matchStart = "\uE000"
	matchEnd   = "\uE001"
)

// snippetSQL asks SQLite for the snippet of the page text (column 3), with
// the marks above written as character numbers, not as the characters.
const snippetSQL = "snippet(search, 3, char(57344), char(57345), '…', 24)"

func markSnippet(raw string) string {
	var b strings.Builder
	depth := 0 // more than 0: inside a link's address, counting ( and )
	// A snippet that starts after the beginning of the page ("…") may start
	// inside an address, as in "…/garden/plan) and more": its first word then
	// has a ")" with no "(" before it.
	if rest, cut := strings.CutPrefix(raw, "…"); cut {
		word, _, _ := strings.Cut(strings.NewReplacer(matchStart, "", matchEnd, "").Replace(rest), " ")
		if before, _, found := strings.Cut(word, ")"); found && !strings.Contains(before, "(") {
			depth = 1
		}
	}
	for i := 0; i < len(raw); {
		rest := raw[i:]
		switch {
		case strings.HasPrefix(rest, matchStart) || strings.HasPrefix(rest, matchEnd):
			if depth == 0 {
				b.WriteString("**")
			}
			i += len(matchStart) // both marks are 3 bytes long
			continue
		case depth == 0 && strings.HasPrefix(rest, "]("):
			b.WriteString("](")
			depth = 1
			i += 2
			continue
		case depth > 0 && rest[0] == '(':
			depth++
		case depth > 0 && rest[0] == ')':
			depth--
		case depth > 0 && (rest[0] == ' ' || rest[0] == '\n' || rest[0] == '\t'):
			depth = 0 // an address ends at a space; a title may follow
		}
		b.WriteByte(rest[0])
		i++
	}
	return b.String()
}
