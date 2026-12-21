package core

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// lostQuotes lists the sources that the result says lost their quote.
func lostQuotes(r Result) []int {
	var out []int
	for _, w := range r.Warnings {
		if w.Code == WarningQuoteLost {
			out = append(out, w.Value)
		}
	}
	return out
}

// M14 step 4: a quote stays with its source through an edit of the text and an
// undo, and each version keeps its own.
func TestAQuoteStaysWithItsSource(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "backups/times", `The backup runs at "03:00": ñ, #1. Something else.`)
	start := time.Now().Add(-time.Minute)
	given := []store.Source{{From: "/backups/times", Checked: "2026-12-19", Quote: `The backup runs at "03:00": ñ, #1.`}}
	made, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "one", Sources: given})
	if err != nil || !slices.Equal(made.Sources, given) {
		t.Fatalf("made: %+v, %v", made.Sources, err)
	}
	if r, err := s.Update("alice", "p", 1, store.Change{Content: str("two")}); err != nil || !slices.Equal(r.Sources, given) || len(r.Warnings) != 0 {
		t.Errorf("after an edit: %+v, %v, %v", r.Sources, r.Warnings, err)
	}
	other := []store.Source{{From: "/backups/times", Quote: "Something else."}}
	if r, err := s.Update("bob", "p", 2, store.Change{Sources: &other}); err != nil || !slices.Equal(r.Sources, other) || len(r.Warnings) != 0 {
		t.Errorf("another quote: %+v, %v, %v", r.Sources, r.Warnings, err)
	}
	if _, err := s.Undo("bob", start); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.read("p"); !slices.Equal(got.Sources, given) || got.Revision != 4 {
		t.Errorf("after undo: %+v", got.Page)
	}
	if old, _ := s.Revision("alice", made.ID, 3); !slices.Equal(old.Sources, other) {
		t.Errorf("revision 3: %+v", old.Sources)
	}
}

// The maintainer's choice (2026-12-20): a line break in a quote becomes a space.
func TestAQuoteIsSavedInOneLine(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "p", "one")
	for i, c := range []struct{ sent, saved string }{
		{"The backup\nruns at 03:00.", "The backup runs at 03:00."},
		{"The backup  \r\n   runs\n\n\tat 03:00.\n", "The backup runs at 03:00."},
		{"one\u2028two\u2029three\u0085four\vfive\fsix", "one two three four five six"},
		{"  two  spaces  stay  ", "two  spaces  stay"},
		{"a\tb", "a b"},
		{" \n ", ""},
		// The limit counts what is saved.
		{strings.Repeat("é", 250) + "\r\n\r\n" + strings.Repeat("é", 249), strings.Repeat("é", 250) + " " + strings.Repeat("é", 249)},
	} {
		list := []store.Source{{From: "x" + strings.Repeat("y", i), Quote: c.sent}}
		r, err := s.Update("alice", "p", i+1, store.Change{Sources: &list})
		if err != nil || r.Sources[0].Quote != c.saved {
			t.Errorf("%q: saved %+v, %v", c.sent, r.Sources, err)
		}
		if list[0].Quote != c.sent {
			t.Errorf("the caller's own list was changed: %q", list[0].Quote)
		}
	}
	made, err := s.Create("alice", NewPage{Path: "new", Title: "T", Sources: []store.Source{{From: "x", Quote: "one\ntwo"}}})
	if err != nil || made.Sources[0].Quote != "one two" {
		t.Errorf("a new page: %+v, %v", made.Sources, err)
	}
}

func TestQuotesAreChecked(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "p", "one")
	key := "-----BEGIN OPENSSH " + "PRIVATE KEY-----\nbWFkZXVw\n-----END OPENSSH " + "PRIVATE KEY-----"
	word := "pass" + "word"
	for why, c := range map[string]struct {
		quote string
		want  error
	}{
		"too long":            {strings.Repeat("é", 501), ErrInvalid},
		"not text":            {"\xff", ErrInvalid},
		"a control character": {"a\x1b[2Jb", ErrInvalid},
		"a zero":              {"a\x00b", ErrInvalid},
		"a secret":            {"It says " + fakeSecret() + " there.", ErrSecretLike},
		"one on its own line": {"It says\n" + fakeSecret() + "\nthere.", ErrSecretLike},
		"a key":               {key, ErrSecretLike},
		// On two lines neither looks like a secret. In the one line that is
		// saved it would, and an approved change is scanned again.
		"one over two lines": {"The " + word + ":\n" + strings.Repeat("Zq7", 4), ErrSecretLike},
	} {
		list := []store.Source{{From: "fine"}, {From: "fine too", Quote: c.quote}}
		_, err := s.Create("alice", NewPage{Path: "new", Title: "T", Sources: list})
		want(t, err, c.want)
		_, err = s.Update("alice", "p", 1, store.Change{Sources: &list})
		want(t, err, c.want)
		if c.want == ErrSecretLike && (strings.Count(err.Error(), "in the sources, line 2") != 1 || strings.Contains(err.Error(), "Zq7")) {
			t.Errorf("%s: it should say once which source, and never the value: %v", why, err)
		}
		if t.Failed() {
			t.Fatalf("in: %s", why)
		}
	}
	// What shows in the lines only as they were sent: a table row under other text.
	row := []store.Source{{From: "x", Quote: "The list:\n| " + word + " | " + strings.Repeat("Zq7", 4) + " |"}}
	if len(FindSecrets("sources", quoteLine(row[0].Quote))) != 0 {
		t.Fatal("this test needs a secret that does not show in one line")
	}
	_, err := s.Update("alice", "p", 1, store.Change{Sources: &row})
	want(t, err, ErrSecretLike)
	if got, _ := s.read("p"); got.Revision != 1 {
		t.Errorf("p changed: %+v", got.Record)
	}
	most := []store.Source{{From: "x", Quote: strings.Repeat("é", 500)}}
	if _, err := s.Update("alice", "p", 1, store.Change{Sources: &most}); err != nil {
		t.Errorf("at the limit: %v", err)
	}
}

// The maintainer's choice (2026-12-20): a source that comes again without the quote it
// had is saved, and the answer warns.
func TestALostQuoteIsWarnedAbout(t *testing.T) {
	src := func(from, quote string) store.Source { return store.Source{From: from, Quote: quote} }
	for why, c := range map[string]struct {
		before, after []store.Source
		want          []int
	}{
		"dropped":                       {[]store.Source{src("a", ""), src("b", "q")}, []store.Source{src("a", ""), src("b", "")}, []int{2}},
		"both dropped":                  {[]store.Source{src("a", "p"), src("b", "q")}, []store.Source{src("b", ""), src("a", "")}, []int{1, 2}},
		"kept":                          {[]store.Source{src("a", "q")}, []store.Source{src("a", "q")}, nil},
		"changed":                       {[]store.Source{src("a", "q")}, []store.Source{src("a", "r")}, nil},
		"the source is gone":            {[]store.Source{src("a", "q"), src("b", "")}, []store.Source{src("b", "")}, nil},
		"all gone":                      {[]store.Source{src("a", "q")}, []store.Source{}, nil},
		"never had one":                 {[]store.Source{src("a", "")}, []store.Source{src("a", "")}, nil},
		"the same source twice":         {[]store.Source{src("a", "q"), src("a", "")}, []store.Source{src("a", ""), src("a", "q")}, nil},
		"one more without":              {[]store.Source{src("a", "q")}, []store.Source{src("a", "q"), src("a", "")}, nil},
		"one of two dropped":            {[]store.Source{src("a", "p"), src("a", "q")}, []store.Source{src("a", "p"), src("a", "")}, []int{2}},
		"one of two, one never had one": {[]store.Source{src("a", "p"), src("a", "")}, []store.Source{src("a", ""), src("a", "")}, []int{2}},
	} {
		s := newService(t)
		s.joinAll(t, "alice")
		if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Sources: c.before}); err != nil {
			t.Fatal(err)
		}
		r, err := s.Update("alice", "p", 1, store.Change{Sources: &c.after})
		if err != nil || !slices.Equal(r.Sources, c.after) || !slices.Equal(lostQuotes(r), c.want) {
			t.Errorf("%s: saved %+v, warned %v, %v", why, r.Sources, r.Warnings, err)
		}
		// Only the save says it, never a read.
		if r, _ := s.Read("alice", "p"); len(r.Warnings) != 0 {
			t.Errorf("%s: a read warns: %v", why, r.Warnings)
		}
	}
	w := Warning{Code: WarningQuoteLost, Value: 2}
	if got := w.Message(i18n.New("en")); !strings.HasPrefix(got, "Source 2 had a quote and now has none.") {
		t.Errorf("in English: %q", got)
	}
	if got := w.Message(i18n.New("es")); !strings.HasPrefix(got, "La fuente 2 tenía una cita y ahora no tiene ninguna.") {
		t.Errorf("in Spanish: %q", got)
	}
}

// What waits for a person is what will be saved, quote and all, and the agent
// is warned when the approved change is made.
func TestQuotesThroughApproval(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalAllChanges })
	s.joinAll(t, "alice")
	sent := []store.Source{{From: "a book", Quote: "one\ntwo"}}
	saved := []store.Source{{From: "a book", Quote: "one two"}}
	_, err := s.Create("alice", NewPage{Path: "p", Title: "T", Sources: sent})
	request := waiting(t, err)
	if what, _ := DecodeRequested(request); what.Sources == nil || !slices.Equal(*what.Sources, saved) {
		t.Errorf("a new page, stored: %+v", what.Sources)
	}
	s.decide(t, request.ID, true)
	if r, err := s.ApplyApproval("alice", request.ID); err != nil || !slices.Equal(r.Sources, saved) {
		t.Fatalf("made: %+v, %v", r.Sources, err)
	}
	sent = []store.Source{{From: "a book", Quote: "three\nfour"}}
	_, err = s.Update("alice", "p", 1, store.Change{Sources: &sent})
	if what, _ := DecodeRequested(waiting(t, err)); what.Sources == nil || (*what.Sources)[0].Quote != "three four" {
		t.Errorf("a change, stored: %+v", what.Sources)
	}
	bare := []store.Source{{From: "a book"}}
	_, err = s.Update("alice", "p", 1, store.Change{Sources: &bare})
	request = waiting(t, err)
	s.decide(t, request.ID, true)
	if r, err := s.ApplyApproval("alice", request.ID); err != nil || !slices.Equal(lostQuotes(r), []int{1}) {
		t.Errorf("applied: %v, %v", r.Warnings, err)
	}
}

// A redaction reaches quotes as it does the rest of a source. Made-up values.
func TestRedactReachesQuotes(t *testing.T) {
	st, _, _ := redactFixture(t)
	if _, err := st.Create("notes/src", "Src", "facts", nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	// Written straight to the store, as an older Fipni without this pattern would.
	list := []store.Source{{From: "the manual", Checked: "2026-12-01", Quote: "It says " + fakeSecret() + " there."},
		{From: "the madeupmeeting", Quote: "words of the madeupmeeting"},
		{From: "a file", Quote: "-----BEGIN OPENSSH " + "PRIVATE KEY----- bWFkZXVw -----END OPENSSH " + "PRIVATE KEY-----"},
		{From: "no quote"}}
	page, err := st.Update("notes/src", 1, store.Change{Sources: &list})
	if err != nil {
		t.Fatal(err)
	}
	_, steps, err := PlanRedact(st, "notes/src", 0, nil, nil)
	if err != nil || len(steps) != 1 || len(steps[0].Findings) != 2 || steps[0].Findings[0].Line != 1 || steps[0].Findings[1].Line != 3 {
		t.Fatalf("the plan: %+v %v", steps, err)
	}
	if _, _, err := Redact(st, "notes/src", 2, nil, []int{2, 4}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{2, 3} {
		v, err := st.Revision(page.ID, n)
		if err != nil {
			t.Fatal(err)
		}
		want := []store.Source{{From: "the manual", Checked: "2026-12-01", Quote: "It says pass" + "word=" + Redacted + " there."},
			{From: Redacted, Quote: Redacted}, {From: "a file", Quote: Redacted + " private key"}, {From: Redacted}}
		if !slices.Equal(v.Sources, want) {
			t.Errorf("version %d: %+v", n, v.Sources)
		}
	}
	if _, steps, _ := PlanRedact(st, "notes/src", 0, nil, nil); len(steps) != 0 {
		t.Errorf("something is left: %+v", steps)
	}
}
