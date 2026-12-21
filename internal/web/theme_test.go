package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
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
// and the next page is marked so CSS can follow it. With no cookie, or one
// that is not light or dark, the page follows the browser. GET is refused, so
// are a bad CSRF token, a POST from another site and any other look, and next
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
	// A POST that another site made is refused, even with the right token.
	good := url.Values{"csrf": {csrf}, "to": {"dark"}, "next": {"/web/"}}.Encode()
	for name, change := range map[string]func(*http.Request){
		"another origin":    func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
		"no origin at all":  func(r *http.Request) { r.Header.Del("Origin"); r.Header.Del("Sec-Fetch-Site") },
		"a cross-site POST": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
	} {
		w := s.postTheme(session, good, change)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "look was not changed") || themeCookie(w) != nil {
			t.Errorf("%s: %d %+v", name, w.Code, themeCookie(w))
		}
	}
	// Only light or dark is stored.
	for _, to := range []string{"", "purple", "dark\"><script>"} {
		w := s.postTheme(session, url.Values{"csrf": {csrf}, "to": {to}, "next": {"/web/"}}.Encode())
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "look was not changed") || themeCookie(w) != nil {
			t.Errorf("to %q: %d %+v", to, w.Code, themeCookie(w))
		}
	}
	if strings.Contains(s.get("GET", "/web/", session).Body.String(), `data-theme=`) {
		t.Fatal("a refused toggle changed the look")
	}
	// A theme cookie that holds anything else is ignored: the page follows
	// the browser, and the value never reaches the page.
	for _, value := range []string{"purple", "dark\"><script>", "Dark"} {
		page := s.get("GET", "/web/", session, func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: "fipni_theme", Value: value})
		}).Body.String()
		if strings.Contains(page, `data-theme=`) || strings.Contains(page, "purple") {
			t.Errorf("theme cookie %q reached the page", value)
		}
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

// Reading a page in a folder within a folder: the sidebar opens every folder
// on the way to it and leaves the others closed, and the breadcrumbs name each
// of those folders, then the page.
func TestTheSidebarOpensTheWayToThePage(t *testing.T) {
	s := newSite(t)
	session := s.login()
	s.create("alice", core.NewPage{Path: "guides/setup/first-steps", Title: "First steps", Content: "Start here."})
	s.create("alice", core.NewPage{Path: "projects/roadmap", Title: "Roadmap", Content: "Next."})
	page := s.get("GET", "/web/page/guides/setup/first-steps", session).Body.String()
	for _, want := range []string{
		"<details open>\n<summary><a class=\"pill-link\" href=\"/web/browse/guides\">guides</a>",
		"<details open>\n<summary><a class=\"pill-link\" href=\"/web/browse/guides/setup\">setup</a>",
		"<details>\n<summary><a class=\"pill-link\" href=\"/web/browse/projects\">projects</a>",
		`<nav class="crumbs" aria-label="Home"><a href="/web/">Home</a> <span class="sep">/</span> ` +
			`<a href="/web/browse/guides">guides</a> <span class="sep">/</span> ` +
			`<a href="/web/browse/guides/setup">setup</a> <span class="sep">/</span> <span class="here">First steps</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q in:\n%s", want, page)
		}
	}

	// Browsing a folder opens it too, and marks it as where you are.
	folder := s.get("GET", "/web/browse/projects", session).Body.String()
	for _, want := range []string{
		"<details open>\n<summary><a class=\"pill-link here\" href=\"/web/browse/projects\">projects</a>",
		"<details>\n<summary><a class=\"pill-link\" href=\"/web/browse/guides\">guides</a>",
	} {
		if !strings.Contains(folder, want) {
			t.Errorf("missing %q in:\n%s", want, folder)
		}
	}
}

// The theme button never sends the browser back to an address that only
// takes a POST, where it would get "not allowed": a page that says a POST was
// refused has a way back to a page it can show. Dismiss goes back to the
// health page, Log out and the theme button to the top.
func TestTheThemeButtonNeverGoesBackToAPostOnlyAddress(t *testing.T) {
	s := newSite(t)
	session := s.login()
	csrf := pageCSRF(t, s.get("GET", "/web/", session).Body.String())
	nextOn := func(page string) string {
		t.Helper()
		m := regexp.MustCompile(`name="next" value="([^"]*)"`).FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("no way back on the page:\n%s", page)
		}
		return m[1]
	}
	bad := url.Values{"csrf": {"00"}}.Encode()
	for name, c := range map[string]struct {
		w    *httptest.ResponseRecorder
		want string
	}{
		"refused dismiss": {s.postDismiss(session, bad), "/web/health"},
		"refused theme":   {s.postTheme(session, bad), "/web/"},
		"refused logout":  {s.postLogout(session, bad), "/web/"},
	} {
		if c.w.Code != http.StatusForbidden {
			t.Fatalf("%s: %d", name, c.w.Code)
		}
		if got := nextOn(c.w.Body.String()); got != c.want {
			t.Errorf("%s: the theme button goes back to %q, want %q", name, got, c.want)
		}
	}
	for next, want := range map[string]string{
		"/web/health/dismiss": "/web/health",
		"/web/theme":          "/web/",
		"/web/logout?x=1":     "/web/",
		"/web/./logout":       "/web/",
		"/web/health":         "/web/health",
	} {
		w := s.postTheme(session, url.Values{"csrf": {csrf}, "to": {"dark"}, "next": {next}}.Encode())
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != want {
			t.Errorf("next %q: %d to %q, want %q", next, w.Code, w.Header().Get("Location"), want)
		}
	}
}
