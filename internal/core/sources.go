package core

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/store"
)

// Limits on a page's sources.
const (
	MaxSources      = 20
	maxSourceRunes  = 300
	maxQuoteRunes   = 500
	sourceDateShape = "2006-01-02"
)

// checkSources checks the sources sent for a page: at most MaxSources, each
// one line of up to 300 characters saying where from, and, if given, the day
// it was checked as 2026-12-01 and a quote of up to 500 characters, counted as
// it will be saved.
func checkSources(list []store.Source) error {
	if len(list) > MaxSources {
		return invalid("err_sources_count", MaxSources)
	}
	for i, src := range list {
		n := i + 1
		if strings.TrimSpace(src.From) == "" {
			return invalid("err_source_where", n)
		}
		if !utf8.ValidString(src.From) || utf8.RuneCountInString(src.From) > maxSourceRunes {
			return invalid("err_source_size", n, maxSourceRunes)
		}
		if strings.ContainsFunc(src.From, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
			return invalid("err_source_line", n)
		}
		if src.Checked != "" {
			if _, err := time.Parse(sourceDateShape, src.Checked); err != nil {
				return invalid("err_source_checked", n)
			}
		}
		quote := quoteLine(src.Quote)
		if !utf8.ValidString(quote) || utf8.RuneCountInString(quote) > maxQuoteRunes || strings.ContainsFunc(quote, unicode.IsControl) {
			return invalid("err_source_quote", n, maxQuoteRunes)
		}
	}
	return nil
}

// quoteBreak is a line break or a tab, with the spaces around it.
var quoteBreak = regexp.MustCompile(` *[\t\n\v\f\r\x{85}\x{2028}\x{2029}][ \t\n\v\f\r\x{85}\x{2028}\x{2029}]*`)

// quoteLine is a quote as Fipni saves it: one line, with a space where the text
// it was copied from went on to the next line.
func quoteLine(quote string) string {
	return strings.TrimSpace(quoteBreak.ReplaceAllString(quote, " "))
}

// quotesInOneLine returns the sources as they are saved. Only after scanSources:
// a secret written over several lines is found in the lines as they were sent.
// The caller's own list is left as it is.
func quotesInOneLine(list []store.Source) []store.Source {
	out := slices.Clone(list)
	for i := range out {
		out[i].Quote = quoteLine(out[i].Quote)
	}
	return out
}

// quotesLost warns about each source that was sent again without the quote it
// had. A source that is gone altogether is no accident, and gives no warning.
func quotesLost(before, after []store.Source) []Warning {
	lost := map[string]int{} // where from: how many quotes fewer than before
	bare := map[string]int{} // where from: how many had no quote before either
	for _, src := range before {
		if src.Quote == "" {
			bare[src.From]++
		} else {
			lost[src.From]++
		}
	}
	for _, src := range after {
		if src.Quote != "" {
			lost[src.From]--
		}
	}
	var out []Warning
	for i, src := range after {
		switch {
		case src.Quote != "":
		case bare[src.From] > 0:
			bare[src.From]--
		case lost[src.From] > 0:
			lost[src.From]--
			out = append(out, Warning{Code: WarningQuoteLost, Value: i + 1})
		}
	}
	return out
}

// secretsInSource lists what looks like a secret in the nth source of a page.
// Each source is one line of the list, so the line said is its number. A quote
// is looked at as it was sent and as it is saved: putting its lines together can
// bring a name and its value together too.
func secretsInSource(n int, src store.Source) []Finding {
	var out []Finding
	for _, text := range []string{src.From, src.Quote, quoteLine(src.Quote)} {
		for _, f := range FindSecrets("sources", text) {
			f.Line = n
			if !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// scanSources refuses sources that look like they hold a secret, as page text
// is refused.
func scanSources(list []store.Source) error {
	var found []Finding
	for i, src := range list {
		found = append(found, secretsInSource(i+1, src)...)
	}
	if len(found) > 0 {
		return &SecretFound{found}
	}
	return nil
}

// secretsInTags lists the tags of a page that look like they hold a secret. The
// line said is the tag's place in the list.
func secretsInTags(tags []string) []Finding {
	var found []Finding
	for i, tag := range tags {
		for _, f := range FindSecrets("tags", tag) {
			f.Line = i + 1
			found = append(found, f)
		}
	}
	return found
}

// scanTags refuses a tag that looks like it holds a secret. Every tag a save
// sends is checked, the ones the page already has too, each as it was sent, and
// every tag of a page on its way out of the trash: tags show in every list and
// search.
func scanTags(tags []string) error {
	if found := secretsInTags(tags); len(found) > 0 {
		return &SecretFound{found}
	}
	return nil
}
