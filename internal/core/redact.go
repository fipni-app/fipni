package core

import (
	"errors"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/store"
)

// Redacted is what scrubbed text is replaced with.
const Redacted = "[redacted]"

// Scrub takes secret-like text out of a page's text, and whole lines the person
// names (counted from 1). A private key block goes from its first line to its
// last, because the lines under the header are the key, also when the line
// named is its first. It returns the new
// text and how many pieces it took out.
func Scrub(text string, lines []int) (string, int) {
	in := strings.Split(text, "\n")
	out := make([]string, 0, len(in))
	parts := 0
	for i := 0; i < len(in); i++ {
		// A key block first: if a named line is its first line, the lines
		// under it are the key and must go too.
		if end := blockEnd(in, i); end >= 0 {
			out = append(out, Redacted+" private key")
			parts++
			i = end
			continue
		}
		if slices.Contains(lines, i+1) {
			out = append(out, Redacted)
			parts++
			continue
		}
		line, n := scrubLine(in[i])
		out = append(out, line)
		parts += n
	}
	return strings.Join(out, "\n"), parts
}

// ScrubSources takes secret-like text out of a page's sources, and whole
// sources the person names (counted from 1), which become Redacted, quote and
// all. When a source is checked is kept. After it, the scanner finds nothing in
// any of them. It returns the new list and how many pieces it took out.
func ScrubSources(list []store.Source, named []int) ([]store.Source, int) {
	out := make([]store.Source, 0, len(list))
	parts := 0
	for i, src := range list {
		if slices.Contains(named, i+1) {
			src.From = Redacted
			if src.Quote != "" {
				src.Quote = Redacted
			}
			parts++
		} else {
			var n, inQuote int
			src.From, n = Scrub(src.From, nil)
			src.Quote, inQuote = Scrub(src.Quote, nil)
			// The scanner also looks at a quote put in one line (secretsInSource).
			// What it finds only there can only be taken out there.
			if line, more := Scrub(quoteLine(src.Quote), nil); more > 0 {
				src.Quote = line
				inQuote += more
			}
			parts += n + inQuote
		}
		out = append(out, src)
	}
	return out, parts
}

// ScrubTags takes the tags that look like they hold a secret off a list, whole: a
// tag is one word, so nothing useful is left of it, and Redacted is not a tag
// that Fipni takes. It returns the new list and how many it took off.
func ScrubTags(tags []string) ([]string, int) {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if len(FindSecrets("tags", tag)) == 0 {
			out = append(out, tag)
		}
	}
	return out, len(tags) - len(out)
}

// blockEnd returns the last line of a key block that starts at line i, or -1
// if none starts there. A block with no end runs to the end of the text.
func blockEnd(in []string, i int) int {
	for _, p := range patterns {
		if p.end == "" || !p.re.MatchString(in[i]) {
			continue
		}
		for j := i; j < len(in); j++ {
			if strings.Contains(in[j], p.end) {
				return j
			}
		}
		return len(in) - 1
	}
	return -1
}

// scrubLine replaces each secret-like piece of one line. Where a pattern marks
// the value (as in PASSWORD=value), only the value goes, so the line still says
// what was there.
func scrubLine(line string) (string, int) {
	parts := 0
	for _, p := range patterns {
		if p.end != "" {
			continue
		}
		// From the last to the first, so the places found stay right.
		for _, m := range slices.Backward(p.matches(line)) {
			line = line[:m[0]] + Redacted + line[m[1]:]
			parts++
		}
	}
	return line, parts
}

// RedactStep is one saved version and what would be taken out of it. It never
// holds the text itself.
type RedactStep struct {
	Revision int
	Current  bool // the page's current version: a new version will be saved
	Findings []Finding
	Lines    []int // whole lines the person named
	Sources  []int // whole sources the person named, counted from 1
}

// PlanRedact says what Redact would take out of a page, without changing
// anything. target is a page path, or a page ID (needed for a page in the
// trash). revision 0 means every saved version; lines and sources may only be
// given with one version. A finding in the tags or the sources gives the tag's
// or the source's number as its Line. It is a person's command: no agent can
// reach it.
func PlanRedact(st *store.Store, target string, revision int, lines, sources []int) (store.Record, []RedactStep, error) {
	r, err := st.Find(target)
	if err != nil {
		return r, nil, err
	}
	if (len(lines) > 0 || len(sources) > 0) && revision == 0 {
		return r, nil, invalid("err_redact_needs_revision")
	}
	numbers := []int{revision}
	if revision == 0 {
		versions, err := st.Versions(r.ID)
		if err != nil {
			return r, nil, err
		}
		numbers = nil
		for _, v := range versions {
			numbers = append(numbers, v.Revision)
		}
	}
	var steps []RedactStep
	for _, n := range numbers {
		p, err := st.Revision(r.ID, n)
		if err != nil {
			return r, nil, err
		}
		step := RedactStep{Revision: n, Current: n == r.Revision}
		step.Findings = append(FindSecrets("title", p.Title), FindSecrets("content", p.Content)...)
		count := strings.Count(p.Content, "\n") + 1
		for _, line := range lines {
			if line < 1 || line > count {
				return r, nil, invalid("err_redact_lines", n, count)
			}
		}
		step.Lines = lines
		step.Findings = append(step.Findings, secretsInTags(p.Tags)...)
		for i, src := range p.Sources {
			step.Findings = append(step.Findings, secretsInSource(i+1, src)...)
		}
		for _, n := range sources {
			if n < 1 || n > len(p.Sources) {
				return r, nil, invalid("err_redact_sources", step.Revision, len(p.Sources))
			}
		}
		step.Sources = sources
		if len(step.Findings) > 0 || len(step.Lines) > 0 || len(step.Sources) > 0 {
			steps = append(steps, step)
		}
	}
	return r, steps, nil
}

// WaitingEdits lists the requests to change a page that Redact cancels: those
// still pending or approved, lowest number first.
func WaitingEdits(st *store.Store, pageID string) ([]int64, error) {
	open, err := st.Approvals(true, -1) // no limit
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, p := range slices.Backward(open) {
		if p.PageID == pageID && p.Action == store.ActionUpdate {
			ids = append(ids, p.ID)
		}
	}
	return ids, nil
}

// Redact takes secret-like text out of a page's saved versions, and lines the
// person names, as PlanRedact describes. Each version keeps its number, author
// and time, and the activity log keeps every line, plus one for the redaction.
// If the current version is redacted, the scrubbed text is saved as a new
// version by "person". Every request to change the page that still waits is
// cancelled (see WaitingEdits), because it keeps a copy of text meant for the
// page. That, and writing the database afresh, happen every time, so running it
// again finishes a redaction that was cut off.
func Redact(st *store.Store, target string, revision int, lines, sources []int) (store.Record, []RedactStep, error) {
	r, steps, err := PlanRedact(st, target, revision, lines, sources)
	if err != nil {
		return r, steps, err
	}
	for _, step := range steps {
		p, err := st.Revision(r.ID, step.Revision)
		if err != nil {
			return r, steps, err
		}
		title, inTitle := Scrub(p.Title, nil)
		content, inContent := Scrub(p.Content, step.Lines)
		tags, inTags := ScrubTags(p.Tags)
		srcs, inSources := ScrubSources(p.Sources, step.Sources)
		if r, err = st.Redact(r.ID, step.Revision, title, content, tags, srcs, inTitle+inContent+inTags+inSources); err != nil &&
			!errors.Is(err, store.ErrNothingToRedact) {
			return r, steps, err
		}
	}
	// Before the database is written afresh, so that it keeps nothing of them.
	if _, err := st.CancelPageEdits(r); err != nil {
		return r, steps, err
	}
	// The database's search index still holds the old words until it is
	// written afresh. Always, also when nothing was left to scrub: an earlier
	// redaction may have stopped just before this step, and no saved version
	// shows that.
	if err := st.Compact(); err != nil {
		return r, steps, err
	}
	return r, steps, nil
}
