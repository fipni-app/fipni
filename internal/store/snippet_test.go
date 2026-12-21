package store

import "testing"

// Matches are marked with ** except inside a link's address, where marks
// made a wrong path (found by a test agent, 2026-12-02).
func TestSnippetMarksOutsideLinkAddresses(t *testing.T) {
	m := func(word string) string { return matchStart + word + matchEnd }
	for _, c := range []struct{ raw, want string }{
		{"say " + m("hello") + " twice", "say **hello** twice"},
		{"[" + m("hello") + "](/test/" + m("hello") + "-moved) and " + m("hello"), "[**hello**](/test/hello-moved) and **hello**"},
		{"…/test/" + m("hello") + "-moved) and " + m("hello"), "…/test/hello-moved) and **hello**"},
		{"…the " + m("hello") + " (see) it", "…the **hello** (see) it"},
		{"[x](https://example.org/a_(b)/" + m("hello") + ") " + m("hello"), "[x](https://example.org/a_(b)/hello) **hello**"},
		{"[x](/" + m("hello") + " \"" + m("hello") + "\") end", "[x](/hello \"**hello**\") end"},
		{"[x](/a/" + m("hello") + "…", "[x](/a/hello…"},
		{"**bold** " + m("hello"), "**bold** **hello**"},
	} {
		if got := markSnippet(c.raw); got != c.want {
			t.Errorf("%q:\n got %q\nwant %q", c.raw, got, c.want)
		}
	}
}

func TestSearchSnippetKeepsLinkAddresses(t *testing.T) {
	s := open(t, t.TempDir())
	must[Page](t)(s.Create("notes/hi", "T", "Say [hello](/test/hello-moved) to everyone, hello.", nil, Author{}))
	got := must[SearchResult](t)(s.Search(SearchQuery{Text: "hello", Limit: 5}))
	if len(got.Hits) != 1 || got.Hits[0].Snippet != "Say [**hello**](/test/hello-moved) to everyone, **hello**." {
		t.Errorf("snippet: %+v", got.Hits)
	}
}
