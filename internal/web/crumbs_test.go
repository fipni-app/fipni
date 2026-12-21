package web_test

import (
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
)

// A request that is not logged in gets "Log in first" and nothing else, so no
// breadcrumbs are worked out for it: a long made-up address costs no more
// than a short one. Breadcrumbs for an address of n folders copy it about n
// times, so for 10,000 folders that was well over 100 MB.
func TestALoggedOutRequestBuildsNoBreadcrumbs(t *testing.T) {
	s := newSite(t)
	long := "/web/browse/" + strings.Repeat("a/", 10000) + "a"
	s.get("GET", "/web/browse/a", "") // the first page shown sets things up once
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	w := s.get("GET", long, "")
	runtime.ReadMemStats(&after)
	want(t, w, http.StatusUnauthorized, "Log in first")
	if used := after.TotalAlloc - before.TotalAlloc; used > 8<<20 {
		t.Errorf("a logged-out request for a long address used %d MB", used>>20)
	}
}

// between is the part of page from the first from to the next to after it.
func between(t *testing.T, page, from, to string) string {
	t.Helper()
	i := strings.Index(page, from)
	if i < 0 {
		t.Fatalf("no %q in:\n%s", from, page)
	}
	j := strings.Index(page[i:], to)
	if j < 0 {
		t.Fatalf("no %q after %q in:\n%s", to, from, page)
	}
	return page[i : i+j]
}

// A moved page's breadcrumbs and sidebar show where it is now, also when it
// is opened at its old path, so no link leads to the old folder, which is
// gone. Its history and its versions keep that place too: the folder, the
// page, then which part of it is shown.
func TestBreadcrumbsAndSidebarFollowWhereThePageIsNow(t *testing.T) {
	s := newSite(t)
	made := s.create("alice", core.NewPage{Path: "old/place/notes", Title: "Notes", Content: "Kept here."})
	if _, err := s.service.Move("alice", "old/place/notes", 1, "new/notes"); err != nil {
		t.Fatal(err)
	}
	session := s.login()
	for name, c := range map[string]struct {
		url  string
		here string // the last breadcrumb
		page bool   // the page itself is the last breadcrumb
	}{
		"old path": {"/web/page/old/place/notes", "Notes", true},
		"new path": {"/web/page/new/notes", "Notes", true},
		"history":  {"/web/history/" + made.ID, "History of &#34;Notes&#34;", false},
		"version":  {"/web/version/" + made.ID + "/1", "Version 1", false},
	} {
		page := s.get("GET", c.url, session).Body.String()
		crumbs := between(t, page, `<nav class="crumbs"`, "</nav>")
		wants := []string{`<a href="/web/">Home</a>`, `<a href="/web/browse/new">new</a>`, `<span class="here">` + c.here + `</span>`}
		if !c.page {
			wants = append(wants, `<a href="/web/page/new/notes">Notes</a>`)
		}
		for _, w := range wants {
			if !strings.Contains(crumbs, w) {
				t.Errorf("%s: breadcrumbs lack %s:\n%s", name, w, crumbs)
			}
		}
		if strings.Contains(page, "/web/browse/old") {
			t.Errorf("%s: a link to the old folder:\n%s", name, page)
		}
		side := between(t, page, `<aside class="sidebar">`, "</aside>")
		if !strings.Contains(side, `<a class="pill-link here" href="/web/page/new/notes">Notes</a>`) {
			t.Errorf("%s: the sidebar does not mark the page:\n%s", name, side)
		}
	}
}
