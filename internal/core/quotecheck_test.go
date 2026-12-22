package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// quoteProblems are the warnings of a result about quotes that were looked for.
func quoteProblems(r Result) []Warning {
	var out []Warning
	for _, w := range r.Warnings {
		if strings.HasPrefix(w.Code, "quote_") && w.Code != WarningQuoteLost {
			out = append(out, w)
		}
	}
	return out
}

// quoting makes a page, as alice, with one source.
func (s *Service) quoting(t *testing.T, path, from, quote string) Result {
	t.Helper()
	r, err := s.Create("alice", NewPage{Path: path, Title: "T", Content: "x", Sources: []store.Source{{From: from, Quote: quote}}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// missing lists the missing quotes an agent is shown, as "page: quote", and
// checks that the person's command, which reads other things, finds the same.
func missing(t *testing.T, s *Service, dir string) []string {
	t.Helper()
	list := func(r TidyReport, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if r.MissingQuotes == nil || r.MissingQuotesTotal != len(r.MissingQuotes) {
			t.Errorf("total %d of %v", r.MissingQuotesTotal, r.MissingQuotes)
		}
		out := []string{}
		for _, q := range r.MissingQuotes {
			line := q.Page.Path + ": " + q.Source.Quote
			if q.InTrash {
				line += " (trash)"
			}
			out = append(out, line)
		}
		return out
	}
	agent := list(s.Tidy("alice", time.Now()))
	if person := list(PersonTidyOf(s.store.Access, dir, s.Settings(), time.Now())); !slices.Equal(agent, person) {
		t.Errorf("an agent is shown %q, the person %q", agent, person)
	}
	return agent
}

// Which "from" counts as a Fipni page, and what a save and the tidy-up check say
// of its quote (the maintainer's answers, 2026-12-20).
func TestAQuoteIsLookedForOnItsPage(t *testing.T) {
	s, dir, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "backups/times", "The **backup** runs at\n03:00. It costs 100 euros.\n\n- One.\n- Two.\n\nOld. **Replaced 2026-12-19:** [new](/notes)\n")
	s.mustCreate(t, "alice", "notes", "Some words.")
	s.mustCreate(t, "alice", "moving", "It moved.")
	if _, err := s.Move("alice", "moving", 1, "moved/here"); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "alice", "gone", "In the trash.")
	s.mustCreate(t, "alice", "was", "Moved, then trashed.")
	if _, err := s.Move("alice", "was", 1, "is"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"gone", "is"} {
		if _, err := s.Delete("alice", p, 1); err != nil {
			t.Fatal(err)
		}
	}
	const there, notThere, trash, noPage = "", WarningQuoteNotThere, WarningQuoteTrash, WarningQuoteNoPage
	for i, c := range []struct{ from, quote, want, path string }{
		{"/backups/times", "The backup runs at 03:00.", there, ""},
		{"/backups/times", "The backup runs at 04:00.", notThere, "backups/times"},
		{"backups/times", "The backup runs at 03:00.", there, ""},
		{"backups/times", "Made up.", notThere, "backups/times"},
		{" /backups/times#when ", "Made up.", notThere, "backups/times"},
		{"notes", "Some words.", there, ""},
		{"notes", "Other words.", notThere, "notes"},
		{"/backups/times", "- One. - Two.", there, ""},
		{"/backups/times", "It costs 10", notThere, "backups/times"},
		// Words marked as replaced are still there.
		{"/backups/times", "Old.", there, ""},
		// Where the page is now.
		{"/moving", "It moved.", there, ""},
		{"/moving", "It stayed.", notThere, "moving"},
		// In the trash, words that are there do not count.
		{"/gone", "In the trash.", trash, "gone"},
		{"gone", "In the trash.", trash, "gone"},
		{"/was", "Moved, then trashed.", trash, "was"},
		{"/is", "Moved, then trashed.", trash, "is"},
		// Not a page, or never one.
		{"/etc/hosts", "Made up.", noPage, "/etc/hosts"},
		{"/Backups/Times", "Made up.", noPage, "/Backups/Times"},
		{"etc/hosts", "Made up.", there, ""},
		{"a book", "Made up.", there, ""},
		{"https://example.org/backups/times", "Made up.", there, ""},
		{"the owner said so, see /backups/times", "Made up.", there, ""},
		{"/backups/times and /notes", "Made up.", there, ""},
		{"backups/times, line 2", "Made up.", there, ""},
		// What was redacted cannot be found.
		{"/backups/times", "The word is " + Redacted + ".", there, ""},
		{"/etc/hosts", Redacted, there, ""},
		{"/gone", Redacted, there, ""},
		// Nothing to look for.
		{"/nowhere", "", there, ""},
		{"/gone", " \n", there, ""},
	} {
		var want []Warning
		var listed []string
		path := "q-" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		if c.want != "" {
			want = []Warning{{Code: c.want, Value: 1, Path: c.path}}
		}
		if c.want == notThere || c.want == trash {
			listed = []string{path + ": " + quoteLine(c.quote)}
			if c.want == trash {
				listed[0] += " (trash)"
			}
		}
		r := s.quoting(t, path, c.from, c.quote)
		if got := quoteProblems(r); !slices.Equal(got, want) || len(r.Warnings) != len(want) {
			t.Errorf("%q, %q: a save says %+v, want %+v", c.from, c.quote, r.Warnings, want)
		}
		if got := missing(t, s, dir); !slices.Equal(got, append([]string{}, listed...)) {
			t.Errorf("%q, %q: listed %q, want %q", c.from, c.quote, got, listed)
		}
		if _, err := s.Delete("alice", path, 1); err != nil {
			t.Fatal(err)
		}
	}
}

// A made-up quote is saved, warned about and listed, and putting it right clears
// it. Only a save that sends sources warns, about the source that is wrong.
func TestAMadeUpQuote(t *testing.T) {
	s, dir, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "times", "The backup runs at 03:00.")
	good := store.Source{From: "/times", Quote: "runs at 03:00"}
	bad := store.Source{From: "/times", Quote: "runs at 02:00"}
	made, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "one", Sources: []store.Source{good, bad}})
	if err != nil || !slices.Equal(made.Sources, []store.Source{good, bad}) {
		t.Fatalf("not saved: %+v, %v", made.Sources, err)
	}
	want := []Warning{{Code: WarningQuoteNotThere, Value: 2, Path: "times"}}
	if got := quoteProblems(made); !slices.Equal(got, want) {
		t.Errorf("a new page: %+v", got)
	}
	if r, err := s.Update("alice", "p", 1, store.Change{Content: str("two")}); err != nil || len(r.Warnings) != 0 {
		t.Errorf("a save without sources: %+v, %v", r.Warnings, err)
	}
	if r, err := s.Read("alice", "p"); err != nil || len(r.Warnings) != 0 {
		t.Errorf("a read: %+v, %v", r.Warnings, err)
	}
	list := []store.Source{good, bad}
	if r, err := s.Update("alice", "p", 2, store.Change{Sources: &list}); err != nil || !slices.Equal(quoteProblems(r), want) {
		t.Errorf("a save with sources: %+v, %v", r.Warnings, err)
	}
	if got := missing(t, s, dir); !slices.Equal(got, []string{"p: runs at 02:00"}) {
		t.Errorf("listed: %q", got)
	}
	list = []store.Source{good, good}
	if r, err := s.Update("alice", "p", 3, store.Change{Sources: &list}); err != nil || len(r.Warnings) != 0 {
		t.Errorf("put right: %+v, %v", r.Warnings, err)
	}
	if got := missing(t, s, dir); len(got) != 0 {
		t.Errorf("put right, and still listed: %q", got)
	}
	// The page it is from changes: its own save says nothing, the check does.
	if r, err := s.Update("alice", "times", 1, store.Change{Content: str("The backup runs at 05:00.")}); err != nil || len(r.Warnings) != 0 {
		t.Errorf("the page quoted: %+v, %v", r.Warnings, err)
	}
	if got := missing(t, s, dir); len(got) != 2 {
		t.Errorf("no longer there, listed: %q", got)
	}
	// Two pages in one save: each quote is looked for on its own.
	s.mustCreate(t, "alice", "notes", "Some words.")
	two := []store.Source{{From: "/notes", Quote: "Some words."}, {From: "/times", Quote: "Some words."}, {From: "/times", Quote: "runs at 05:00"}}
	if r, err := s.Create("alice", NewPage{Path: "two", Title: "T", Content: "x", Sources: two}); err != nil || !slices.Equal(quoteProblems(r), want) {
		t.Errorf("two pages: %+v, %v", r.Warnings, err)
	}
	if got := missing(t, s, dir); !slices.Contains(got, "two: Some words.") || slices.Contains(got, "two: runs at 05:00") {
		t.Errorf("two pages, listed: %q", got)
	}
	// A page may quote itself: what counts is what was just saved.
	self := []store.Source{{From: "/self", Quote: "It says this."}}
	if r, err := s.Create("alice", NewPage{Path: "self", Title: "T", Content: "It says this.", Sources: self}); err != nil || len(r.Warnings) != 0 {
		t.Errorf("itself: %+v, %v", r.Warnings, err)
	}
}

// What was changed in a page's file outside Fipni does not count: the version
// that Fipni saved last does. A page whose saved copy is damaged says nothing.
func TestAQuoteAndAFileChangedOutside(t *testing.T) {
	s, dir, _ := tidyInstall(t)
	p := s.mustCreate(t, "alice", "times", "The backup runs at 03:00.")
	file := filepath.Join(dir, "pages", "times.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), "03:00", "04:00", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := s.quoting(t, "saved", "/times", "runs at 03:00"); len(r.Warnings) != 0 {
		t.Errorf("as Fipni saved it: %+v", r.Warnings)
	}
	if r := s.quoting(t, "by-hand", "/times", "runs at 04:00"); len(quoteProblems(r)) != 1 {
		t.Errorf("as changed outside: %+v", r.Warnings)
	}
	if got := missing(t, s, dir); !slices.Equal(got, []string{"by-hand: runs at 04:00"}) {
		t.Errorf("listed: %q", got)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if got := missing(t, s, dir); !slices.Equal(got, []string{"by-hand: runs at 04:00"}) {
		t.Errorf("with its file gone, listed: %q", got)
	}
	copies, err := filepath.Glob(filepath.Join(dir, "revisions", p.ID, "1.md"))
	if err != nil || len(copies) != 1 {
		t.Fatal(copies, err)
	}
	if err := os.WriteFile(copies[0], []byte("spoilt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := s.quoting(t, "cannot-tell", "/times", "Made up."); len(r.Warnings) != 0 {
		t.Errorf("a damaged copy: %+v", r.Warnings)
	}
}

// A page that Fipni has no text for, while another that was at its path is in the
// trash: the quote is not said to be from the trash.
func TestAQuoteFromAPageWithNoText(t *testing.T) {
	s, _, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "times", "Older.")
	if _, err := s.Delete("alice", "times", 1); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "alice", "times", "The backup runs at 03:00.")
	in := tidyInput{pages: []store.Page{{Record: store.Record{Path: "p"}, Sources: []store.Source{{From: "/times", Quote: "Made up."}}}},
		movedTo: func(string) string { return "" }, trashed: func(p string) bool { return trashedAt(s.store.Access, p) }}
	if got := missingQuotes(in); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

// The maintainer's answer: dismissed, it comes back only when the quote or its "from"
// changes. No other edit of either page does it, and it is in the log.
func TestDismissAMissingQuote(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	s.mustCreate(t, "alice", "times", "The backup runs at 03:00.")
	s.mustCreate(t, "alice", "other", "Nothing.")
	s.quoting(t, "p", "/times", "Made up.")
	s.quoting(t, "q", "/times", "Made up.")
	report := func() TidyReport {
		t.Helper()
		r, err := s.Tidy("alice", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	code := report().MissingQuotes[0].Code()
	if other := report().MissingQuotes[1].Code(); !strings.HasPrefix(code, "q-") || other == code {
		t.Fatalf("codes %s and %s", code, other)
	}
	got, err := dismissOne(s.store.Access, dir, settings, code, time.Now())
	if err != nil || got.Kind != TidyMissingQuote || got.About != "p" || got.Already || got.Lasting {
		t.Fatalf("dismiss: %+v, %v", got, err)
	}
	hidden := func(why string) {
		t.Helper()
		if got := missing(t, s, dir); !slices.Equal(got, []string{"q: Made up."}) || report().Dismissed != 1 {
			t.Errorf("%s: listed %q, %d dismissed", why, got, report().Dismissed)
		}
	}
	hidden("dismissed")
	if again, err := dismissOne(s.store.Access, dir, settings, code, time.Now()); err != nil || !again.Already {
		t.Errorf("again: %+v, %v", again, err)
	}
	s.edit(t, "p")
	s.edit(t, "times")
	hidden("after an edit of each page")
	checked := []store.Source{{From: "/times", Checked: "2026-12-19", Quote: "Made up."}}
	if _, err := s.Update("alice", "p", 2, store.Change{Sources: &checked}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move("alice", "p", 3, "moved/p"); err != nil {
		t.Fatal(err)
	}
	hidden("checked again, and moved")
	for i, src := range []store.Source{{From: "/times", Quote: "Made up too."}, {From: "/other", Quote: "Made up."}} {
		list := []store.Source{src}
		if _, err := s.Update("alice", "moved/p", 3+i, store.Change{Sources: &list}); err != nil {
			t.Fatal(err)
		}
		if got := missing(t, s, dir); len(got) != 2 || got[0] != "moved/p: "+src.Quote {
			t.Errorf("%+v: listed %q", src, got)
		}
	}
	// As it was again: still dismissed, until the person undismisses it.
	if _, err := s.Update("alice", "moved/p", 5, store.Change{Sources: &checked}); err != nil {
		t.Fatal(err)
	}
	hidden("as it was")
	if back, err := undismissOne(s.store.Access, code); err != nil || back.Kind != TidyMissingQuote {
		t.Errorf("undismiss: %+v, %v", back, err)
	}
	if got := missing(t, s, dir); len(got) != 2 {
		t.Errorf("after undismiss: %q", got)
	}
}

// 50 are listed, by the page that has them, and the total says how many more.
func TestMissingQuotesAreCutAt50(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	s.mustCreate(t, "alice", "times", "x")
	for _, path := range []string{"c", "a", "b"} {
		var list []store.Source
		for i := range 20 {
			list = append(list, store.Source{From: "/times", Quote: "Made up " + string(rune('a'+i))})
		}
		if _, err := s.Create("alice", NewPage{Path: path, Title: "T", Content: "x", Sources: list}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.Tidy("alice", time.Now())
	if err != nil || r.MissingQuotesTotal != 60 || len(r.MissingQuotes) != 50 || r.MissingQuotes[0].Page.Path != "a" ||
		r.MissingQuotes[1].Source.Quote != "Made up b" || r.MissingQuotes[49].Page.Path != "c" {
		t.Errorf("%d of %d, %v", len(r.MissingQuotes), r.MissingQuotesTotal, err)
	}
	if all, err := PersonTidyAll(s.store.Access, dir, settings, time.Now()); err != nil || len(all.MissingQuotes) != 60 {
		t.Errorf("--all: %d, %v", len(all.MissingQuotes), err)
	}
}

// A key that may not read pages is never told whether a quote is on one: it
// could guess at the text that way.
func TestQuotesTellNothingWithoutTheRightToRead(t *testing.T) {
	s, _, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "times", "The backup runs at 03:00.")
	s.quoting(t, "p", "/times", "Made up.")
	if _, err := ParseRights(RightPagesWrite); err == nil {
		t.Error("a key may write pages and not read them")
	}
	invite, _, err := Invite(s.store.Access, store.Person, "blind", time.Hour, false, []string{RightSecretNames})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Join(invite); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Tidy("blind", time.Now()); !errors.Is(err, ErrNoRight) || len(r.MissingQuotes) != 0 || r.MissingQuotesTotal != 0 {
		t.Errorf("the check: %+v, %v", r, err)
	}
	for _, quote := range []string{"runs at 03:00", "runs at 02:00"} {
		list := []store.Source{{From: "/times", Quote: quote}}
		r, err := s.Create("blind", NewPage{Path: "new", Title: "T", Content: "x", Sources: list})
		if !errors.Is(err, ErrNoRight) || len(r.Warnings) != 0 {
			t.Errorf("a new page: %+v, %v", r.Warnings, err)
		}
		r, err = s.Update("blind", "p", 1, store.Change{Sources: &list})
		if !errors.Is(err, ErrNoRight) || len(r.Warnings) != 0 {
			t.Errorf("a change: %+v, %v", r.Warnings, err)
		}
	}
}

// Each warning in words, in both languages.
func TestQuoteWarningsInWords(t *testing.T) {
	for code, want := range map[string][2]string{
		WarningQuoteNotThere: {`Source 2: its quote is not on the page "times".`, `Fuente 2: su cita no está en la página "times".`},
		WarningQuoteTrash:    {`Source 2: the page "times" is in the trash`, `Fuente 2: la página "times" está en la papelera`},
		WarningQuoteNoPage:   {`Source 2: there is no page at "times"`, `Fuente 2: no hay ninguna página en "times"`},
	} {
		for i, lang := range []string{"en", "es"} {
			if got := (Warning{Code: code, Value: 2, Path: "times"}).Message(i18n.New(lang)); !strings.HasPrefix(got, want[i]) {
				t.Errorf("%s, %s: %q", code, lang, got)
			}
		}
	}
}
