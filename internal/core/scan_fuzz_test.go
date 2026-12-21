package core

import (
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// Fuzz tests: Go makes up inputs, starting from the seeds below, and checks
// that what must always hold does. check.sh runs the seeds only, as ordinary
// tests. A longer run is by hand, one at a time:
//
//	go test -run '^$' -fuzz '^FuzzScrub$' -fuzztime 10m ./internal/core/
//
// An input that fails is saved under testdata/fuzz/ and then runs with every
// test. Before committing one, read it: no file in the repository may hold
// anything shaped like a real key or token (see fake).

// fuzzSeeds are the scanner's samples, secret and ordinary, each alone and
// between other lines.
func fuzzSeeds() []string {
	var seeds []string
	for _, text := range secretSamples() {
		seeds = append(seeds, text, "before\n"+text+"\nafter")
	}
	return append(seeds,
		"We keep the password in Fipni's secrets, never in a page.",
		"token: [redacted]",
		// Two on one line: each is replaced in its own place.
		fake("PASSWORD=", "Tr0ub4dor&3", " TOKEN=", "abc123def456"),
		fake("gh", "p_", strings.Repeat("A1", 18), " then ", "gh", "p_", strings.Repeat("B2", 18)),
		"| password | hunter2hunter2 |",
		fake("-----BEGIN ", "RSA PRIVATE KEY-----\nMIIEow\nno end"),
		"",
		"\n\n",
	)
}

// The scanner says where it found something, never more: in the field it was
// given, on a line the text has, as one of its kinds.
func FuzzFindSecrets(f *testing.F) {
	for _, seed := range fuzzSeeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		lines := strings.Count(text, "\n") + 1
		for _, found := range FindSecrets("content", text) {
			if found.Field != "content" || found.Line < 1 || found.Line > lines ||
				!slices.Contains([]string{SecretPrivateKey, SecretToken, SecretPassword}, found.Kind) {
				t.Errorf("%+v in %d line(s)", found, lines)
			}
		}
	})
}

// After a redaction the scanner finds nothing, so the page can be saved
// again; a second redaction finds nothing to take out; nothing is added; text
// with nothing to take out comes back the same. A line the person names goes,
// and when its first line is named, so does a key block, whole.
func FuzzScrub(f *testing.F) {
	for _, seed := range fuzzSeeds() {
		f.Add(seed, 0)
		f.Add(seed, 1)
		f.Add(seed, 2)
	}
	f.Fuzz(func(t *testing.T, text string, named int) {
		for _, lines := range [][]int{nil, {named}} {
			got, parts := Scrub(text, lines)
			if left := FindSecrets("content", got); len(left) != 0 {
				t.Fatalf("named %v: the scanner still finds %+v in %q", lines, left, got)
			}
			if again, more := Scrub(got, nil); more != 0 || again != got {
				t.Fatalf("named %v: a second redaction took out %d more", lines, more)
			}
			if strings.Count(got, "\n") > strings.Count(text, "\n") {
				t.Fatalf("named %v: lines were added: %q", lines, got)
			}
			if parts == 0 && got != text {
				t.Fatalf("named %v: nothing taken out, but the text changed: %q", lines, got)
			}
		}
		// Without a key block over several lines, the lines stay where they
		// were, and the one named is replaced.
		plain, _ := Scrub(text, nil)
		in, out := strings.Split(text, "\n"), strings.Split(plain, "\n")
		if len(in) == len(out) && named >= 1 && named <= len(in) {
			want := Redacted
			if blockEnd(in, named-1) >= 0 {
				want = Redacted + " private key"
			}
			got, _ := Scrub(text, []int{named})
			if line := strings.Split(got, "\n")[named-1]; line != want {
				t.Fatalf("line %d named, now %q", named, line)
			}
		}
	})
}

// The same for a page's source: after a redaction the scanner finds nothing in
// it, neither in the quote as it stands nor put in one line, and a second one
// takes out nothing.
func FuzzScrubSources(f *testing.F) {
	for _, seed := range fuzzSeeds() {
		f.Add(seed, "plain words")
		f.Add("the manual", seed)
		f.Add("the manual", strings.ReplaceAll(seed, " ", "\n"))
	}
	f.Fuzz(func(t *testing.T, from, quote string) {
		in := []store.Source{{From: from, Quote: quote}}
		got, parts := ScrubSources(in, nil)
		if left := secretsInSource(1, got[0]); len(left) != 0 {
			t.Fatalf("the scanner still finds %+v in %q", left, got)
		}
		if again, more := ScrubSources(got, nil); more != 0 || again[0] != got[0] {
			t.Fatalf("a second redaction took out %d more", more)
		}
		if found := len(secretsInSource(1, in[0])) > 0; found != (parts > 0) || parts == 0 && got[0] != in[0] {
			t.Fatalf("%d taken out of %q", parts, in)
		}
	})
}
