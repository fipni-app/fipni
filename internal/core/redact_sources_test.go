package core

import (
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// A redaction reaches a page's sources: the scanner scrubs secret-like text in
// them, as in the title and text, and --source N takes out the Nth source of a
// version, as --line does a line. Made-up values only.
func TestRedactReachesSources(t *testing.T) {
	st, s, _ := redactFixture(t)
	page, err := st.Create("notes/src", "Src", "facts", nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	// Written straight to the store, as an older Fipni without the scanner would.
	withAddress := "https://someone:madeuppass77@example.com/feed"
	plain := "notes from the madeupmeeting"
	if _, err := st.Update("notes/src", 1, store.Change{Sources: &[]store.Source{{From: withAddress}, {From: plain, Checked: "2026-12-01"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "notes/src", 2, store.Change{Content: str("facts, checked")}); err != nil {
		t.Fatal(err)
	}

	_, steps, err := PlanRedact(st, "notes/src", 0, nil, nil)
	if err != nil || len(steps) != 2 || len(steps[0].Findings) != 1 || steps[0].Findings[0].Field != "sources" || steps[0].Findings[0].Line != 1 {
		t.Fatalf("the plan: %+v %v", steps, err)
	}
	if _, _, err := Redact(st, "notes/src", 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{2, 3} {
		v, err := st.Revision(page.ID, n)
		if err != nil {
			t.Fatal(err)
		}
		if len(v.Sources) != 2 || strings.Contains(v.Sources[0].From, "madeuppass77") || v.Sources[1].From != plain || v.Sources[1].Checked != "2026-12-01" {
			t.Errorf("version %d after the scanner: %+v", n, v.Sources)
		}
	}

	// A source the scanner does not see, named by the person.
	_, _, err = PlanRedact(st, "notes/src", 0, nil, []int{2})
	want(t, err, ErrInvalid)
	_, _, err = PlanRedact(st, "notes/src", 2, nil, []int{3})
	want(t, err, ErrInvalid)
	if _, _, err := Redact(st, "notes/src", 2, nil, []int{2}); err != nil {
		t.Fatal(err)
	}
	v, err := st.Revision(page.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Sources) != 2 || v.Sources[1].From != Redacted || strings.Contains(v.Sources[1].From, "madeupmeeting") {
		t.Errorf("version 2 after --source 2: %+v", v.Sources)
	}
}

// What the scanner finds in a source is taken out, also when it shows only once
// the quote's lines are put together, and also a key block in where the source
// is from. Agents cannot save such sources, but a file edited by hand and
// accepted can hold them. Made-up values.
func TestRedactTakesOutAllItFindsInASource(t *testing.T) {
	st, _, _ := redactFixture(t)
	if _, err := st.Create("notes/src", "Src", "facts", nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	header, end := "-----BEGIN OPENSSH "+"PRIVATE KEY-----", "-----END OPENSSH "+"PRIVATE KEY-----"
	plain := store.Source{From: "a book", Quote: "two lines\nof plain words"}
	list := []store.Source{
		{From: "the manual", Checked: "2026-12-01", Quote: "The pass" + "word:\nmadeup77madeup is for the door."},
		{From: header + " bWFkZXVw " + end, Quote: "plain words"},
		{From: "a file", Quote: "-----BEGIN OPENSSH\n" + "PRIVATE KEY-----\nbWFkZXVw\n" + end},
		{From: "a file", Quote: "before\n" + header + "\nbWFkZXVw\n" + end + "\nafter"},
		plain,
	}
	page, err := st.Update("notes/src", 1, store.Change{Sources: &list})
	if err != nil {
		t.Fatal(err)
	}
	_, steps, err := Redact(st, "notes/src", 0, nil, nil)
	if err != nil || len(steps) != 1 || len(steps[0].Findings) != 4 {
		t.Fatalf("the redaction: %+v %v", steps, err)
	}
	want := []store.Source{
		{From: "the manual", Checked: "2026-12-01", Quote: "The pass" + "word: " + Redacted + " is for the door."},
		{From: Redacted + " private key", Quote: "plain words"},
		{From: "a file", Quote: Redacted + " private key"},
		{From: "a file", Quote: "before\n" + Redacted + " private key\nafter"}, // only the key's own lines go
		plain, // with nothing to take out, a quote keeps its lines
	}
	for _, n := range []int{2, 3} {
		v, err := st.Revision(page.ID, n)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(v.Sources, want) {
			t.Errorf("version %d: %+v", n, v.Sources)
		}
	}
	entries, err := st.Activity("", 1)
	if err != nil || len(entries) != 1 || entries[0].Detail != "revision 2: 4 taken out" {
		t.Errorf("the log: %+v %v", entries, err)
	}
	if _, steps, err := PlanRedact(st, "notes/src", 0, nil, nil); err != nil || len(steps) != 0 {
		t.Errorf("a second look still finds: %+v %v", steps, err)
	}
}
