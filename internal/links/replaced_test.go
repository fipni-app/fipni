package links

import (
	"slices"
	"strings"
	"testing"
)

func TestMarksAreRead(t *testing.T) {
	times := Link{Path: "backups/times"}
	fact := func(line int, day string) Mark {
		return Mark{Line: line, Day: day, Link: times, Linked: true, Placed: true}
	}
	whole := func(line int, day string) Mark {
		return Mark{Line: line, Day: day, Link: times, Linked: true, Placed: true, Whole: true}
	}
	const day = "2026-12-19"
	cases := []struct {
		name, page string
		want       []Mark
	}{
		// About one fact: at the end of what it is about.
		{"paragraph", "It runs at 02:00. **Replaced 2026-12-19:** [new](/backups/times)\n", []Mark{fact(1, day)}},
		{"Spanish", "Va a las 02:00. **Sustituido el 2026-12-19:** [nuevo](/backups/times)", []Mark{fact(1, day)}},
		{"Spanish, feminine, no article", "La hora. **Sustituida 2026-12-19:** [nueva](/backups/times)", []Mark{fact(1, day)}},
		{"English with on, small letters", "Old. **replaced on 2026-12-19:** [new](/backups/times)", []Mark{fact(1, day)}},
		{"list items", "# T\n\n- one\n- two **Replaced 2026-12-19:** [new](/backups/times)\n  - three **Replaced 2026-12-18:** [new](/backups/times)\n",
			[]Mark{fact(4, day), fact(5, "2026-12-18")}},
		{"on the paragraph's next line", "Old.\n**Replaced 2026-12-19:** [new](/backups/times)\n\nMore.", []Mark{fact(2, day)}},
		{"table cell", "| a | b |\n|---|---|\n| old **Replaced 2026-12-19:** [new](/backups/times) | x |\n", []Mark{fact(3, day)}},
		{"full stop after it", "Old (**Replaced 2026-12-19:** [new](/backups/times)).", []Mark{fact(1, day)}},
		{"colon outside the bold", "Old. **Replaced 2026-12-19**: [new](/backups/times)", []Mark{fact(1, day)}},
		{"section", "Old. **Replaced 2026-12-19:** [new](/backups/times#night)",
			[]Mark{{Line: 1, Day: day, Link: Link{"backups/times", "night"}, Linked: true, Placed: true}}},

		// About the whole page: the first thing on it.
		{"first", "**Replaced 2026-12-19:** [new](/backups/times)\n\nOld text.", []Mark{whole(1, day)}},
		{"under the title", "# Times\n\n**Replaced 2026-12-19:** [new](/backups/times)\n\nOld text.", []Mark{whole(3, day)}},
		{"in a quote block", "# Times\n\n> **Replaced 2026-12-19:** [new](/backups/times)\n\nOld text.", []Mark{whole(3, day)}},
		{"with a word after it", "**Replaced 2026-12-19:** [new](/backups/times) This was the plan for 2025.", []Mark{whole(1, day)}},

		// Badly written: still returned, saying what is missing.
		{"no day", "Old. **Replaced:** [new](/backups/times)", []Mark{fact(1, "")}},
		{"day in words", "Old. **Replaced yesterday:** [new](/backups/times)", []Mark{fact(1, "yesterday")}},
		{"more than the day", "Old. **Replaced 19/12/2026, by bob:** [new](/backups/times)", []Mark{fact(1, "19/12/2026, by bob")}},
		{"no link", "Old. **Replaced 2026-12-19**", []Mark{{Line: 1, Day: day, Placed: true}}},
		{"words before the link", "Old. **Replaced 2026-12-19:** by [new](/backups/times)", []Mark{{Line: 1, Day: day}}},
		{"link out of Fipni", "Old. **Replaced 2026-12-19:** [new](https://example.com/x)", []Mark{{Line: 1, Day: day, Placed: true}}},
		{"link inside the bold", "Old. **Replaced 2026-12-19: [new](/backups/times)**", []Mark{{Line: 1, Day: day, Placed: true}}},
		{"in the middle", "Old. **Replaced 2026-12-19:** [new](/backups/times) And more.",
			[]Mark{{Line: 1, Day: day, Link: times, Linked: true}}},
		{"on its own, not first", "Old.\n\n**Replaced 2026-12-19:** [new](/backups/times)",
			[]Mark{{Line: 3, Day: day, Link: times, Linked: true}}},
		{"under a lower heading", "## Part\n\n**Replaced 2026-12-19:** [new](/backups/times)",
			[]Mark{{Line: 3, Day: day, Link: times, Linked: true}}},
		{"under a second title", "Words.\n\n# Times\n\n**Replaced 2026-12-19:** [new](/backups/times)",
			[]Mark{{Line: 5, Day: day, Link: times, Linked: true}}},
		{"first in a list", "- **Replaced 2026-12-19:** [new](/backups/times)\n- other",
			[]Mark{{Line: 1, Day: day, Link: times, Linked: true}}},
		{"in a heading", "## Old times **Replaced 2026-12-19:** [new](/backups/times)",
			[]Mark{{Line: 1, Day: day, Link: times, Linked: true}}},

		// Not marks at all.
		{"code", "`**Replaced 2026-12-19:** [new](/backups/times)`\n\n```\nOld. **Replaced 2026-12-19:** [new](/backups/times)\n```\n\n" +
			"    **Replaced 2026-12-19:** [new](/backups/times)\n", nil},
		{"ordinary bold words", "**Replaced the fan** in May. **Replaced:** the fan. **Replaced 2 disks:** both. " +
			"**REPLACED AND CHECKED 2026-12-19** it.", nil},
		{"other words", "**Irreplaceable 2026-12-19:** [x](/backups/times) **Replacedment 2026-12-19:** [x](/backups/times)", nil},
		{"not bold", "Replaced 2026-12-19: [x](/backups/times) *Replaced 2026-12-19:* [x](/backups/times)", nil},
		{"nothing", "", nil},
	}
	for _, c := range cases {
		if got := Marks(c.page); !slices.Equal(got, c.want) {
			t.Errorf("%s: Marks =\n%+v\nwant\n%+v", c.name, got, c.want)
		}
	}
}

// A page at the size limit made only of marks is read in a moment.
func TestMarksOfAHugePage(t *testing.T) {
	const one = "Old. **Replaced 2026-12-19:** [new](/backups/times)\n\n"
	n := (1 << 20) / len(one)
	got := Marks(strings.Repeat(one, n))
	if len(got) != n || got[n-1].Line != 2*n-1 {
		t.Errorf("%d marks, want %d; the last is %+v", len(got), n, got[len(got)-1])
	}
}

// What a mark is about is left out with it, and nothing else on the page.
func TestWithoutReplaced(t *testing.T) {
	const mark = "**Replaced 2026-12-19:** [new](/backups/times)"
	for _, c := range []struct{ name, page, want string }{
		{"no mark", "# T\n\nOne.\n\nTwo.\n", "# T\n\nOne.\n\nTwo.\n"},
		{"a paragraph", "One.\n\nOld. " + mark + "\n\nTwo.\n", "One.\n\n\n\nTwo.\n"},
		{"a paragraph that goes on after it", "One.\n\nOld,\nstill old. " + mark + ".\nTwo.", "One.\n\nOld,\nstill old. " + mark + ".\nTwo."},
		{"all its lines", "One.\n\nOld,\nstill old. " + mark + ".\n\nTwo.", "One.\n\n\n\nTwo."},
		{"a list item", "- One.\n- Old. " + mark + "\n- Two.\n", "- One.\n- \n- Two.\n"},
		{"not what is below the item", "- Old. " + mark + "\n  - Two.\n", "- \n  - Two.\n"},
		{"a table cell", "| a | b |\n|---|---|\n| One | Old. " + mark + " |\n| Two | x |\n", "| a | b |\n|---|---|\n| One |  |\n| Two | x |\n"},
		{"two of them", "Old. " + mark + "\n\nOne.\n\nOlder. " + mark + "\n\nTwo.", "\n\nOne.\n\n\n\nTwo."},
		{"a quote block", "> One.\n>\n> Old,\n> still old. " + mark + "\n\nTwo.", "> One.\n>\n> \n\nTwo."},
		{"a badly written one too", "Old. **Replaced:** [new](/backups/times)\n\nOne.", "\n\nOne."},
		{"letters with accents", "Año.\n\nAntigüedad ñ. **Sustituido el 2026-12-19:** [é](/backups/times)\n\nDós.", "Año.\n\n\n\nDós."},
		{"out of place", "Old. " + mark + " And more.\n\nOne.", "Old. " + mark + " And more.\n\nOne."},
		{"the whole page", "# T\n\n" + mark + "\n\nOne.", "# T\n\n" + mark + "\n\nOne."},
		{"in code", "`Old. " + mark + "`", "`Old. " + mark + "`"},
		{"nothing", "", ""},
	} {
		if got := WithoutReplaced(c.page); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWholePage(t *testing.T) {
	const mark = "**Replaced 2026-12-19:** [new](/backups/times)"
	m, found := WholePage("# T\n\n" + mark + "\n\nOld.\n\nOlder. **Replaced 2025-01-01:** [x](/y)")
	if !found || m.Day != "2026-12-19" || m.Link.Path != "backups/times" || m.Line != 3 {
		t.Errorf("%+v %v", m, found)
	}
	for _, page := range []string{"", "Old. " + mark, "Words.\n\n" + mark, "`" + mark + "`", "**Replaced the fan** in May."} {
		if m, found := WholePage(page); found {
			t.Errorf("%q: %+v", page, m)
		}
	}
}

// Marks come in the order they are written, whatever order the reader gives
// them in: a table right below some text, with a "-" right below it, comes
// before that text.
func TestMarksAroundATable(t *testing.T) {
	const page = "Old. **Replaced 2026-12-19:** [new](/a)\n| a | b |\n|---|---|\n| One | Older. **Replaced 2026-12-18:** [new](/b) |\n- \n"
	got := Marks(page)
	if len(got) != 2 || got[0].Line != 1 || got[0].Link.Path != "a" || got[1].Line != 4 || got[1].Link.Path != "b" {
		t.Errorf("%+v", got)
	}
	// The "-" makes the text above the table a heading, where a mark is out of
	// place: only the cell is left out.
	if text := WithoutReplaced(page); !strings.HasPrefix(text, "Old. **") || strings.Contains(text, "Older") || !strings.Contains(text, "| One |") {
		t.Errorf("%q", text)
	}
}
