package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The page tells browsers "same-origin", never "no-referrer": under
// "no-referrer" a real browser sends "Origin: null" with the page's own
// forms, and Dismiss, Log out and the theme button were all refused.
func TestThePageKeepsItsOriginOnItsOwnForms(t *testing.T) {
	s := newSite(t)
	w := s.get("GET", "/web/", s.login())
	if got := w.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Errorf("Referrer-Policy = %q", got)
	}
	page := w.Body.String()
	if !strings.Contains(page, `<meta name="referrer" content="same-origin">`) || strings.Contains(page, "no-referrer") {
		t.Errorf("the page's own referrer setting:\n%s", page)
	}
}

// "Origin: null" with the browser's own "Sec-Fetch-Site: same-origin" is this
// site's form, from a page served before the policy changed: each button
// works. "Origin: null" with anything else is refused, as another site's.
func TestPostButtonsTakeANullOriginOnlyFromThisSite(t *testing.T) {
	null := func(site string) func(*http.Request) {
		return func(r *http.Request) {
			r.Header.Set("Origin", "null")
			if site == "" {
				r.Header.Del("Sec-Fetch-Site")
			} else {
				r.Header.Set("Sec-Fetch-Site", site)
			}
		}
	}
	refused := []string{"", "cross-site", "same-site", "none"}

	s := newSite(t)
	tidyPages(s)
	session := s.login()
	report, err := s.service.PersonHealth(time.Now())
	if err != nil || len(report.Tidy.NearCopies) != 1 {
		t.Fatalf("near copies: %+v %v", report.Tidy.NearCopies, err)
	}
	near := report.Tidy.NearCopies[0]
	csrf := pageCSRF(t, s.get("GET", "/web/health", session).Body.String())

	dismiss := url.Values{"csrf": {csrf}, "code": {near.Code()}, "kind": {near.Kind()}, "target": {near.About()}}.Encode()
	for _, site := range refused {
		want(t, s.postDismiss(session, dismiss, null(site)), http.StatusForbidden, "was not dismissed")
	}
	if w := s.postDismiss(session, dismiss, null("same-origin")); w.Code != http.StatusSeeOther {
		t.Errorf("dismiss with Origin null from this site: %d %s", w.Code, w.Body)
	}

	theme := url.Values{"csrf": {csrf}, "to": {"dark"}, "next": {"/web/"}}.Encode()
	for _, site := range refused {
		if w := s.postTheme(session, theme, null(site)); w.Code != http.StatusForbidden || themeCookie(w) != nil {
			t.Errorf("theme, Origin null, Sec-Fetch-Site %q: %d", site, w.Code)
		}
	}
	if w := s.postTheme(session, theme, null("same-origin")); w.Code != http.StatusSeeOther || themeCookie(w) == nil {
		t.Errorf("theme with Origin null from this site: %d %s", w.Code, w.Body)
	}

	logout := url.Values{"csrf": {csrf}}.Encode()
	for _, site := range refused {
		want(t, s.postLogout(session, logout, null(site)), http.StatusForbidden, "still logged in")
	}
	want(t, s.postLogout(session, logout, null("same-origin")), http.StatusOK, "You are logged out")
	want(t, s.get("GET", "/web/", session), http.StatusUnauthorized, "Log in first")
}
