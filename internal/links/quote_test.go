package links

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestHasQuote(t *testing.T) {
	const page = "# Backup times\n\nThe **backup** runs at\n03:00, and [the copy](/backups/copy) at 04:30. It costs 100 euros,\n" +
		"not -5, and it can't `rm *.old` by itself\\*. Más rápido: ñandú &amp; co.\n\n" +
		"- First *item*.\n- Second item.\n  - Third, below it.\n\n" +
		"1. Stop the timer.\n2. Run it.\n\n" +
		"> Quoted\n> words.\n\n" +
		"| Host | Port |\n|---|---|\n| nas | 10.50 |\n\n" +
		"```\nfipni   backup --now **x**\n```\n\n" +
		"See https://example.org/a_b for `two  words`. 10 - 5 and wi-fi. 備份在三點執行。\n\n" +
		"<div>\nraw words\n</div>\n"
	words := WordsOf(page)
	for _, c := range []struct {
		quote string
		want  bool
	}{
		// As it reads, and as it is written.
		{"The backup runs at 03:00, and the copy at 04:30.", true},
		{"The **backup** runs at 03:00, and [the copy](/backups/copy) at 04:30.", true},
		{"  The   backup\truns\nat 03:00 ", true},
		{"backup** runs at", true},
		{"/backups/copy", true},
		{"# Backup times", true},
		{"Backup times The backup runs", true},
		{"can't rm *.old by itself*.", true},
		{"can't `rm *.old` by itself\\*.", true},
		{"Más rápido: ñandú & co.", true},
		{"See https://example.org/a_b for", true},
		{"fipni backup --now **x**", true},
		{"two words", true},
		{"raw words", true},
		{"<div> raw words </div>", true},
		// Over several items, lines, cells and blocks.
		{"- First *item*. - Second item. - Third, below it.", true},
		{"First item. Second item.", true},
		{"> Quoted > words.", true},
		{"Quoted words.", true},
		{"| nas | 10.50 |", true},
		{"nas 10.50", true},
		{"Host Port nas", true},
		{"1. Stop the timer. 2. Run it.", true},
		{"Stop the timer.", true},
		// Numbers count, those of a list too.
		{"2. Stop the timer.", false},
		{"Stop the timer. Run it.", false},
		{"1. Stop the timer. 3. Run it.", false},
		{"3. Run it.", false},
		// The price of the rule on lone marks.
		{"10 5 and wi-fi", true},
		// Every word, capital, number and full stop.
		{"The backup runs at 04:00", false},
		{"The backup runs at 03:00.", false},
		{"the backup runs", false},
		{"The backup always runs at 03:00", false},
		{"Mas rapido", false},
		// Whole words and numbers only, at both ends.
		{"It costs 10", false},
		{"costs 100 euros", true},
		{"00 euros", false},
		{"ackup runs", false},
		{"The backup run", false},
		{"runs at 03", false},
		{"00, and the copy", false},
		{"nas 10", false},
		{"nas 10.", false},
		{"50", false},
		{"it can", false},
		{"t rm", false},
		{"5, and it", false},
		{"-5, and it", true},
		{"and wi", true},
		{"example.org/a", false},
		// A later place counts when an earlier one is cut.
		{"it", true},
		// No spaces between words, so none is cut.
		{"在三點", true},
		{"在四點", false},
		// Nothing to look for.
		{"", false},
		{"-", false},
		{"| - |", false},
	} {
		if got := words.Has(c.quote); got != c.want {
			t.Errorf("%q: %v, want %v", c.quote, got, c.want)
		}
	}
	// The bold word at the start of each keeps the text as it is written from
	// helping: only what was read of it can match.
	for _, c := range []struct{ page, quote string }{
		{"**Run** this:\n\n```sh\nfipni backup\n```\n\nThen wait.", "Run this: fipni backup Then wait."},
		{"**Run** this:\n\n    fipni backup\n\nThen wait.", "Run this: fipni backup Then wait."},
		{"**See** this:\n\n<!-- a note\nits end -->\n\nThen wait.", "See this: <!-- a note its end --> Then wait."},
		{"**Delete** `a\\*b` now.", "Delete a\\*b now."},
		{"**One**  \ntwo.", "One two."},
		{"**One**\\\ntwo.", "One two."},
		{"**See** https://example.org/a_b and <https://example.org/c> there.", "See https://example.org/a_b and https://example.org/c there."},
		{"**Press** <kbd>X</kbd> twice.", "Press <kbd>X</kbd> twice."},
		{"| **Step** | What |\n|---|---|\n| **No.** 4. | stop |", "Step What No. 4. stop"},
		{"**See** ![the map](/map.png) here.", "See the map here."},
	} {
		if words := WordsOf(c.page); !words.Has(c.quote) {
			t.Errorf("%q is not found in %q, read as %q", c.quote, c.page, words.read)
		}
	}
	// And what differs there is not on the page.
	for _, c := range []struct{ page, quote string }{
		{"**Delete** `a\\*b &amp; c` now.", "Delete a*b & c now."},
		{"**See** https://example.org/a there.", "See https://example.org/b there."},
		{"**See** <https://example.org/a> there.", "See there."},
		{"**Press** <kbd>X</kbd> twice.", "Press <b>X</b> twice."},
	} {
		if words := WordsOf(c.page); words.Has(c.quote) {
			t.Errorf("%q is found in %q, read as %q", c.quote, c.page, words.read)
		}
	}
	if WordsOf("").Has("x") || WordsOf("").Has("") {
		t.Error("an empty page has a quote")
	}
}

// A mark inside a word or a number does not part it: the quote must be whole
// where the page is read, also when it is copied as it is written (M14 step
// 10). What a quote leaves out of a formatted text does not matter, but the box
// of a task counts, as the number of a list does.
func TestHasQuoteBesideMarks(t *testing.T) {
	for _, c := range []struct {
		page, quote string
		want        bool
	}{
		{"We **can**not publish it.", "can", false},
		{"We **can**not publish it.", "We **can**", false},
		{"We **can**not publish it.", "not publish it.", false},
		{"We **can**not publish it.", "cannot publish", true},
		{"We **can**not publish it.", "We **can**not publish", true},
		{"The price is **10**.50 euros.", "10", false},
		{"The price is **10**.50 euros.", "The price is **10**", false},
		{"The price is **10**.50 euros.", "50 euros.", false},
		{"The price is **10**.50 euros.", "The price is **10**.50", true},
		{"The price is 10.**50** euros.", "The price is 10", false},
		{"It costs `10`.50 euros.", "10", false},
		{"Not -**5** but 5.1.", "5", false},
		{"The ~~back~~up runs.", "back", false},
		{"The [back](/a)up runs.", "back", false},
		{"The [back](/a)up runs.", "[back](/a)", false},
		{"The ![back](/a.png)up runs.", "back", false},
		{"It can\\'t stop at 10\\.50.", "It can", false},
		{"It can\\'t stop at 10\\.50.", "It can\\'t stop at 10", false},
		{"It can\\'t stop at 10\\.50.", "It can\\'t stop at 10\\.50", true},
		{"The caf&eacute;s open.", "The caf", false},
		{"The caf&eacute;s open.", "The caf&eacute;s", true},
		{"The caf&eacute;s open.", "The cafés", true},
		{"Write \\&amp; there.", "Write &amp; there.", true},
		{"**See** https://example.org/a_b now.", "**See** https://example.org/a", false},
		// Whole words beside a mark are still found, as they are written too.
		{"The **backup** runs.", "**backup**", true},
		{"The **backup** runs.", "backup** runs", true},
		{"The **backup runs** at (*10*), or **-5**.", "runs** at (*10*), or **-5", true},
		{"The [backup](/a) runs.", "The [backup](/a)", true},
		{"The [backup](/a)s run.", "/a", true},
		{"See <https://example.org/a> now.", "https://example.org/a> now", true},
		{"- **One**\n- Two", "- **One** - Two", true},
		{"can**not** and **can**", "can", true}, // the second one is whole
		{"```\nls **x**y\n```\n\n**Then** stop.", "ls **x", true},
		{"備份**在三**點執行。", "**在三**", true},
		// The box of a task.
		{"- [ ] Publish it.", "- [x] Publish it.", false},
		{"- [x] Publish it.", "- [ ] Publish it.", false},
		{"- [ ] Publish **it**.", "- [x] Publish it.", false},
		{"- [x] Publish it.", "- [x] Publish it.", true},
		{"- [X] Publish **it**.", "- [x] Publish it.", true},
		{"- [ ] Publish **it**.", "[ ] Publish it.", true},
		{"- [x] Publish it.", "Publish it.", true},
		{"- [x] Build **it**.\n- [ ] Publish it.", "- [x] Build it. - [ ] Publish it.", true},
		{"- [x] Build **it**.\n- [ ] Publish it.", "- [x] Build it. - [x] Publish it.", false},
		// The address of a link is not looked at, as Fipni changes it itself.
		{"See [the copy](/b/copy) now.", "See [the copy](/copy) now.", true},
		{"See [the copy](/b/copy) now.", "See [a copy](/b/copy) now.", false},
	} {
		if got := WordsOf(c.page).Has(c.quote); got != c.want {
			t.Errorf("%q on %q: %v, want %v", c.quote, c.page, got, c.want)
		}
	}
}

// Each byte that is read comes from a place in the page, in order, whatever the
// page holds: the check beside marks looks it up there.
func placesInOrder(page string) bool {
	for _, p := range []placed{reading(page), oneSpaced(reading(page)), oneSpaced(asWritten(page))} {
		if len(p.at) != len(p.text) || !slices.IsSorted(p.at) || len(p.at) > 0 && (p.at[0] < 0 || p.at[len(p.at)-1] > len(page)) {
			return false
		}
	}
	return true
}

// A page at the size limit with the quote's words cut at every place is looked
// through in a moment.
func TestHasQuoteOnAHugePage(t *testing.T) {
	words := WordsOf(strings.Repeat("a", 1<<20))
	if words.Has(strings.Repeat("a", 500)) {
		t.Error("part of a word was taken for a word")
	}
}

// Sentences written in every kind of block, one right after another: each, and
// each with the next one, is found as it reads. The bold word in each keeps the
// text as it is written from helping. The reader gives a table and the text
// around it out of order.
func TestQuotesInRandomPages(t *testing.T) {
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 14))
		var page strings.Builder
		var said []string
		for i := range 2 + r.IntN(7) {
			bold, plain := fmt.Sprintf("The **word%d** is %d.", i, i), fmt.Sprintf("The word%d is %d.", i, i)
			kind := []string{"%s\n", "- %s\n", "> %s\n", "## %s\n", "| %s |\n|---|\n", "  %s\n", "* %s\n"}[r.IntN(7)]
			if strings.HasSuffix(page.String(), "|---|\n") {
				// Or this would be a row of that table. With a "-" right below,
				// the reader gives the table before the text above it.
				page.WriteString([]string{"\n", "- \n\n"}[r.IntN(2)])
			}
			page.WriteString(strings.Replace(kind, "%s", bold, 1) + strings.Repeat("\n", r.IntN(2)))
			said = append(said, plain)
		}
		if !placesInOrder(page.String()) {
			t.Fatalf("seed %d: the places are wrong in\n%s", seed, page.String())
		}
		words := WordsOf(page.String())
		for i, s := range said {
			if !words.Has(s) || i > 0 && !words.Has(said[i-1]+" "+s) {
				t.Fatalf("seed %d: %q or the one before it is not found in\n%s\nread as %q", seed, s, page.String(), words.read)
			}
		}
		if words.Has(said[1] + " " + said[0]) {
			t.Fatalf("seed %d: found in the wrong order in\n%s", seed, page.String())
		}
	}
}

// Any text at all is read without stopping the program, and its own lines are
// on it.
func TestQuotesFromRandomText(t *testing.T) {
	parts := []string{"word", " ", "\n", "\n\n", "**", "*", "_", "`", "```\n", "- ", "1. ", "> ", "# ", "|", "|---|\n", "[", "](/a)", "]: /b", "<", "<!--", "-->",
		"\\", "&amp;", "é", "備", "\t", "    ", "~~", "---\n", "===\n", "![", "https://x.org", "[ ] ", "\r\n", "\u00a0"}
	for seed := range uint64(5000) {
		r := rand.New(rand.NewPCG(seed, 5))
		var page strings.Builder
		for range 1 + r.IntN(30) {
			page.WriteString(parts[r.IntN(len(parts))])
		}
		if !placesInOrder(page.String()) {
			t.Fatalf("seed %d: the places are wrong in %q", seed, page.String())
		}
		words := WordsOf(page.String())
		for _, line := range strings.Split(page.String(), "\n") {
			if oneSpaced(asWritten(line)).text != "" && !words.Has(line) {
				t.Fatalf("seed %d: the line %q is not found in %q", seed, line, page.String())
			}
		}
	}
}
