package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// fipni links shows both directions and old paths, while the server's store is
// open, and the person can see a move kept every link working.
func TestLinksCommand(t *testing.T) {
	in := newInstall(t)
	page := func(who, path, content string) {
		t.Helper()
		if _, err := in.service.Create(who, core.NewPage{Path: path, Title: "T", Content: content}); err != nil {
			t.Fatal(err)
		}
	}
	page("alice", "garden/plan", "[rake](/tools/rake) and [gone](/missing)")
	page("alice", "tools/rake", "")
	page("bob", "notes", "[plan](/garden/plan)")
	if _, err := in.service.Move("alice", "garden/plan", 1, "garden/2027/plan"); err != nil {
		t.Fatal(err)
	}
	page("bob", "later", "[old link](/garden/plan)")

	code, out, errs := in.fipni("en", "links", "garden/2027/plan")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "page", out, `"garden/2027/plan" is a page in use.`,
		"It links to 2 page(s):\n  \"tools/rake\"\n  \"missing\"  (no page there: the link leads nowhere)\n",
		"Linked from 2 page(s):\n  \"later\"\n  \"notes\"\n", "Old paths that lead to it (1):\n  \"garden/plan\"\n")

	_, out, _ = in.fipni("es", "links", "garden/plan")
	contains(t, "old path", out, `"garden/plan" es una ruta antigua: lleva a la página que ahora está en "garden/2027/plan".`,
		"Enlazada desde 1 página(s):\n  \"later\"\n")
	if strings.Contains(out, "Enlaza a") {
		t.Errorf("an old path has no links of its own:\n%s", out)
	}

	_, out, _ = in.fipni("en", "links", "later")
	contains(t, "through a redirect", out, `"garden/plan"  (an old path: reaches the page now at "garden/2027/plan")`)
	_, out, _ = in.fipni("en", "links", "missing")
	contains(t, "no page", out, `No page is at "missing".`, "Linked from 1 page(s):\n  \"garden/2027/plan\"\n")

	if code, _, errs := in.fipni("en", "links", "Bad Path"); code != exitFailed || !strings.Contains(errs, "invalid page path") {
		t.Errorf("bad path: %d %q", code, errs)
	}
	for _, bad := range [][]string{{"links"}, {"links", "a", "b"}} {
		if code, _, _ := in.fipni("en", bad...); code != exitUsage {
			t.Errorf("%v: exit %d", bad, code)
		}
	}
}

// Past 500 linking pages the list is cut short, and the count still says all.
func TestLinksCommandCountsPastTheList(t *testing.T) {
	in := newInstall(t)
	for i := range 501 {
		if _, err := in.store.Create(fmt.Sprintf("l/p%03d", i), "T", "[t](/target)", nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	_, out, _ := in.fipni("en", "links", "target")
	contains(t, "count", out, "Linked from 501 page(s):", "  ... and 1 more.")
	if n := strings.Count(out, `"l/p`); n != 500 {
		t.Errorf("%d listed", n)
	}
}
