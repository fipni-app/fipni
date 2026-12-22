package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

const newPassword = "another good password"

func (s *site) changePassword(session, name, now, new, again string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.postDevices("/web/settings/password", session, url.Values{"csrf": {s.csrf(session)}, "web_name": {name},
		"password": {now}, "new": {new}, "again": {again}}, change...)
}

// With the password there is, the person changes it on the Settings page: this
// browser goes on with a new session, every other one is out, links not opened
// yet stop working, and only the new password lets anyone in.
func TestChangeTheWebPassword(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session, other := s.passwordSession("192.0.2.30:1000"), s.passwordSession("192.0.2.31:1000")
	link := s.link(s.store.Now())
	want(t, s.get("GET", "/web/settings", session), http.StatusOK, `name="web_name" value="me"`)

	w := s.changePassword(session, "you", goodPassword, newPassword, newPassword)
	s.saved(w, sessionCookie(w).Value, "Every other browser is logged out")
	if s.live(session) || s.live(other) || !s.live(sessionCookie(w).Value) {
		t.Error("the old sessions should be over and the new one live")
	}
	want(t, s.get("GET", link, ""), http.StatusForbidden, "")
	want(t, s.postLogin("you", goodPassword, s.formToken()), http.StatusUnauthorized, "Wrong name or password")
	if w := s.postLogin("you", newPassword, s.formToken()); w.Code != http.StatusSeeOther {
		t.Errorf("the new password: %d", w.Code)
	}
	log, err := s.store.Activity("", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range log {
		if e.Action == "web_password_changed" {
			if e.Agent != store.Person || e.Detail != "" {
				t.Errorf("the log says too much: %+v", e)
			}
			return
		}
	}
	t.Error("not in the activity log")
}

// Refused, with nothing changed: without the password there is, with a wrong one,
// a new one that is too short or typed differently, a bad name, from another site.
func TestTheWebPasswordIsNotChanged(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	want(t, s.changePassword(session, "me", "", newPassword, newPassword), http.StatusForbidden, "asks for the web password")
	body(t, s.changePassword(session, "typed", "wrong one", newPassword, newPassword), http.StatusForbidden,
		[]string{"wrong web password", `name="web_name" value="typed"`}, "wrong one", newPassword)
	want(t, s.changePassword(session, "me", goodPassword, "short", "short"), http.StatusBadRequest, "10")
	want(t, s.changePassword(session, "me", goodPassword, newPassword, newPassword+"x"), http.StatusBadRequest, "not the same")
	want(t, s.changePassword(session, " ", goodPassword, newPassword, newPassword), http.StatusBadRequest, "Nothing was changed")
	want(t, s.changePassword(session, "me", goodPassword, newPassword, newPassword,
		func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }), http.StatusForbidden, "Nothing was changed")
	want(t, s.get("GET", "/web/settings/password", session), http.StatusMethodNotAllowed, "only shows")
	if !s.live(session) {
		t.Error("logged out by a refused change")
	}
	if w := s.postLogin("me", goodPassword, s.formToken()); w.Code != http.StatusSeeOther {
		t.Errorf("the password changed: %d", w.Code)
	}
}

// With none set, a browser fresh from a one-time link chooses the first one; an
// older one cannot.
func TestChooseTheFirstWebPassword(t *testing.T) {
	s := newSite(t)
	session := s.login()
	want(t, s.get("GET", "/web/settings", session), http.StatusOK, "The login page has no password yet")
	s.agedBy(core.WebLinkLife + 1)
	want(t, s.changePassword(session, "me", "", newPassword, newPassword), http.StatusForbidden, "none is set")
	session = s.login()
	w := s.changePassword(session, "me", "", newPassword, newPassword)
	s.saved(w, sessionCookie(w).Value, "The name and password are saved")
	if w := s.postLogin("me", newPassword, s.formToken()); w.Code != http.StatusSeeOther {
		t.Errorf("the new password: %d", w.Code)
	}
}

// If this browser was logged out while its change was on the way (the person
// changed the password elsewhere, say), the change is not made.
func TestALoggedOutBrowserChangesNoPassword(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	client := core.WebClient{Session: session}
	mine, _, err := s.service.WebSession(session)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.ChangeWebAdmin("me", "a hash", store.WebProof{Session: "gone"}, store.NewSession{TokenHash: "x", How: mine.How}); err != store.ErrWebSessionOver {
		t.Errorf("a session that is over: %v", err)
	}
	proof, err := s.service.WebConfirm(goodPassword, client)
	if err != nil {
		t.Fatal(err)
	}
	s.setPassword("me", newPassword)
	if _, _, err := s.service.WebChangePassword("me", goodPassword, proof, client); err != store.ErrWebSessionOver {
		t.Errorf("after the password changed elsewhere: %v", err)
	}
	if w := s.postLogin("me", newPassword, s.formToken()); w.Code != http.StatusSeeOther {
		t.Errorf("the password set elsewhere: %d", w.Code)
	}
}

// The first-run setup page logs out every browser that came in while there was no
// password: a link was all they had needed. So none of them can go on to choose
// another one.
func TestTheSetupPageLogsOutEarlierBrowsers(t *testing.T) {
	s := newSite(t)
	early := s.login()
	csrf := s.csrf(early)
	if !s.live(early) {
		t.Fatal("not logged in")
	}
	w := s.postSetup(s.setupCode(), "me", goodPassword, goodPassword)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("setup: %d", w.Code)
	}
	if s.live(early) || !s.live(sessionCookie(w).Value) {
		t.Error("the earlier browser should be out and the new one in")
	}
	want(t, s.postDevices("/web/settings/password", early, url.Values{"csrf": {csrf}, "web_name": {"early"},
		"new": {newPassword}, "again": {newPassword}}), http.StatusUnauthorized, "Log in first")
	if w := s.postLogin("me", goodPassword, s.formToken()); w.Code != http.StatusSeeOther {
		t.Errorf("the password from the setup page: %d", w.Code)
	}
}
