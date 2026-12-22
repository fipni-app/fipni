package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func (s *site) postDevices(path, session string, form url.Values, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, devicesRequest(path, session, form, change...))
	return w
}

func devicesRequest(path, session string, form url.Values, change ...func(*http.Request)) *http.Request {
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://example.com")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if session != "" {
		r.AddCookie(&http.Cookie{Name: "fipni_web", Value: session})
	}
	for _, c := range change {
		c(r)
	}
	return r
}

// passwordSession logs in with the password, as a browser from an address.
func (s *site) passwordSession(address string) string {
	s.t.Helper()
	w := s.postLogin("me", "a good long password", s.formToken(), from(address))
	c := sessionCookie(w)
	if c == nil {
		s.t.Fatalf("login from %s: %d", address, w.Code)
	}
	return c.Value
}

func (s *site) live(session string) bool {
	s.t.Helper()
	_, ok, err := s.service.WebSession(session)
	if err != nil {
		s.t.Fatal(err)
	}
	return ok
}

// The list shows every browser logged in, with its device, address, how it
// logged in and when, marks this one, and is in the menu. Only a logged-in
// browser sees it.
func TestSignedInDevicesList(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	mine := s.passwordSession("192.0.2.30:1000")
	s.login() // a link, from another browser with no User-Agent
	w := s.get("GET", "/web/devices", mine)
	want(t, w, http.StatusOK, "Firefox on Linux <strong>(this device)</strong>")
	page := w.Body.String()
	for _, text := range []string{"192.0.2.30", "Unknown browser</td>", ">password</td>", ">one-time link</td>",
		`action="/web/devices/revoke"`, `action="/web/devices/logout-all"`, `<a href="/web/devices">Signed-in devices</a>`} {
		if !strings.Contains(page, text) {
			t.Errorf("the list has no %q:\n%s", text, page)
		}
	}
	if strings.Count(page, "(this device)") != 1 || strings.Count(page, `name="id"`) != 2 {
		t.Errorf("rows:\n%s", page)
	}
	if strings.Contains(page, "fipni_session_") {
		t.Error("the list shows a session token")
	}
	want(t, s.get("GET", "/web/devices", ""), http.StatusUnauthorized, "Log in first")

	es := newSiteWith(t, "es", nil)
	es.setPassword("me", "a good long password")
	want(t, es.get("GET", "/web/devices", es.passwordSession("192.0.2.31:1")), http.StatusOK, "Firefox en Linux <strong>(este dispositivo)</strong>")
}

// A browser that logs in again, by link or by password, is on the list once:
// its new session takes the place of the one it had. Another browser stays
// logged in, and so does this one when its login is refused.
func TestLoggingInAgainEndsTheOldSession(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	other := s.passwordSession("192.0.2.35:1")
	mine := s.passwordSession("192.0.2.36:1")
	has := func(session string) func(*http.Request) {
		return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "fipni_web", Value: session}) }
	}
	logins := map[string]func(session string) *httptest.ResponseRecorder{
		"link": func(session string) *httptest.ResponseRecorder { return s.get("GET", s.link(time.Now()), session) },
		"password": func(session string) *httptest.ResponseRecorder {
			return s.postLogin("me", "a good long password", s.formToken(), has(session))
		},
	}
	for how, login := range logins {
		c := sessionCookie(login(mine))
		if c == nil || c.Value == mine {
			t.Fatalf("%s: no new session: %v", how, c)
		}
		if s.live(mine) {
			t.Errorf("%s: the browser's old session is still open", how)
		}
		mine = c.Value
		if !s.live(mine) || !s.live(other) {
			t.Errorf("%s: the new session or another browser's ended", how)
		}
	}
	want(t, s.postLogin("me", "a wrong password", s.formToken(), has(mine)), http.StatusUnauthorized, "Wrong name or password")
	want(t, s.get("GET", "/web/login?code=wrong", mine), http.StatusForbidden, "wrong, used or expired")
	if !s.live(mine) {
		t.Error("a refused login ended the session the browser had")
	}
	if sessions, err := s.service.WebSessions(); err != nil || len(sessions) != 2 {
		t.Errorf("%d browsers on the list, want 2: %v", len(sessions), err)
	}
}

// Revoke logs one other browser out at once; the list comes back. Revoking
// this browser is a log out, and clears its cookie.
func TestRevokeOneDevice(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	mine, other := s.passwordSession("192.0.2.40:1"), s.passwordSession("192.0.2.41:1")
	csrf := pageCSRF(t, s.get("GET", "/web/devices", mine).Body.String())
	sessions, _ := s.service.WebSessions()
	ids := map[string]int64{}
	for _, x := range sessions {
		ids[x.Address] = x.ID
	}
	w := s.postDevices("/web/devices/revoke", mine, url.Values{"csrf": {csrf}, "id": {fmt.Sprint(ids["192.0.2.41"])}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/web/devices" {
		t.Fatalf("revoke: %d %v", w.Code, w.Header())
	}
	if s.live(other) || !s.live(mine) {
		t.Fatal("revoke ended the wrong session")
	}
	want(t, s.get("GET", "/web/", other), http.StatusUnauthorized, "Log in first")

	w = s.postDevices("/web/devices/revoke", mine, url.Values{"csrf": {csrf}, "id": {fmt.Sprint(ids["192.0.2.40"])}})
	want(t, w, http.StatusOK, "You are logged out")
	if s.live(mine) {
		t.Fatal("revoking this device left it logged in")
	}
	cleared := false
	for _, c := range w.Result().Cookies() {
		cleared = cleared || (c.Name == "fipni_web" && c.MaxAge < 0)
	}
	if !cleared {
		t.Error("revoking this device did not clear its cookie")
	}
}

// Log out all devices ends every session, this one's too.
func TestLogOutAllDevices(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	sessions := []string{s.passwordSession("192.0.2.50:1"), s.passwordSession("192.0.2.51:1"), s.login()}
	csrf := pageCSRF(t, s.get("GET", "/web/devices", sessions[0]).Body.String())
	w := s.postDevices("/web/devices/logout-all", sessions[0], url.Values{"csrf": {csrf}})
	want(t, w, http.StatusOK, "Every browser is logged out, this one too: 3 session(s) ended.")
	cleared := false
	for _, c := range w.Result().Cookies() {
		cleared = cleared || (c.Name == "fipni_web" && c.MaxAge < 0)
	}
	if !cleared {
		t.Error("log out all did not clear this browser's cookie")
	}
	for i, session := range sessions {
		if s.live(session) {
			t.Errorf("session %d outlived log out all", i)
		}
	}
	if left, _ := s.service.WebSessions(); len(left) != 0 {
		t.Errorf("left: %+v", left)
	}
}

// Revoke and Log out all are refused, changing nothing, by GET, without a
// login, without the session's CSRF token, from another site, or with a
// number that is not one.
func TestDeviceChangesRefused(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	mine, other := s.passwordSession("192.0.2.60:1"), s.passwordSession("192.0.2.61:1")
	csrf := pageCSRF(t, s.get("GET", "/web/devices", mine).Body.String())
	sessions, _ := s.service.WebSessions()
	id := fmt.Sprint(sessions[0].ID)
	crossSite := func(r *http.Request) {
		r.Header.Set("Origin", "https://evil.example")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}
	for _, path := range []string{"/web/devices/revoke", "/web/devices/logout-all"} {
		if w := s.get("GET", path, mine); w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
			t.Errorf("GET %s: %d %q", path, w.Code, w.Header().Get("Allow"))
		}
		want(t, s.postDevices(path, "", url.Values{"csrf": {csrf}, "id": {id}}), http.StatusUnauthorized, "Log in first")
		want(t, s.postDevices(path, mine, url.Values{"id": {id}}), http.StatusForbidden, "Nothing was changed")
		want(t, s.postDevices(path, mine, url.Values{"csrf": {strings.Repeat("0", 64)}, "id": {id}}), http.StatusForbidden, "Nothing was changed")
		want(t, s.postDevices(path, other, url.Values{"csrf": {csrf}, "id": {id}}), http.StatusForbidden, "Nothing was changed")
		want(t, s.postDevices(path, mine, url.Values{"csrf": {csrf}, "id": {id}}, crossSite), http.StatusForbidden, "Nothing was changed")
	}
	for _, bad := range []string{"", "x", "0", "-1", "1.5"} {
		want(t, s.postDevices("/web/devices/revoke", mine, url.Values{"csrf": {csrf}, "id": {bad}}), http.StatusBadRequest, "Nothing was changed")
	}
	if !s.live(mine) || !s.live(other) {
		t.Fatal("a refused change logged a browser out")
	}
}

// The health page lists recent web logins, newest first: who, from where,
// how and how it ended. A wrong name is never shown as typed.
func TestHealthShowsRecentLogins(t *testing.T) {
	s := newSite(t)
	session := s.login()
	want(t, s.get("GET", "/web/health", session), http.StatusOK, "Recent web logins")
	s.setPassword("me", "a good long password")
	token := s.formToken()
	s.postLogin("my secret typed as a name", "a good long password", token, from("192.0.2.70:1"))
	mine := s.passwordSession("192.0.2.73:1")
	s.postLogin("me", "a wrong password", token, from("192.0.2.71:1"))
	for range 4 {
		s.postLogin("me", "a wrong password", token, from("192.0.2.72:1"))
	}
	// Five wrong for the name: the right password is refused now.
	want(t, s.postLogin("me", "a good long password", token, from("192.0.2.74:1")), http.StatusTooManyRequests, "Too many wrong tries")
	page := s.get("GET", "/web/health", mine).Body.String()
	for _, text := range []string{"The newest 9 tries to log in to this web page, newest first; Fipni keeps the last 50 that worked and the last 50 that did not.",
		"(another name)", "192.0.2.70", "192.0.2.71", "192.0.2.73", "wrong name or password", "refused: locked out",
		`<span class="good">logged in</span>`, ">one-time link</td>", ">password</td>"} {
		if !strings.Contains(page, text) {
			t.Errorf("the health page has no %q", text)
		}
	}
	if strings.Contains(page, "my secret typed as a name") {
		t.Error("a wrong name is shown as typed")
	}
	if !(strings.Index(page, "192.0.2.74") < strings.Index(page, "192.0.2.73") && strings.Index(page, "192.0.2.73") < strings.Index(page, "192.0.2.70")) {
		t.Error("not newest first")
	}

	es := newSiteWith(t, "es", nil)
	want(t, es.get("GET", "/web/health", es.login()), http.StatusOK, "Entradas recientes a la página web")
}
