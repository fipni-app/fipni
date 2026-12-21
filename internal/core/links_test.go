package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

func paths(records []store.Record) []string {
	out := []string{}
	for _, r := range records {
		out = append(out, r.Path)
	}
	return out
}

func (s *Service) mustCreate(t *testing.T, who, path, content string) Result {
	t.Helper()
	r, err := s.Create(who, NewPage{Path: path, Title: "T", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLinksBothWays(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.joinWith(t, "reader", RightPagesRead)
	s.mustCreate(t, "alice", "tools/rake", "A rake.")
	s.mustCreate(t, "alice", "garden/plan", "Use [the rake](/tools/rake), [twice](/tools/rake#care), "+
		"see [nothing](/missing) and [me](/garden/plan).")
	s.mustCreate(t, "bob", "notes", "[The plan](/garden/plan) and [again](/garden/plan#beds).")
	s.mustCreate(t, "bob", "zz/also", "[plan][p]\n\n[p]: /garden/plan\n")
	s.mustCreate(t, "bob", "code-only", "`[plan](/garden/plan)` and /garden/plan in prose")

	got, err := s.Links("reader", "garden/plan")
	if err != nil {
		t.Fatal(err)
	}
	wantOut := []LinkOut{{Path: "tools/rake", Found: true}, {Path: "missing"}, {Path: "garden/plan", Found: true}}
	if !got.Found || !slices.Equal(got.Out, wantOut) {
		t.Errorf("out: found %v, %v", got.Found, got.Out)
	}
	// A page linking to itself is not listed as linking to it.
	if !slices.Equal(paths(got.In), []string{"notes", "zz/also"}) || got.InTotal != 2 {
		t.Errorf("in: %v, total %d", paths(got.In), got.InTotal)
	}

	// A path with no page: what links there is still shown.
	got, err = s.Links("bob", "missing")
	if err != nil || got.Found || len(got.Out) != 0 || !slices.Equal(paths(got.In), []string{"garden/plan"}) {
		t.Errorf("missing: %+v, %v", got, err)
	}
	// A page with no links either way.
	got, err = s.Links("bob", "code-only")
	if err != nil || !got.Found || len(got.Out) != 0 || len(got.In) != 0 || got.InTotal != 0 {
		t.Errorf("code-only: %+v, %v", got, err)
	}

	// Pages in the trash do not count.
	if _, err := s.Delete("bob", "notes", 1); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Links("bob", "garden/plan")
	if !slices.Equal(paths(got.In), []string{"zz/also"}) {
		t.Errorf("after trashing: %v", paths(got.In))
	}
}

func TestLinksAreRefused(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.joinWith(t, "lister", RightPagesRead, RightSecretNames)
	s.mustCreate(t, "alice", "p", "")
	// A key without the right to read pages, someone unidentified, a bad path.
	code, _, err := Invite(s.store.Access, store.Person, "secretsonly", 3600e9, false, []string{RightSecretNames})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Join(code); err != nil {
		t.Fatal(err)
	}
	_, err = s.Links("secretsonly", "p")
	want(t, err, ErrNoRight)
	_, err = s.Links("", "p")
	want(t, err, ErrForbidden)
	_, err = s.Links("nobody", "p")
	want(t, err, ErrForbidden)
	_, err = s.Links("alice", "../p")
	want(t, err, store.ErrInvalidPath)
	if _, err := s.Links("lister", "p"); err != nil {
		t.Errorf("a reader was refused: %v", err)
	}
}

func TestLinkedFromIsCutShortAndCounted(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	defer func(n int) { maxLinkedFrom = n }(maxLinkedFrom)
	maxLinkedFrom = 2
	for _, p := range []string{"a", "b", "c"} {
		s.mustCreate(t, "alice", p, "[x](/target)")
	}
	got, err := s.Links("alice", "target")
	if err != nil || !slices.Equal(paths(got.In), []string{"a", "b"}) || got.InTotal != 3 {
		t.Errorf("%v, total %d, %v", paths(got.In), got.InTotal, err)
	}
}

func TestTrashingALinkedPageWarns(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "target", "[me](/target)")
	s.mustCreate(t, "alice", "lonely", "[target](/target)")
	s.mustCreate(t, "bob", "one", "[t](/target)")
	s.mustCreate(t, "bob", "two", "[t](/target#part)")

	// Nobody links to "lonely" (it links out, which does not count).
	r, err := s.Delete("alice", "lonely", 1)
	if err != nil || len(r.Warnings) != 0 || r.Path != "lonely" || r.ID == "" {
		t.Errorf("lonely: %+v, %v", r, err)
	}
	// "lonely" is in the trash now, and a page linking to itself does not
	// count: two pages link to target.
	r, err = s.Delete("alice", "target", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Warnings, []Warning{{Code: WarningLinked, Value: 2}}) || !r.Deleted() {
		t.Errorf("target: %+v", r)
	}
	text := i18n.New("en")
	if got := r.Warnings[0].Message(text); got != "2 other pages link to this page. Their links now lead nowhere: fix them, or restore the page." {
		t.Errorf("message: %q", got)
	}
}

// Trashing carried out after a person's approval warns too.
func TestApprovedTrashingWarns(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "target", "")
	s.mustCreate(t, "alice", "linker", "[t](/target)")
	_, err := s.Delete("bob", "target", 1)
	id := waiting(t, err).ID
	s.decide(t, id, true)
	r, err := s.ApplyApproval("bob", id)
	if err != nil || !slices.Equal(r.Warnings, []Warning{{Code: WarningLinked, Value: 1}}) || !r.Deleted() {
		t.Errorf("%+v, %v", r, err)
	}
}

// BenchmarkLinks5000 measures Links over 5,000 pages of about 2 KB, each with
// a few links. Run it with:
//
//	go test -run '^$' -bench Links5000 -benchtime 5x ./internal/core/
//
// It is not run by check.sh: making the pages takes a while.
func BenchmarkLinks5000(b *testing.B) {
	st, err := store.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	settings := config.Default()
	settings.BrakeWindow = "off"
	s := New(st, settings)
	code, _, err := Invite(st.Access, store.Person, "tester", 3600e9, false, AllRights)
	if err != nil {
		b.Fatal(err)
	}
	if _, _, err := s.Join(code); err != nil {
		b.Fatal(err)
	}
	filler := strings.Repeat("Some words about the garden, written by an agent. ", 36)
	for i := range 5000 {
		content := fmt.Sprintf("# Page %d\n\n%s\n\nSee [the next](/many/p%04d), [the plan](/garden/plan) and `[code](/many/p0000)`.\n",
			i, filler, (i+1)%5000)
		if _, err := s.Create("tester", NewPage{Path: fmt.Sprintf("many/p%04d", i), Title: "T", Content: content}); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for b.Loop() {
		got, err := s.Links("tester", "many/p0001")
		if err != nil || got.InTotal != 1 {
			b.Fatal(got.InTotal, err)
		}
	}
}
