package links

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFindUnderstandsOneForm(t *testing.T) {
	page := strings.Join([]string{
		"See [the plan](/garden/plan) and [watering](/garden/plan#watering).",
		"A [reference link][r] counts too.",
		"",
		"[r]: /tools/rake",
		"",
		"Escaped: [año](/notas/a%C3%B1o) and [año](/notas/año) and [<x>](</with/angle>).",
		"Escapes are undone: [a](/tools&lowbar;rake) [b](/tools/r\\_ake)",
		"Not page links: [web](https://example.com/garden/plan), [relative](../plan), [no slash](garden/plan),",
		"[two slashes](//host/path), [capitals](/Garden/Plan), [query](/garden/plan?x=1),",
		"[folder](/garden/), [empty](/), ![picture](/images/photo), <https://example.com>.",
		"",
		"`[code](/in/code)`",
		"",
		"    [indented](/in/code-block)",
		"",
		"```",
		"[fenced](/in/fence)",
		"```",
	}, "\n")
	got := Find(page)
	want := []Link{{"garden/plan", ""}, {"garden/plan", "watering"}, {"tools/rake", ""},
		{"notas/año", ""}, {"notas/año", ""}, {"with/angle", ""}, {"tools_rake", ""}, {"tools/r_ake", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("Find =\n%v\nwant\n%v", got, want)
	}
	if targets := Targets(page); !slices.Equal(targets, []string{"garden/plan", "tools/rake", "notas/año", "with/angle", "tools_rake", "tools/r_ake"}) {
		t.Errorf("Targets = %v", targets)
	}
	if !LinksTo(page, "tools/rake") || LinksTo(page, "in/code") || LinksTo(page, "garden") {
		t.Error("LinksTo is wrong")
	}
	if Find("") != nil || Find("no links at all") != nil {
		t.Error("links found in a page without any")
	}
}

func TestRewriteChangesOnlyAddresses(t *testing.T) {
	cases := []struct{ name, before, after string }{
		{"plain", "See [the plan](/garden/plan).\n", "See [the plan](/garden/2027/plan).\n"},
		{"section kept", "[w](/garden/plan#watering)", "[w](/garden/2027/plan#watering)"},
		{"title kept", `[p](/garden/plan "The plan")`, `[p](/garden/2027/plan "The plan")`},
		{"angle brackets", "[p](</garden/plan>)", "[p](</garden/2027/plan>)"},
		{"reference", "[p][r]\n\n[r]: /garden/plan\n", "[p][r]\n\n[r]: /garden/2027/plan\n"},
		{"several", "[a](/garden/plan) [b](/garden/plan#x)\n- [c](/garden/plan)\n",
			"[a](/garden/2027/plan) [b](/garden/2027/plan#x)\n- [c](/garden/2027/plan)\n"},
		{"in a table", "| a |\n|---|\n| [p](/garden/plan) |\n", "| a |\n|---|\n| [p](/garden/2027/plan) |\n"},
		// The same address in code, in prose, in a picture or in a longer path
		// is not a link to the page, and stays as it is.
		{"code and prose left alone",
			"[p](/garden/plan) `[q](/garden/plan)` and see /garden/plan.\n\n```\n[r](/garden/plan)\n```\n" +
				"![pic](/garden/plan) [v2](/garden/plan.v2) [sub](/garden/plan/sub)\n",
			"[p](/garden/2027/plan) `[q](/garden/plan)` and see /garden/plan.\n\n```\n[r](/garden/plan)\n```\n" +
				"![pic](/garden/plan) [v2](/garden/plan.v2) [sub](/garden/plan/sub)\n"},
		{"no link to it", "[other](/tools/rake) and /garden/plan in prose", "[other](/tools/rake) and /garden/plan in prose"},
	}
	for _, c := range cases {
		got, ok := Rewrite(c.before, "garden/plan", "garden/2027/plan")
		if !ok || got != c.after {
			t.Errorf("%s: Rewrite =\n%q, %v\nwant\n%q", c.name, got, ok, c.after)
		}
	}
}

func TestRewriteWithLettersSuchAsÑ(t *testing.T) {
	got, ok := Rewrite("[a](/notas/año) [b](/notas/a%C3%B1o#x) [c](/notas/años)", "notas/año", "archivo/año")
	if want := "[a](/archivo/año) [b](/archivo/año#x) [c](/notas/años)"; !ok || got != want {
		t.Errorf("Rewrite = %q, %v; want %q", got, ok, want)
	}
}

// A link Fipni cannot find in the text (here written with a character
// reference) means nothing is changed, and Rewrite says so.
func TestRewriteAllOrNothing(t *testing.T) {
	before := "[a](/garden/plan) [b](/garden&#47;plan)"
	if !slices.Contains(Targets(before), "garden/plan") || len(Find(before)) != 2 {
		t.Fatalf("both should be links: %v", Find(before))
	}
	got, ok := Rewrite(before, "garden/plan", "garden/2027/plan")
	if ok || got != before {
		t.Errorf("Rewrite = %q, %v; want the page unchanged and false", got, ok)
	}
}

// The check compares how the page reads before and after: any change other
// than a link's address is refused.
func TestOnlyAddresses(t *testing.T) {
	// A longer path that starts the same is another page.
	longer := render("[p](/garden/plan) [v](/garden/plan.v2)")
	if onlyAddresses(longer, render("[p](/garden/new) [v](/garden/new.v2)"), "garden/plan", "garden/new") {
		t.Error("a link to a longer path was changed")
	}
	before := render("[p](/garden/plan) text")
	if !onlyAddresses(before, render("[p](/garden/new) text"), "garden/plan", "garden/new") {
		t.Error("a changed address was refused")
	}
	for name, after := range map[string]string{
		"text changed":        "[p](/garden/new) text!",
		"nothing changed":     "[p](/garden/plan) text",
		"another address":     "[p](/garden/other) text",
		"link text changed":   "[q](/garden/new) text",
		"made into a picture": "![p](/garden/new) text",
	} {
		if onlyAddresses(before, render(after), "garden/plan", "garden/new") {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A page may be up to 1 MiB. One that holds a great many different links must
// still be read quickly: the health page, the tidy-up check and fipni links all
// list each page's targets.
func TestTargetsOfAPageWithManyDifferentLinksIsQuick(t *testing.T) {
	const n = 80000
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "[x](/p%d)\n", i)
	}
	b.WriteString("[again](/p0) [again](/p79999#end) [again](/p40000)\n")
	start := time.Now()
	targets := Targets(b.String())
	took := time.Since(start)
	if len(targets) != n || targets[0] != "p0" || targets[n-1] != fmt.Sprintf("p%d", n-1) {
		t.Fatalf("Targets gave %d paths, from %q to %q; want %d, each once, in the order they first appear", len(targets), targets[0], targets[len(targets)-1], n)
	}
	t.Logf("Targets of %d different links: %v", n, took)
	// Under -race this is about nine times slower and, on a small shared
	// machine, too close to the second to check.
	if took > time.Second && !raceEnabled {
		t.Errorf("Targets took %v for %d different links; want well under a second", took, n)
	}
}

// Headings are found where the web page shows them, each at its line's first
// mark, and not inside code.
func TestHeadings(t *testing.T) {
	content := "# One\n\ntext # not one\n\n  ## Two ##\n\n```\n# a comment\n```\n\n    # code too\n\n> ### In a quote\n\nUnderlined\n====\n\n#\n\n#tag\n\n###### Día *six*\r\nlast"
	var got []string
	for _, at := range Headings(content) {
		line, _, _ := strings.Cut(content[at:], "\n")
		got = append(got, line)
	}
	if want := []string{"# One", "## Two ##", "> ### In a quote", "Underlined", "###### Día *six*\r"}; !slices.Equal(got, want) {
		t.Errorf("headings %q, want %q", got, want)
	}
	if got := Headings("no headings"); len(got) != 0 {
		t.Errorf("%v", got)
	}
}
