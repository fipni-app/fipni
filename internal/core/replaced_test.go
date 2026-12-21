package core

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

func mark(day, to string) string { return "**Replaced " + day + ":** [new](" + to + ")" }

func TestSavingWarnsAboutBadMarks(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "times", "The new times.")
	s.mustCreate(t, "alice", "gone", "x")
	if _, err := s.Delete("alice", "gone", 1); err != nil {
		t.Fatal(err)
	}
	const day = "2026-01-05"
	far := time.Now().UTC().AddDate(0, 0, 3).Format(sourceDateShape)
	cases := []struct {
		name, text string
		want       []Warning
	}{
		{"good, a fact", "Old. " + mark(day, "/times"), nil},
		{"good, the whole page", mark(day, "/times") + "\n\nOld.", nil},
		{"good, Spanish", "Antes. **Sustituido el 2026-01-05:** [nuevo](/times)", nil},
		{"good, in a code example only", "`Old. " + mark("soon", "/nowhere") + "`", nil},
		{"good, to a part of the same page", "Old. " + mark(day, "/page#new"), nil},
		{"no day", "Old. **Replaced:** [new](/times)", []Warning{{Code: WarningMarkDay, Value: 1}}},
		{"no such day", "Old. " + mark("2026-02-30", "/times"), []Warning{{Code: WarningMarkDay, Value: 1}}},
		{"another way to write it", "Old. " + mark("05/01/2026", "/times"), []Warning{{Code: WarningMarkDay, Value: 1}}},
		{"future", "Old. " + mark(far, "/times"), []Warning{{Code: WarningMarkFuture, Value: 1, Path: far}}},
		{"no page there", "# T\n\nOld. " + mark(day, "/nowhere"), []Warning{{Code: WarningMarkNoPage, Value: 3, Path: "nowhere"}}},
		{"the same missing page twice", "Old. " + mark(day, "/nowhere") + "\n\nOld. " + mark(day, "/nowhere"),
			[]Warning{{Code: WarningMarkNoPage, Value: 1, Path: "nowhere"}, {Code: WarningMarkNoPage, Value: 3, Path: "nowhere"}}},
		{"page in the trash", "Old. " + mark(day, "/gone"), []Warning{{Code: WarningMarkNoPage, Value: 1, Path: "gone"}}},
		{"no link", "Old. **Replaced 2026-01-05**", []Warning{{Code: WarningMarkLink, Value: 1}}},
		{"place", "Old.\n\n" + mark(day, "/times"), []Warning{{Code: WarningMarkPlace, Value: 3}}},
		{"everything", "Old. **Replaced 1/2/3** now", []Warning{{Code: WarningMarkDay, Value: 1},
			{Code: WarningMarkLink, Value: 1}, {Code: WarningMarkPlace, Value: 1}}},
	}
	// Once as a new page, once as a change to one.
	s.mustCreate(t, "alice", "page", "one")
	revision := 1
	for i, c := range cases {
		made, err := s.Create("alice", NewPage{Path: "new-" + string(rune('a'+i)), Title: "T", Content: c.text})
		if err != nil || !slices.Equal(made.Warnings, c.want) || made.Content != c.text {
			t.Errorf("%s, new page: %+v, %v; want %+v", c.name, made.Warnings, err, c.want)
		}
		changed, err := s.Update("alice", "page", revision, store.Change{Content: &c.text})
		if err != nil || !slices.Equal(changed.Warnings, c.want) || changed.Content != c.text {
			t.Fatalf("%s, change: %+v, %v; want %+v", c.name, changed.Warnings, err, c.want)
		}
		revision = changed.Revision
	}
	// Only a save warns: whoever reads the page did not write the mark.
	if r, err := s.Read("alice", "page"); err != nil || len(r.Warnings) != 0 {
		t.Errorf("read: %+v, %v", r.Warnings, err)
	}
}

// A mark keeps working when the page it points to moves: an old path leads to
// the page, until that page is in the trash.
func TestMarkToAMovedPage(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.mustCreate(t, "alice", "times", "x")
	if _, err := s.Move("alice", "times", 1, "backups/times"); err != nil {
		t.Fatal(err)
	}
	old := "Old. " + mark("2026-01-05", "/times")
	if r := s.mustCreate(t, "alice", "a", old); len(r.Warnings) != 0 {
		t.Errorf("to the old path: %+v", r.Warnings)
	}
	if _, err := s.Delete("alice", "backups/times", 1); err != nil {
		t.Fatal(err)
	}
	if r := s.mustCreate(t, "alice", "b", old); !slices.Equal(r.Warnings, []Warning{{Code: WarningMarkNoPage, Value: 1, Path: "times"}}) {
		t.Errorf("after it was trashed: %+v", r.Warnings)
	}
}

// The day may be tomorrow's, as it is already tomorrow somewhere, but no later.
func TestMarkDayMayBeTomorrow(t *testing.T) {
	s := newService(t)
	// 23:30 in New York on the 19th is already the 20th in UTC.
	now := time.Date(2026, 12, 19, 23, 30, 0, 0, time.FixedZone("", -5*60*60))
	for day, want := range map[string]int{"2026-12-19": 0, "2026-12-20": 0, "2026-12-21": 0, "2026-12-22": 1, "2027-01-01": 1} {
		got := markWarnings(s.store.Access, "Old. "+mark(day, "/x"), now)
		got = slices.DeleteFunc(got, func(w Warning) bool { return w.Code == WarningMarkNoPage })
		if len(got) != want || want == 1 && got[0] != (Warning{Code: WarningMarkFuture, Value: 1, Path: day}) {
			t.Errorf("%s: %+v", day, got)
		}
	}
}

func TestMarkWarningsAreCutShort(t *testing.T) {
	s := newService(t)
	defer func(n int) { maxMarkWarnings = n }(maxMarkWarnings)
	maxMarkWarnings = 2
	bad := "Old. " + mark("soon", "/x") + "\n\n" // two problems each
	two := []Warning{{Code: WarningMarkDay, Value: 1}, {Code: WarningMarkNoPage, Value: 1, Path: "x"}}
	if got := markWarnings(s.store.Access, bad, time.Now()); !slices.Equal(got, two) {
		t.Errorf("at the limit: %+v", got)
	}
	if got := markWarnings(s.store.Access, bad+bad, time.Now()); !slices.Equal(got, append(two, Warning{Code: WarningMarkMore, Value: 2})) {
		t.Errorf("past it: %+v", got)
	}
}

// A change that waited for a person's approval warns the agent when it is made.
func TestApprovedSaveWarnsAboutMarks(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	s.mustCreate(t, "alice", "page", "x")
	_, err := s.Update("bob", "page", 1, store.Change{Content: str("Old. " + mark("2026-01-05", "/nowhere"))})
	id := waiting(t, err).ID
	s.decide(t, id, true)
	r, err := s.ApplyApproval("bob", id)
	if err != nil || !slices.Equal(r.Warnings, []Warning{{Code: WarningMarkNoPage, Value: 1, Path: "nowhere"}}) {
		t.Errorf("%+v, %v", r.Warnings, err)
	}
}

func TestMarkWarningsInWords(t *testing.T) {
	for _, c := range []struct {
		w      Warning
		en, es string
	}{
		{Warning{Code: WarningMarkDay, Value: 7}, "Line 7: ", "Línea 7: "},
		{Warning{Code: WarningMarkDay}, "**Replaced 2026-12-19:** [the new page](/its/path)", "**Sustituido el 2026-12-19:** [la página nueva](/su/ruta)"},
		{Warning{Code: WarningMarkFuture, Value: 7, Path: "2030-01-01"}, "Line 7: the day of this \"replaced\" mark, 2030-01-01,", "el 2030-01-01,"},
		{Warning{Code: WarningMarkLink, Value: 7}, "Line 7: ", "Línea 7: "},
		{Warning{Code: WarningMarkNoPage, Value: 7, Path: "a/b"}, `there is none at "a/b"`, `no hay ninguna en "a/b"`},
		{Warning{Code: WarningMarkPlace, Value: 7}, "Line 7: ", "Línea 7: "},
		{Warning{Code: WarningMarkMore, Value: 10}, "first 10 problems", "primeros 10 problemas"},
	} {
		for lang, want := range map[string]string{"en": c.en, "es": c.es} {
			got := c.w.Message(i18n.New(lang))
			if !strings.Contains(got, want) || strings.Contains(got, "%!") {
				t.Errorf("%s in %s: %q, want it to have %q", c.w.Code, lang, got, want)
			}
		}
	}
}
