package ai

import (
	"encoding/hex"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// checkChunks is what must be true of every page's chunks, whatever the page.
func checkChunks(t *testing.T, title, content string) []Chunk {
	t.Helper()
	chunks := Chunks(title, content)
	if len(chunks) == 0 {
		t.Fatal("no chunks")
	}
	at := 0
	for i, c := range chunks {
		if c.Start != at || c.End < c.Start || c.End > len(content) {
			t.Fatalf("chunk %d is %d to %d, after one that ends at %d", i, c.Start, c.End, at)
		}
		at = c.End
		own := content[c.Start:c.End]
		if !utf8.ValidString(own) || !utf8.ValidString(c.Text) {
			t.Fatalf("chunk %d cuts a character in two", i)
		}
		if len(chunks) > 1 && strings.TrimSpace(own) == "" {
			t.Fatalf("chunk %d of %d holds nothing", i, len(chunks))
		}
		if !strings.HasSuffix(strings.TrimRightFunc(c.Text, unicode.IsSpace), strings.TrimSpace(own)) {
			t.Fatalf("chunk %d: its own text is not at the end of what is sent", i)
		}
		if !strings.HasPrefix(c.Text, title+"\n\n") {
			t.Fatalf("chunk %d does not start with the title: %.80q", i, c.Text)
		}
		if n := utf8.RuneCountInString(c.Text); n > MaxText || !fits(c.Text) {
			t.Fatalf("chunk %d is too long: %d characters", i, n)
		}
		if c.HeadingAt < -1 || c.HeadingAt > skipSpace(content, c.Start) || c.HeadingAt >= len(content) {
			t.Fatalf("chunk %d: heading at %d, start %d", i, c.HeadingAt, c.Start)
		}
	}
	if at != len(content) {
		t.Fatalf("the chunks end at %d of %d", at, len(content))
	}
	if !slices.Equal(chunks, Chunks(title, content)) {
		t.Fatal("the same page gave other chunks")
	}
	return chunks
}

// A page that fits whole is one chunk, sent exactly as before there were
// chunks.
func TestChunksShortPage(t *testing.T) {
	for _, content := range []string{"", "body", "# Heading\n\nbody\n", "  \n\n", strings.Repeat("word ", 799)} {
		chunks := checkChunks(t, "T", content)
		if len(chunks) != 1 || chunks[0].Text != "T\n\n"+content {
			t.Errorf("%.20q: %d chunks, the first %.40q", content, len(chunks), chunks[0].Text)
		}
	}
	// Exactly MaxText characters with the title fit; one more does not.
	exact := strings.Repeat("seven. ", MaxText/7)[:MaxText-4] + "."
	if n := len(checkChunks(t, "T", exact)); n != 1 {
		t.Errorf("exactly MaxText: %d chunks", n)
	}
	if n := len(checkChunks(t, "T", exact+".")); n != 2 {
		t.Errorf("one more: %d chunks", n)
	}
	// So many spaces that they do not fit: still one chunk, without them.
	if chunks := checkChunks(t, "T", strings.Repeat("\n", 3*MaxText)); len(chunks) != 1 || chunks[0].Text != "T\n\n" {
		t.Errorf("only blank lines: %d chunks", len(chunks))
	}
}

// Ordinary text is cut near MaxText; text with more tokens to a character is
// cut sooner, so that the model reads all of each chunk.
func TestChunksDenseText(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	noise := make([]byte, 20000)
	random.Read(noise)
	var logs strings.Builder
	for i := range 400 {
		fmt.Fprintf(&logs, "2026-01-02T03:%02d:%02d.%03dZ level=info msg=\"request done\" id=%08x ms=%d\n", i/60%60, i%60, i, random.Uint32(), i%97)
	}
	for _, c := range []struct {
		name, content string
		least, most   int // characters sent for a full chunk
	}{
		{"English", strings.Repeat("The nightly backup keeps fourteen archives on the second disk. ", 500), MaxText - 100, MaxText},
		{"log", logs.String(), 2000, 3600},
		{"hexadecimal", hex.EncodeToString(noise), 2400, 2500},
		{"Chinese", strings.Repeat("备份每天晚上运行一次并保留十四份存档。", 500), 1800, 1900},
	} {
		chunks := checkChunks(t, "T", c.content)
		for i, chunk := range chunks[:len(chunks)-1] {
			if n := utf8.RuneCountInString(chunk.Text); n < c.least || n > c.most {
				t.Errorf("%s: chunk %d sends %d characters, want %d to %d", c.name, i, n, c.least, c.most)
			}
		}
	}
}

// The estimate, rule by rule.
func TestTokenEstimate(t *testing.T) {
	for _, c := range []struct {
		text string
		want int // thirteenths of a token
	}{
		{"", 0}, {"a", 13}, {"to be", 26}, {"backup", 30}, {"día", 15}, {strings.Repeat("a", 20), 100},
		{strings.Repeat("a", 21), 210}, {"7", 13}, {"a1b2c3", 60}, {"a, b", 39}, {"备份", 26}, {" \n\t", 0}, {"x_y", 39},
	} {
		var m meter
		m.addText(c.text)
		if got := m.tokens + m.runTokens(); got != c.want || m.characters != utf8.RuneCountInString(c.text) {
			t.Errorf("%q: %d thirteenths, want %d (%d characters)", c.text, got, c.want, m.characters)
		}
	}
}

const sentence = "The nightly backup keeps fourteen archives. " // 44 characters

// Where a page is cut: at a heading when there is one far enough on, else
// between paragraphs, and inside a paragraph only when it is too long itself.
func TestChunksCutPlaces(t *testing.T) {
	text := func(n int) string { return strings.TrimSpace(strings.Repeat(sentence, n)) }
	cut := func(content string) (before, after string) {
		t.Helper()
		c := checkChunks(t, "T", content)[0]
		return content[:c.End], content[c.End:]
	}
	// Two headings fit: the later one is taken, though a paragraph ends
	// after it.
	_, after := cut("# One\n\n" + text(50) + "\n\n## Two\n\n" + text(20) + "\n\n" + text(80))
	if !strings.HasPrefix(after, "## Two\n") {
		t.Errorf("heading: the next chunk starts %.30q", after)
	}
	// A heading in the first half would make a short chunk: a paragraph's end
	// is taken instead.
	before, _ := cut("# One\n\n" + text(20) + "\n\n## Two\n\n" + text(40) + "\n\n" + text(80))
	if !strings.Contains(before, "## Two") || !strings.HasSuffix(before, ".\n\n") {
		t.Errorf("early heading: the first chunk ends %.30q", before[len(before)-30:])
	}
	// A "#" line in a code block is no heading.
	_, after = cut(text(20) + "\n\n" + text(30) + "\n\n```\n" + strings.Repeat("run it\n", 60) + "# a comment\n" + strings.Repeat("run it\n", 300) + "```\n")
	if strings.HasPrefix(after, "# a comment") || !strings.HasPrefix(after, "```") {
		t.Errorf("comment in code: the next chunk starts %.30q", after)
	}
	for _, c := range []struct{ name, content, ends, starts string }{
		{"lines", strings.Repeat("one line without a stop\n", 400), "stop\n", "one line"},
		{"lines of Windows", strings.Repeat("one line without a stop\r\n", 400), "stop\r\n", "one line"},
		{"sentences", strings.Repeat(sentence, 200), "archives. ", "The nightly"},
		{"quoted sentences", strings.Repeat(`He said "stop the timer now." `, 300), `now." `, "He said"},
		{"words", strings.Repeat("word and ", 900), " ", ""},
		{"Chinese sentences", strings.Repeat("备份每天晚上运行一次。", 400), "。", "备份"},
	} {
		before, after := cut(c.content)
		if !strings.HasSuffix(before, c.ends) || !strings.HasPrefix(after, c.starts) {
			t.Errorf("%s: cut between %q and %.20q", c.name, before[len(before)-20:], after)
		}
	}
	// Nothing to cut at: between two characters.
	if before, _ := cut(strings.Repeat("é", 9000)); utf8.RuneCountInString(before) < 1000 {
		t.Errorf("one long word: the first chunk has %d characters", utf8.RuneCountInString(before))
	}
}

// A later chunk starts with the title and its nearest heading, then repeats a
// little of what comes before it.
func TestChunksHeadingAndOverlap(t *testing.T) {
	var content strings.Builder
	content.WriteString("Intro.\n\n## Restore the *archive* ##\n\n")
	for i := range 200 {
		fmt.Fprintf(&content, "Step %d is to wait for the disk.\n", i)
	}
	content.WriteString("\n## Last one\n\nThe end.")
	page := content.String()
	chunks := checkChunks(t, "Backups", page)
	if len(chunks) < 3 {
		t.Fatalf("%d chunks", len(chunks))
	}
	if chunks[0].HeadingAt != -1 || !strings.HasPrefix(chunks[0].Text, "Backups\n\nIntro.") {
		t.Errorf("the first chunk: heading at %d, %.40q", chunks[0].HeadingAt, chunks[0].Text)
	}
	// The second repeats the first, which is short, and its heading with it.
	if c := chunks[1]; strings.Count(c.Text, "Restore") != 1 || !strings.HasPrefix(c.Text, "Backups\n\nIntro.\n\n## Restore") {
		t.Errorf("the second chunk starts %.80q", c.Text)
	}
	c := chunks[2]
	if c.HeadingAt != strings.Index(page, "## Restore") {
		t.Errorf("heading at %d", c.HeadingAt)
	}
	rest, ok := strings.CutPrefix(c.Text, "Backups\n\nRestore the *archive*\n\nStep ")
	if !ok {
		t.Fatalf("the third chunk starts %.80q", c.Text)
	}
	own := strings.TrimSpace(page[c.Start:c.End])
	repeated := len("Step ") + len(rest) - len(own)
	if repeated < maxBefore || repeated > 2*maxBefore || !strings.HasSuffix(page[:c.Start], rest[:repeated-len("Step ")]) {
		t.Errorf("%d characters repeated: %.60q", repeated, rest)
	}
	// With the heading in the repeated text or its own, it is not put before
	// it a second time.
	page = strings.TrimSpace(strings.Repeat(sentence, 80)) + "\n\n## Here\n\n" + strings.Repeat(sentence, 85)
	c = checkChunks(t, "T", page)[1]
	if strings.Count(c.Text, "Here") != 1 || page[c.HeadingAt:c.HeadingAt+7] != "## Here" {
		t.Errorf("heading at the cut: at %d, named %d times", c.HeadingAt, strings.Count(c.Text, "Here"))
	}
}

func TestHeadingText(t *testing.T) {
	for line, want := range map[string]string{
		"# One": "One", "### Two words  \nmore": "Two words", "## Restore ##": "Restore", "## C#": "C#",
		"> ## Quoted": "Quoted", "- # In a list": "In a list", "Underlined\n===": "Underlined", "## -5 degrees": "-5 degrees",
		"## *Note*": "*Note*", "## One\r\n": "One",
	} {
		if got := HeadingText("x\n"+line, 2); got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

// The largest page Fipni takes, in the kinds of text that are hardest on the
// chunker: done, and soon.
func TestChunksLargestPages(t *testing.T) {
	const size = 1 << 20
	for name, piece := range map[string]string{
		"blank lines": "\n", "headings": "# a\n", "one letter": "a", "spaces and words": "a      ", "log": "03:04:05 id=9f8e done\n",
	} {
		chunks := checkChunks(t, "T", strings.Repeat(piece, size/len(piece)))
		t.Logf("%s: %d chunks", name, len(chunks))
	}
}

func FuzzChunks(f *testing.F) {
	f.Add("T", "short", 1)
	f.Add("A title", "# H\n\ntext. More text!\n\n```\n# no\n```\n", 300)
	f.Add("T", "备份。\r\n\r\n> ## Q\n", 500)
	f.Add("T", "   \n\t\n x", 2000)
	f.Add("é", "Setext\n===\n- # list\n\n\u00a0\u2003word\u0301 ", 400)
	f.Fuzz(func(t *testing.T, title, piece string, times int) {
		// What Fipni takes as a title and a text (core.checkTitle and
		// checkContent).
		if !utf8.ValidString(title) || strings.TrimSpace(title) == "" || utf8.RuneCountInString(title) > 200 ||
			!utf8.ValidString(piece) || times < 1 || len(piece)*times > 100_000 {
			t.Skip()
		}
		checkChunks(t, title, strings.Repeat(piece, times))
	})
}
