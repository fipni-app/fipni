package web_test

import (
	"net/http"
	"runtime"
	"strings"
	"testing"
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
