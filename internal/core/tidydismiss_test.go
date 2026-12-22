package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// tidyInstall opens a store in a folder the test knows: the person's
// commands read the folder themselves. Approvals and the brake are off: these
// tests are about the tidy-up check.
func tidyInstall(t *testing.T, change ...func(*config.Config)) (*Service, string, config.Config) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	settings := config.Default()
	settings.ApprovalFor = config.ApprovalNothing
	settings.BrakeWindow = "off"
	for _, c := range change {
		c(&settings)
	}
	s := New(st, settings)
	s.joinAll(t, "alice", "bob")
	return s, dir, settings
}

// dismissOne and undismissOne are DismissTidy and UndismissTidy with one code.
func dismissOne(a *store.Access, dir string, settings config.Config, code string, now time.Time) (TidyDismissed, error) {
	got, err := DismissTidy(a, dir, settings, []string{code}, now)
	if err != nil {
		return TidyDismissed{}, err
	}
	return got[0], nil
}

func undismissOne(a *store.Access, code string) (store.TidyDismissal, error) {
	got, err := UndismissTidy(a, []string{code})
	if err != nil {
		return store.TidyDismissal{}, err
	}
	return got[0], nil
}

// tidyCodes are the codes of every warning a report lists.
func tidyCodes(r TidyReport) []string {
	var out []string
	for _, o := range r.Orphans {
		out = append(out, OrphanCode(o))
	}
	for _, n := range r.NearCopies {
		out = append(out, n.Code())
	}
	for _, t := range r.StaleTodos {
		out = append(out, t.Code())
	}
	for _, o := range r.OldSources {
		out = append(out, o.Code())
	}
	for _, f := range r.FactsTwice {
		out = append(out, f.Code())
	}
	for _, b := range r.Boilerplate {
		out = append(out, b.Code())
	}
	return out
}

func tidyTotal(r TidyReport) int {
	return r.OrphansTotal + r.NearCopiesTotal + r.StaleTodosTotal + r.OldSourcesTotal + r.FactsTwiceTotal + r.BoilerplateTotal
}

// edit adds a line to a page, as alice, at the version it is at now.
func (s *Service) edit(t *testing.T, path string) {
	t.Helper()
	p, err := s.store.Get(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", path, p.Revision, store.Change{Content: str(p.Content + "\nOne more line, added later.")}); err != nil {
		t.Fatal(err)
	}
}

// reword changes one thing a page says, as alice, at the version it is at now.
func (s *Service) reword(t *testing.T, path, old, new string) {
	t.Helper()
	p, err := s.store.Get(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Content, old) {
		t.Fatalf("%s does not say %q", path, old)
	}
	if _, err := s.Update("alice", path, p.Revision, store.Change{Content: str(strings.Replace(p.Content, old, new, 1))}); err != nil {
		t.Fatal(err)
	}
}

// Codes are a letter for the kind and 8 hex digits, the same from one check
// to the next, different for each kind about the same page, and the same for
// a pair whichever page is A. They are made from IDs, never paths. Since
// M13, a fact written twice is made from its pages' IDs and its words, and a
// line of boilerplate from its words alone.
func TestTidyCodes(t *testing.T) {
	a := store.Record{ID: "id-1", Path: "x", Hash: "h1"}
	b := store.Record{ID: "id-2", Path: "y", Hash: "h2"}
	src := store.Source{From: "the manual"}
	codes := []string{OrphanCode(a), NearCopy{A: a, B: b}.Code(), StaleTodo{Todo: store.Todo{ID: 7}}.Code(),
		OldSource{Page: a, Source: src}.Code(), FactTwice{Pages: []store.Record{a, b}, key: "k"}.Code(),
		Boilerplate{Pages: []store.Record{a, b}, key: "k"}.Code(),
		MissingQuote{Page: a, Source: store.Source{From: "the manual", Quote: "words"}}.Code()}
	shape := regexp.MustCompile(`^[ontsfbq]-[0-9a-f]{8}$`)
	for i, code := range codes {
		if !shape.MatchString(code) || code[:1] != "ontsfbq"[i:i+1] {
			t.Errorf("code %d is %q", i, code)
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(codes)))) != 7 {
		t.Errorf("two kinds share a code: %v", codes)
	}
	if (NearCopy{A: b, B: a}).Code() != codes[1] || (FactTwice{Pages: []store.Record{b, a}, key: "k"}).Code() != codes[4] {
		t.Error("a pair's code depends on which page comes first")
	}
	if (FactTwice{Pages: []store.Record{a, b}, key: "other"}).Code() == codes[4] ||
		(Boilerplate{Pages: []store.Record{a, b}, key: "other"}).Code() == codes[5] {
		t.Error("two facts or lines on the same pages share a code")
	}
	moreOrFewer := store.Record{ID: "id-3", Path: "z", Hash: "h3"}
	if (Boilerplate{Pages: []store.Record{b, moreOrFewer}, key: "k"}).Code() != codes[5] ||
		(Boilerplate{Pages: []store.Record{a}, key: "k"}).mark().Fingerprints != "" {
		t.Error("a line of boilerplate's code or fingerprints change with its pages")
	}
	moved := a
	moved.Path, moved.Hash = "elsewhere", "h3"
	if OrphanCode(moved) != codes[0] || (OldSource{Page: moved, Source: src}).Code() != codes[3] {
		t.Error("a code changes with the page's path or text")
	}
	if (OldSource{Page: a, Source: store.Source{From: "another"}}).Code() == codes[3] ||
		(StaleTodo{Todo: store.Todo{ID: 8}}).Code() == codes[2] || OrphanCode(b) == codes[0] {
		t.Error("two different warnings of one kind share a code")
	}
	// The fingerprints: both pages of a pair, in ID order; a to-do's version.
	if m := (NearCopy{A: b, B: a}).mark(); m.Fingerprints != "h1 h2" || m.About != "y x" {
		t.Errorf("pair mark %+v", m)
	}
	if m := (StaleTodo{Todo: store.Todo{ID: 7, Version: 3}}).mark(); m.Fingerprints != "version 3" || m.About != "#7" {
		t.Errorf("to-do mark %+v", m)
	}
	// An old source: the rest of the source, never the page's own, which is only
	// for dismissals made before.
	if m := (OldSource{Page: a, Source: store.Source{From: "the manual", Checked: "2020-01-01"}}).mark(); m.Code != codes[3] ||
		m.Fingerprints != "2020-01-01" || m.Older != "h1" || m.About != "x" {
		t.Errorf("old source's mark %+v", m)
	}
	// A fact: none in one wording, who says what in several, never the pages'
	// own; those, in ID order, are only for dismissals made before. Its pages
	// are in path order.
	c := store.Record{ID: "id-0", Path: "w", Hash: "h0"}
	if m := (FactTwice{Pages: []store.Record{c, a, b}, key: "k"}).mark(); m.Fingerprints != "" || m.Older != "h0 h1 h2" || m.About != "w x y" {
		t.Errorf("fact mark %+v", m)
	}
	if m := (FactTwice{Pages: []store.Record{c, a, b}, key: "k", said: "said x"}).mark(); m.Fingerprints != "said x" || m.Older != "h0 h1 h2" {
		t.Errorf("fact in several wordings: mark %+v", m)
	}
}

// One warning of each kind: dismissed, it leaves the person's report and the
// agents' (which count it), and it comes back when what it is about changes.
// Not an orphan page since M13 (finding 9): it stays dismissed when its page
// changes (TestOrphanDismissalOutlivesAnEdit). A fact written twice comes back
// only when the fact changes (tidy_factdismiss_test.go has the rest), and an old
// source only when the source does (tidy_sourcedismiss_test.go).
func TestTidyDismissHidesUntilItChanges(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	old := []store.Source{{From: "the manual", Checked: "2020-01-01"}}
	if _, err := s.Create("alice", NewPage{Path: "lonely", Title: "T", Content: "Nothing links here.", Sources: old}); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "alice", "a", tidyBase)
	s.mustCreate(t, "alice", "b", tidyNearLineAdded())
	s.mustCreate(t, "alice", "c", tidyFactHost)
	s.mustCreate(t, "alice", "d", fmt.Sprintf(tidyChecklist, tidyFact))
	s.mustCreate(t, "alice", "hub", "[a](/a) [b](/b) [c](/c) [d](/d)")
	todo, err := s.AddTodo("alice", NewTodo{Title: "old"})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(40 * 24 * time.Hour)
	person := func() TidyReport {
		t.Helper()
		r, err := PersonTidyOf(s.store.Access, dir, settings, at)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := person()
	if paths(r.Orphans) == nil || len(r.NearCopies) != 1 || len(r.StaleTodos) != 1 || len(r.OldSources) != 1 || len(r.FactsTwice) != 1 {
		t.Fatalf("not one of each kind: %+v", r)
	}
	all := tidyTotal(r)
	// Which page of each comes second by ID: changing only it must bring a
	// near copy back, and the fact's words only on the first a fact.
	near, fact := r.NearCopies[0], r.FactsTwice[0]
	second := map[bool]string{true: near.A.Path, false: near.B.Path}[near.A.ID > near.B.ID]
	first := map[bool]string{true: fact.Pages[0].Path, false: fact.Pages[1].Path}[fact.Pages[0].ID < fact.Pages[1].ID]
	for _, c := range []struct {
		kind, code string
		change     func()
	}{
		{TidyNearCopy, near.Code(), func() { s.edit(t, second) }},
		{TidyStaleTodo, r.StaleTodos[0].Code(), func() {
			// Taken now: still stale 40 days on, but at a new version.
			if _, err := s.UpdateTodo("bob", todo.ID, "take", ""); err != nil {
				t.Fatal(err)
			}
		}},
		{TidyOldSource, r.OldSources[0].Code(), func() {
			s.setSources(t, "lonely", store.Source{From: "the manual", Checked: "2020-01-02"})
		}},
		{TidyFactTwice, fact.Code(), func() { s.reword(t, first, "fourteen", "twenty") }},
	} {
		got, err := dismissOne(s.store.Access, dir, settings, c.code, at)
		if err != nil || got.Code != c.code || got.Kind != c.kind || got.Already {
			t.Fatalf("%s: dismiss %+v, %v", c.kind, got, err)
		}
		r := person()
		agents, err := s.Tidy("alice", at)
		if err != nil {
			t.Fatal(err)
		}
		for who, r := range map[string]TidyReport{"person": r, "agents": agents} {
			if slices.Contains(tidyCodes(r), c.code) || r.Dismissed != 1 || tidyTotal(r) != all-1 {
				t.Errorf("%s, %s: still listed %v, dismissed %d, total %d of %d", c.kind, who,
					slices.Contains(tidyCodes(r), c.code), r.Dismissed, tidyTotal(r), all)
			}
		}
		c.change()
		r = person()
		if !slices.Contains(tidyCodes(r), c.code) || r.Dismissed != 0 {
			t.Errorf("%s: not back after a change: dismissed %d", c.kind, r.Dismissed)
		}
		all = tidyTotal(r)
	}
}

// Dismissed warnings are taken out before each list is cut at 50: the list
// stays full, the total counts only what is shown, and a warning past the
// first 50 can be dismissed too.
func TestTidyDismissBeforeTheCut(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	for i := range maxTidy + 2 {
		s.mustCreate(t, "alice", fmt.Sprintf("many-%02d", i), fmt.Sprintf("Page number %d.", i))
		if _, err := s.AddTodo("alice", NewTodo{Title: fmt.Sprintf("todo %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().Add(40 * 24 * time.Hour)
	r, err := PersonTidyOf(s.store.Access, dir, settings, at)
	if err != nil || r.OrphansTotal != maxTidy+2 || r.StaleTodosTotal != maxTidy+2 {
		t.Fatalf("%d orphans, %d to-dos, %v", r.OrphansTotal, r.StaleTodosTotal, err)
	}
	last, _ := s.store.Get(fmt.Sprintf("many-%02d", maxTidy+1))
	for _, code := range []string{OrphanCode(r.Orphans[0]), OrphanCode(last.Record), r.StaleTodos[0].Code()} {
		if _, err := dismissOne(s.store.Access, dir, settings, code, at); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
	}
	r, _ = PersonTidyOf(s.store.Access, dir, settings, at)
	if len(r.Orphans) != maxTidy || r.OrphansTotal != maxTidy || r.Dismissed != 3 ||
		slices.Contains(paths(r.Orphans), "many-00") || slices.Contains(paths(r.Orphans), last.Path) {
		t.Errorf("orphans %d of %d, dismissed %d, first %v", len(r.Orphans), r.OrphansTotal, r.Dismissed, paths(r.Orphans[:1]))
	}
	if len(r.StaleTodos) != maxTidy || r.StaleTodosTotal != maxTidy+1 || r.StaleTodos[0].Title != "todo 1" {
		t.Errorf("to-dos %d of %d, first %q", len(r.StaleTodos), r.StaleTodosTotal, r.StaleTodos[0].Title)
	}
}

// Dismissing a code no warning has is refused, with nothing saved; a code is
// read without regard to capitals or spaces; dismissing twice saves once;
// undismissing shows the warning again. Each change is one log line, as
// "person", and no page or to-do changes.
func TestTidyDismissAndUndismiss(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	s.mustCreate(t, "alice", "lonely", "Nothing links here.")
	if _, err := s.AddTodo("alice", NewTodo{Title: "kept as it is"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r, _ := PersonTidyOf(s.store.Access, dir, settings, now)
	code := OrphanCode(r.Orphans[0])
	snapshot := func() string {
		pages, _ := s.store.Texts()
		todos, _, _ := s.store.Todos(store.TodoQuery{})
		return fmt.Sprint(pages, todos)
	}
	logged := func() []string {
		var out []string
		entries, _ := s.store.Activity(store.Person, 100)
		for _, e := range entries {
			if strings.HasPrefix(e.Action, "tidy_") {
				out = append(out, e.Action+" "+e.Path+" "+e.Detail)
			}
		}
		slices.Reverse(out)
		return out
	}
	before := snapshot()

	for _, bad := range []string{"o-00000000", "", "lonely", code + "0"} {
		_, err := dismissOne(s.store.Access, dir, settings, bad, now)
		if !errors.Is(err, ErrNoTidyCode) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	_, err := dismissOne(s.store.Access, dir, settings, "o-00000000", now)
	if got := i18n.New(i18n.Spanish).Error(err); !strings.Contains(got, `"o-00000000"`) || got == err.Error() {
		t.Errorf("the refusal in Spanish: %q", got)
	}
	if d, _ := s.store.TidyDismissals(); len(d) != 0 || len(logged()) != 0 {
		t.Fatalf("a refused dismissal saved %v, logged %v", d, logged())
	}

	got, err := dismissOne(s.store.Access, dir, settings, "  "+strings.ToUpper(code)+" ", now)
	if err != nil || got.Code != code || got.Already || got.About != "lonely" {
		t.Fatalf("dismiss: %+v, %v", got, err)
	}
	if got, err := dismissOne(s.store.Access, dir, settings, code, now); err != nil || !got.Already {
		t.Errorf("again: %+v, %v", got, err)
	}
	if r, _ := PersonTidyOf(s.store.Access, dir, settings, now); r.OrphansTotal != 0 || r.Dismissed != 1 {
		t.Errorf("after dismissing: %d orphans, %d dismissed", r.OrphansTotal, r.Dismissed)
	}

	_, err = undismissOne(s.store.Access, "o-00000000")
	if !errors.Is(err, store.ErrNotDismissed) || !strings.Contains(err.Error(), `"o-00000000"`) {
		t.Errorf("undismissing what is not dismissed: %v", err)
	}
	back, err := undismissOne(s.store.Access, strings.ToUpper(code))
	if err != nil || back.Code != code || back.Kind != TidyOrphan || back.About != "lonely" {
		t.Fatalf("undismiss: %+v, %v", back, err)
	}
	if r, _ := PersonTidyOf(s.store.Access, dir, settings, now); r.OrphansTotal != 1 || r.Dismissed != 0 {
		t.Errorf("after undismissing: %d orphans, %d dismissed", r.OrphansTotal, r.Dismissed)
	}
	if _, err := undismissOne(s.store.Access, code); !errors.Is(err, store.ErrNotDismissed) {
		t.Errorf("undismissing twice: %v", err)
	}

	want := []string{"tidy_dismiss " + code + " orphan lonely", "tidy_undismiss " + code + " orphan lonely"}
	if got := logged(); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
	if after := snapshot(); after != before {
		t.Errorf("dismissing changed a page or to-do:\n%s\n%s", before, after)
	}
}

// Several codes at once (M14 step 8a): every one is looked up before anything
// is saved, so one wrong code changes nothing, and the refusal names all the
// wrong ones and no good one. A code given twice counts once, one dismissed
// already is not wrong, and each change has its own log line. Undismissing
// works the same way.
func TestTidyDismissSeveral(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	for _, p := range []string{"one", "two", "three"} {
		s.mustCreate(t, "alice", p, "Nothing links to page "+p+".")
	}
	now := time.Now()
	code := func(path string) string {
		p, err := s.store.Get(path)
		if err != nil {
			t.Fatal(err)
		}
		return OrphanCode(p.Record)
	}
	one, two, three := code("one"), code("two"), code("three")
	// state is the codes dismissed now, and the log's lines so far.
	state := func() (dismissed []string, logged []string) {
		d, err := s.store.TidyDismissals()
		if err != nil {
			t.Fatal(err)
		}
		for c := range d {
			dismissed = append(dismissed, c)
		}
		slices.Sort(dismissed)
		entries, _ := s.store.Activity(store.Person, 100)
		for _, e := range entries {
			if strings.HasPrefix(e.Action, "tidy_") {
				logged = append(logged, e.Action+" "+e.Path)
			}
		}
		slices.Reverse(logged)
		return dismissed, logged
	}
	want := func(when string, dismissed, logged []string) {
		t.Helper()
		slices.Sort(dismissed)
		if d, l := state(); !slices.Equal(d, dismissed) || !slices.Equal(l, logged) {
			t.Errorf("%s: dismissed %v, log %v\nwant %v, %v", when, d, l, dismissed, logged)
		}
	}
	refused := func(when string, err, why error) {
		t.Helper()
		if !errors.Is(err, why) || !strings.HasSuffix(err.Error(), `: "o-00000000", "nonsense". Nothing was changed.`) {
			t.Errorf("%s: %v", when, err)
		}
	}

	got, err := DismissTidy(s.store.Access, dir, settings, []string{one, "o-00000000", two, "NONSENSE", "nonsense"}, now)
	refused("dismiss", err, ErrNoTidyCode)
	if got != nil {
		t.Errorf("a refused dismissal says it did %+v", got)
	}
	want("after a refused dismissal", nil, nil)

	got, err = DismissTidy(s.store.Access, dir, settings, []string{two, " " + strings.ToUpper(one), two}, now)
	if err != nil || len(got) != 2 || got[0].Code != two || got[1].Code != one || got[0].About != "two" || got[0].Already || got[1].Already {
		t.Fatalf("dismiss: %+v, %v", got, err)
	}
	log := []string{"tidy_dismiss " + two, "tidy_dismiss " + one}
	want("after dismissing two", []string{one, two}, log)

	got, err = DismissTidy(s.store.Access, dir, settings, []string{one, three}, now)
	if err != nil || len(got) != 2 || !got[0].Already || got[1].Already {
		t.Fatalf("one of them dismissed already: %+v, %v", got, err)
	}
	log = append(log, "tidy_dismiss "+three)
	want("after one dismissed already", []string{one, two, three}, log)

	back, err := UndismissTidy(s.store.Access, []string{one, "o-00000000", "nonsense", two})
	refused("undismiss", err, store.ErrNotDismissed)
	if back != nil {
		t.Errorf("a refused undismiss says it did %+v", back)
	}
	want("after a refused undismiss", []string{one, two, three}, log)

	back, err = UndismissTidy(s.store.Access, []string{three, strings.ToUpper(one), three})
	if err != nil || len(back) != 2 || back[0].Code != three || back[1].Code != one || back[0].About != "three" {
		t.Fatalf("undismiss: %+v, %v", back, err)
	}
	want("after undismissing two", []string{two}, append(log, "tidy_undismiss "+three, "tidy_undismiss "+one))
}

// "fipni tidy" reads the database and Fipni's saved copies, not the store, so
// it works while the server runs; on the same pages it gives exactly the
// server's report, with the AI helper on or off, and dismissals and old
// paths as the server sees them.
func TestPersonTidyIsTheServersCheck(t *testing.T) {
	for _, helper := range []bool{false, true} {
		s, dir, settings := tidyInstall(t, func(c *config.Config) {
			c.TodoStaleDays, c.SourceMaxAgeDays = 5, 100
			if helper {
				c.AIURL, c.AIModel = "http://127.0.0.1:9", "fake-embed" // never called
			}
		})
		if helper {
			s.UseAI(ai.New(settings))
		}
		old := []store.Source{{From: "the manual", Checked: "2020-01-01"}, {From: "fresh", Checked: time.Now().Format("2006-01-02")}}
		if _, err := s.Create("alice", NewPage{Path: "lonely", Title: "T", Content: "Nothing links here.", Sources: old}); err != nil {
			t.Fatal(err)
		}
		for i, p := range []struct{ path, content string }{{"a", tidyBase}, {"b", tidyNearLineAdded()},
			{"c", tidyOtherWords + "\n\n" + tidyFact}, {"d", fmt.Sprintf(tidyChecklist, tidyFact)}, {"moved", "x"}} {
			r := s.mustCreate(t, "alice", p.path, p.content)
			if helper && i < 4 {
				numbers := []float32{1, float32(i % 2)}
				if err := s.store.SaveAIVector(store.AIVector{PageID: r.ID, Hash: r.Hash, Model: s.ai.Load().Model(),
					Numbers: numbers, Characters: 1, Chunks: []store.AIChunk{{HeadingAt: -1, Numbers: numbers}}}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := s.Move("alice", "moved", 1, "now/here"); err != nil {
			t.Fatal(err)
		}
		// Only this page links to the moved one, by its old path (a link made
		// before the move would have been fixed to the new one).
		s.mustCreate(t, "alice", "f", "[old path](/moved)")
		if _, err := s.AddTodo("alice", NewTodo{Title: "old"}); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(10 * 24 * time.Hour)
		r, _ := PersonTidyOf(s.store.Access, dir, settings, at)
		if _, err := dismissOne(s.store.Access, dir, settings, OrphanCode(r.Orphans[0]), at); err != nil {
			t.Fatal(err)
		}

		server, err := s.PersonTidy(at)
		if err != nil {
			t.Fatal(err)
		}
		person, err := PersonTidyOf(s.store.Access, dir, settings, at)
		if err != nil {
			t.Fatal(err)
		}
		if server.NearCopiesTotal == 0 || server.FactsTwiceTotal == 0 || server.StaleTodosTotal != 1 ||
			server.OldSourcesTotal != 1 || server.Dismissed != 1 || server.Meaning != helper {
			t.Errorf("helper %v: not every kind to compare: %+v", helper, server)
		}
		if slices.Contains(paths(server.Orphans), "now/here") {
			t.Errorf("a page linked by its old path is an orphan")
		}
		if !reflect.DeepEqual(server, person) {
			t.Errorf("helper %v: the server's report\n%+v\nfipni tidy's\n%+v", helper, server, person)
		}
	}
}

// Text that somebody put into page files outside Fipni is not checked before the
// person accepts it: no agent and no health page shows it, and every warning the
// health page lists is one that its Dismiss finds. Once accepted, it counts.
func TestTextFromOutsideCountsOnceAccepted(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	s.mustCreate(t, "alice", "garden/pump", "The pump in the shed starts at seven and runs for twenty minutes.")
	s.mustCreate(t, "alice", "garden/roses", "Cut the roses back in late winter, just above a bud that looks outward.")
	const outside = "Nobody has accepted this made-up line about the spare key under the blue pot."
	for _, name := range []string{"pump", "roses"} {
		file := filepath.Join(dir, "pages", "garden", name+".md")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append(data, "\n\n"+outside+"\n"...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now()
	check := func(facts int) TidyReport {
		t.Helper()
		agent, err := s.Tidy("bob", at)
		if err != nil {
			t.Fatal(err)
		}
		health, err := s.PersonTidy(at)
		if err != nil {
			t.Fatal(err)
		}
		person, err := PersonTidyOf(s.store.Access, dir, settings, at)
		if err != nil {
			t.Fatal(err)
		}
		if agent.FactsTwiceTotal != facts || health.FactsTwiceTotal != facts {
			t.Errorf("facts written twice: an agent sees %+v, the health page %+v, want %d", agent.FactsTwice, health.FactsTwice, facts)
		}
		if !reflect.DeepEqual(health, person) {
			t.Errorf("the health page's report\n%+v\nfipni tidy's\n%+v", health, person)
		}
		return health
	}
	check(0)

	for _, path := range []string{"garden/pump", "garden/roses"} {
		if _, _, err := s.store.Accept(path); err != nil {
			t.Fatal(err)
		}
	}
	r := check(1)
	if t.Failed() {
		return
	}
	fact := r.FactsTwice[0]
	if err := s.PersonDismissTidy(fact.Code(), fact.Kind(), fact.About(), at); err != nil {
		t.Errorf("dismissing what the health page lists: %v", err)
	}
	check(0)
}

// The check, the server's and "fipni tidy" alike, reads Fipni's saved copy of
// each page's current version. A page whose copy is missing, or is no longer what
// the database says was saved, is left out ("fipni check" reports it), and the
// check runs for the others.
func TestTidyLeavesOutPagesItCannotRead(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	s.mustCreate(t, "alice", "good", "Alone.")
	changed := s.mustCreate(t, "alice", "changed", "Alone.")
	missing := s.mustCreate(t, "alice", "missing", "Alone.")
	spoilt := s.mustCreate(t, "alice", "spoilt", "Alone.")
	copyOf := func(id string) string { return filepath.Join(dir, "revisions", id, "1.md") }
	data, err := os.ReadFile(copyOf(changed.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyOf(changed.ID), []byte(strings.Replace(string(data), "Alone.", "Edited by hand.", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(copyOf(missing.ID)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyOf(spoilt.ID), []byte("no page at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := PersonTidyOf(s.store.Access, dir, settings, time.Now())
	if err != nil {
		t.Fatalf("one spoilt copy stops the check: %v", err)
	}
	if got := paths(r.Orphans); !slices.Equal(got, []string{"good"}) {
		t.Errorf("orphans %v", got)
	}
	server, err := s.PersonTidy(time.Now())
	if err != nil {
		t.Fatalf("one spoilt copy stops the server's check: %v", err)
	}
	if got := paths(server.Orphans); !slices.Equal(got, []string{"good"}) {
		t.Errorf("the server's orphans %v", got)
	}
}

// The health page's Dismiss reads the check once and saves the warning it
// checked. Here a page changes right after that read: the dismissal still
// holds the fingerprints of what was checked, not of a later look by code,
// so the changed page shows the warning again.
func TestPersonDismissSavesTheWarningItChecked(t *testing.T) {
	s, _, _ := tidyInstall(t)
	s.mustCreate(t, "alice", "backup/restart", tidyBase)
	s.mustCreate(t, "alice", "notes/copy", tidyNearLineAdded())
	r, err := s.PersonTidy(time.Now())
	if err != nil || len(r.NearCopies) != 1 {
		t.Fatalf("near copies: %+v %v", r.NearCopies, err)
	}
	near := r.NearCopies[0]
	reads := 0
	readTidyInput = func(a *store.Access, dir string, settings config.Config, now time.Time) (tidyInput, error) {
		reads++
		in, err := personTidyInput(a, dir, settings, now)
		if reads == 1 {
			s.edit(t, "notes/copy")
		}
		return in, err
	}
	t.Cleanup(func() { readTidyInput = personTidyInput })

	if err := s.PersonDismissTidy(near.Code(), near.Kind(), near.About(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if reads != 1 {
		t.Errorf("the check was read %d times", reads)
	}
	saved, err := s.store.TidyDismissals()
	if err != nil || saved[near.Code()] != near.mark().Fingerprints {
		t.Errorf("saved %q, want the fingerprints checked, %q (%v)", saved[near.Code()], near.mark().Fingerprints, err)
	}
	readTidyInput = personTidyInput
	again, err := s.PersonTidy(time.Now())
	if err != nil || again.NearCopiesTotal != 1 {
		t.Errorf("after the change, the near copy is not shown again: %+v %v", again.NearCopies, err)
	}
}
