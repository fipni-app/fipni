package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func (s *site) postLogout(session, form string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest("POST", "/web/logout", strings.NewReader(form))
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

func pageCSRF(t *testing.T, page string) string {
	t.Helper()
	m := csrfField.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no CSRF token on the page:\n%s", page)
	}
	return m[1]
}

// A signed-in person can log out: the session is ended, the cookie is
// cleared, and replaying the old cookie no longer opens the page. GET is
// refused, and so is a POST without the session's CSRF token or from
// another site.
func TestLoggingOutEndsTheSession(t *testing.T) {
	s := newSite(t)
	session := s.login()
	page := s.get("GET", "/web/", session).Body.String()
	if !strings.Contains(page, `action="/web/logout"`) || !strings.Contains(page, ">Log out</button>") {
		t.Fatalf("the signed-in page has no Log out button:\n%s", page)
	}
	csrf := pageCSRF(t, page)

	if w := s.get("GET", "/web/logout", session); w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Errorf("GET logout: %d Allow %q", w.Code, w.Header().Get("Allow"))
	}
	want(t, s.get("GET", "/web/", session), http.StatusOK, "No pages here yet.")

	want(t, s.postLogout(session, ""), http.StatusForbidden, "still logged in")
	want(t, s.postLogout(session, url.Values{"csrf": {"00"}}.Encode()), http.StatusForbidden, "still logged in")
	want(t, s.get("GET", "/web/", session), http.StatusOK, "No pages here yet.")

	// A POST that another site made is refused, even with the right token.
	good := url.Values{"csrf": {csrf}}.Encode()
	for name, change := range map[string]func(*http.Request){
		"another origin":    func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
		"no origin at all":  func(r *http.Request) { r.Header.Del("Origin"); r.Header.Del("Sec-Fetch-Site") },
		"a cross-site POST": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
	} {
		if w := s.postLogout(session, good, change); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "still logged in") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	want(t, s.get("GET", "/web/", session), http.StatusOK, "No pages here yet.")

	w := s.postLogout(session, good)
	want(t, w, http.StatusOK, "You are logged out")
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "fipni_web" || cookies[0].Value != "" || cookies[0].MaxAge >= 0 || cookies[0].Path != "/web/" {
		t.Errorf("logout cookie: %+v", cookies)
	}
	want(t, s.get("GET", "/web/", session), http.StatusUnauthorized, "Log in first")
	want(t, s.postLogout(session, url.Values{"csrf": {csrf}}.Encode()), http.StatusUnauthorized, "Log in first")

	es := newSiteWith(t, "es", nil)
	in := es.login()
	body(t, es.get("GET", "/web/", in), http.StatusOK, []string{">Cerrar sesión</button>"})
	csrf = pageCSRF(t, es.get("GET", "/web/", in).Body.String())
	want(t, es.postLogout(in, url.Values{"csrf": {csrf}}.Encode()), http.StatusOK, "Has cerrado la sesión")
}
