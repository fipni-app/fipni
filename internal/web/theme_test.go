package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
)

func (s *site) postTheme(session, form string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest("POST", "/web/theme", strings.NewReader(form))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Host = "example.com"
	r.Header.Set("Origin", "http://example.com")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if session != "" {
		r.AddCookie(&http.Cookie{Name: "fipni_web", Value: session})
	}
	for _, c := range change {
		c(r)
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func themeCookie(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == "fipni_theme" {
			return c
		}
	}
	return nil
}

// A signed-in person can choose a light or dark look. The choice is a cookie,
// and the next page is marked so CSS can follow it. With no cookie the page
// follows the browser. GET is refused, a bad CSRF token is refused, and next
// never leaves this site.
func TestTheThemeToggleSetsACookie(t *testing.T) {
	s := newSite(t)
	session := s.login()
	page := s.get("GET", "/web/", session).Body.String()
	if strings.Contains(page, `data-theme=`) {
		t.Fatalf("with no cookie the page should follow the browser:\n%s", page)
	}
	if !strings.Contains(page, `action="/web/theme"`) || !strings.Contains(page, `aria-label="Use dark theme"`) {
		t.Fatalf("the signed-in page has no theme button:\n%s", page)
	}
	csrf := pageCSRF(t, page)

	if w := s.get("GET", "/web/theme", session); w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Errorf("GET theme: %d Allow %q", w.Code, w.Header().Get("Allow"))
	}

	want(t, s.postTheme(session, ""), http.StatusForbidden, "look was not changed")
	want(t, s.postTheme(session, url.Values{"csrf": {"00"}, "to": {"dark"}, "next": {"/web/"}}.Encode()), http.StatusForbidden, "look was not changed")
	if strings.Contains(s.get("GET", "/web/", session).Body.String(), `data-theme=`) {
		t.Fatal("a refused toggle changed the look")
	}

	w := s.postTheme(session, url.Values{"csrf": {csrf}, "to": {"dark"}, "next": {"/web/health"}}.Encode())
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/web/health" {
		t.Fatalf("toggle: %d to %q", w.Code, w.Header().Get("Location"))
	}
	c := themeCookie(w)
	if c == nil || c.Value != "dark" || c.Path != "/" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure {
		t.Errorf("theme cookie: %+v", c)
	}

	dark := s.get("GET", "/web/", session, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "fipni_theme", Value: "dark"})
	})
	body(t, dark, http.StatusOK, []string{`data-theme="dark"`, `aria-label="Use light theme"`})

	w = s.postTheme(session, url.Values{"csrf": {csrf}, "to": {"light"}, "next": {"/web/"}}.Encode())
	if w.Code != http.StatusSeeOther || themeCookie(w) == nil || themeCookie(w).Value != "light" {
		t.Fatalf("to light: %d %+v", w.Code, themeCookie(w))
	}
	light := s.get("GET", "/web/", session, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "fipni_theme", Value: "light"})
	})
	body(t, light, http.StatusOK, []string{`data-theme="light"`})

	for _, next := range []string{"//evil.example", "https://evil.example", "/\\evil.example", "https://evil.example/web/"} {
		w := s.postTheme(session, url.Values{"csrf": {csrf}, "to": {"dark"}, "next": {next}}.Encode())
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/web/" {
			t.Errorf("next %q: %d to %q", next, w.Code, w.Header().Get("Location"))
		}
	}

	es := newSiteWith(t, "es", nil)
	in := es.login()
	body(t, es.get("GET", "/web/", in), http.StatusOK, []string{`aria-label="Usar el tema oscuro"`, ">Explorar</a>"})
}

// The folder tree in the sidebar lists live folders and pages, and marks the
// one being read.
func TestTheSidebarListsFoldersAndPages(t *testing.T) {
	s := newSite(t)
	session := s.login()
	s.create("alice", core.NewPage{Path: "guides/getting-started", Title: "Getting started", Content: "Start here."})
	s.create("alice", core.NewPage{Path: "projects/roadmap", Title: "Roadmap", Content: "Next."})
	page := s.get("GET", "/web/page/guides/getting-started", session).Body.String()
	for _, want := range []string{
		`href="/web/browse/guides"`,
		`href="/web/page/guides/getting-started"`,
		`href="/web/browse/projects"`,
		`class="pill-link here" href="/web/page/guides/getting-started"`,
		`Home</a>`,
		`Getting started</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q in:\n%s", want, page)
		}
	}
}
