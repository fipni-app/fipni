package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// brokenLinks is page text with n links that lead to no page, written the way
// an imported wiki writes its own addresses.
func brokenLinks(book string, n int) string {
	var text strings.Builder
	for i := range n {
		fmt.Fprintf(&text, "See [an old page](/books/%s/page/p%03d).\n", book, i)
	}
	return text.String()
}

// linksSection returns the health page's part on broken links: what stands
// between its heading and the next one.
func linksSection(t *testing.T, s *site, session string) string {
	t.Helper()
	w := s.get("GET", "/web/health", session)
	if w.Code != http.StatusOK {
		t.Fatalf("health page: status %d", w.Code)
	}
	_, after, found := strings.Cut(w.Body.String(), "<h2>Broken links</h2>")
	section, _, ended := strings.Cut(after, "<h2>")
	if !found || !ended {
		t.Fatalf("no part on broken links in the health page:\n%s", w.Body.String())
	}
	return section
}

// The health page lists at most 50 broken links, like its other lists, and
// says how many there are in all and how many are not shown (finding 12 of
// the M12.5 list).
func TestTheHealthPageListsAtMost50BrokenLinks(t *testing.T) {
	s := newSite(t)
	session := s.login()
	// 80 pages with three such links each, as an import leaves them. They
	// are written straight into the store: so many changes by one agent in
	// a row would trip the brake.
	for i := range 80 {
		if _, err := s.store.Create(fmt.Sprintf("import/%02d", i), "T", brokenLinks(fmt.Sprintf("b%02d", i), 3), nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	section := linksSection(t, s, session)
	for _, want := range []string{"240 link(s) lead to no page:", "<p>Not shown: 190 more.</p>",
		`<a href="/web/page/import/00">T</a> <span class="path">import/00</span></td><td class="path">/books/b00/page/p000</td></tr>`} {
		if !strings.Contains(section, want) {
			t.Errorf("the part on broken links should hold %q", want)
		}
	}
	if rows := strings.Count(section, "<tr><td>"); rows != 50 {
		t.Errorf("%d rows of broken links, want 50", rows)
	}
	// The first 50 by the page's path: the 17th page's third link is the
	// first one left out.
	if !strings.Contains(section, "/books/b16/page/p001<") || strings.Contains(section, "/books/b16/page/p002<") {
		t.Error("the 50 listed are not the first 50 by the page's path")
	}
}

// Exactly 50 broken links are all listed, with nothing said about more; the
// 51st is counted and not listed.
func TestTheHealthPageSaysNothingOfMoreAtExactly50BrokenLinks(t *testing.T) {
	s := newSite(t)
	session := s.login()
	s.create("alice", core.NewPage{Path: "notes", Title: "Notes", Content: brokenLinks("b", 50)})
	section := linksSection(t, s, session)
	if rows := strings.Count(section, "<tr><td>"); rows != 50 || !strings.Contains(section, "50 link(s) lead to no page:") || strings.Contains(section, "Not shown") {
		t.Errorf("50 broken links: %d rows, or the wrong count, or a line about more", rows)
	}

	if _, err := s.service.Update("alice", "notes", 1, store.Change{Content: str(brokenLinks("b", 51))}); err != nil {
		t.Fatal(err)
	}
	section = linksSection(t, s, session)
	if rows := strings.Count(section, "<tr><td>"); rows != 50 || !strings.Contains(section, "51 link(s) lead to no page:") || !strings.Contains(section, "<p>Not shown: 1 more.</p>") {
		t.Errorf("51 broken links: %d rows, or the wrong count, or no line about the one not shown", rows)
	}
	if strings.Contains(section, "/books/b/page/p050<") {
		t.Error("the 51st broken link is listed")
	}
}

// Above the list, the health page says how many broken links the pages of
// each top folder hold, the fewest first, and the list follows the same
// order: a link broken by hand is then at the top, before the many an import
// brought in (the maintainer's decision).
func TestTheHealthPageCountsBrokenLinksByFolder(t *testing.T) {
	s := newSite(t)
	session := s.login()
	// 1,816 in the pages of one folder, as on the live install; 2 in those
	// of another; and 1 in a page that is in no folder. The many are written
	// straight into the store, under a name that is not alice's: so many
	// changes in a row would trip her brake.
	for i := range 227 {
		if _, err := s.store.Create(fmt.Sprintf("bookstack-import/%03d", i), "T", brokenLinks(fmt.Sprintf("b%03d", i), 8), nil, store.Author{Name: "importer"}); err != nil {
			t.Fatal(err)
		}
	}
	s.create("alice", core.NewPage{Path: "notes/plan", Title: "The plan", Content: "See [the budget](/notes/budget) and [the list](/notes/list)."})
	s.create("alice", core.NewPage{Path: "inbox", Title: "Inbox", Content: "See [it](/gone)."})
	section := linksSection(t, s, session)
	// Each of these must be there, and in this order.
	at := 0
	for _, want := range []string{
		"1819 link(s) lead to no page:",
		"<p>Where they are, by the first folder of the page&#39;s path, the fewest first:</p>",
		"<tr><th>Folder</th><th>Broken links</th></tr>",
		`<tr><td class="path">(pages in no folder)</td><td class="num">1</td></tr>`,
		`<tr><td class="path"><a href="/web/browse/notes">notes/</a></td><td class="num">2</td></tr>`,
		`<tr><td class="path"><a href="/web/browse/bookstack-import">bookstack-import/</a></td><td class="num">1816</td></tr>`,
		"<p>The links, in the same order of folders:</p>",
		`<tr><td><a href="/web/page/inbox">Inbox</a> <span class="path">inbox</span></td><td class="path">/gone</td></tr>`,
		`<tr><td><a href="/web/page/notes/plan">The plan</a> <span class="path">notes/plan</span></td><td class="path">/notes/budget</td></tr>`,
		`<span class="path">notes/plan</span></td><td class="path">/notes/list</td></tr>`,
		`<span class="path">bookstack-import/000</span></td><td class="path">/books/b000/page/p000</td></tr>`,
		"<p>Not shown: 1769 more.</p>",
	} {
		i := strings.Index(section[at:], want)
		if i < 0 {
			t.Fatalf("the part on broken links should hold, after what comes before it in this test, %q", want)
		}
		at += i + len(want)
	}
	if rows := strings.Count(section, `<tr><td><a href="/web/page/`); rows != 50 {
		t.Errorf("%d rows of broken links, want 50", rows)
	}
	if folders := strings.Count(section, `<tr><td class="path">`); folders != 3 {
		t.Errorf("%d rows of folders, want 3", folders)
	}

	// In Spanish.
	es := newSiteWith(t, "es", nil)
	es.create("alice", core.NewPage{Path: "notes/plan", Title: "The plan", Content: "See [it](/gone)."})
	es.create("alice", core.NewPage{Path: "inbox", Title: "Inbox", Content: "See [it](/gone)."})
	body(t, es.get("GET", "/web/health", es.login()), http.StatusOK, []string{
		"2 enlace(s) no llevan a ninguna página:",
		"<p>Dónde están, por la primera carpeta de la ruta de la página, primero las que menos tienen:</p>",
		"<tr><th>Carpeta</th><th>Enlaces rotos</th></tr>",
		`<tr><td class="path">(páginas sin carpeta)</td><td class="num">1</td></tr>`,
		`<tr><td class="path"><a href="/web/browse/notes">notes/</a></td><td class="num">1</td></tr>`,
		"<p>Los enlaces, en el mismo orden de carpetas:</p>",
	}, "pages in no folder", "No se muestran")
}

// With no broken link, the health page shows no table of folders.
func TestTheHealthPageShowsNoFoldersWithoutBrokenLinks(t *testing.T) {
	s := newSite(t)
	session := s.login()
	s.create("alice", core.NewPage{Path: "notes/plan", Title: "The plan", Content: "No link here."})
	section := linksSection(t, s, session)
	if !strings.Contains(section, "None: every link to a page leads to one.") || strings.Contains(section, "<table>") || strings.Contains(section, "Where they are") {
		t.Errorf("no broken link, yet the part on broken links is:\n%s", section)
	}
}
