package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/internal/web"
)

func (s *site) setupCode() string {
	s.t.Helper()
	code, _, err := core.NewWebSetupLink(s.store.Access, time.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	return code
}

// postSetup sends the setup form as a browser on this site would.
func (s *site) postSetup(code, name, password, again string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	form := url.Values{"code": {code}, "name": {name}, "password": {password}, "again": {again}}
	r := httptest.NewRequest("POST", web.SetupPath, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://example.com")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	for _, c := range change {
		c(r)
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

// The first-run setup page: a live code opens the form; saving it sets the
// name and password and logs this browser in; after that the page is gone
// for good, whatever the code.
func TestSetupPageOnce(t *testing.T) {
	s := newSite(t)
	code := s.setupCode()
	w := s.get("GET", web.SetupPath+"?code="+code, "")
	want(t, w, http.StatusOK, `<input type="hidden" name="code" value="`+code+`">`)
	want(t, w, http.StatusOK, "Welcome to Fipni")
	want(t, w, http.StatusOK, "Choose a name and a password")
	for _, bad := range []string{"", "?code=", "?code=fipni_login_" + strings.Repeat("0", 40), "?code=nonsense"} {
		want(t, s.get("GET", web.SetupPath+bad, ""), http.StatusForbidden, "That setup link is wrong, used or expired")
	}

	w = s.postSetup(code, "me", "a good long password", "a good long password")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != web.Prefix {
		t.Fatalf("setup: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	c := sessionCookie(w)
	if c == nil || !c.HttpOnly || c.Path != web.Prefix || c.Expires.Before(time.Now().Add(29*24*time.Hour)) {
		t.Fatalf("session cookie: %+v", c)
	}
	want(t, s.get("GET", "/web/", c.Value), http.StatusOK, "No pages here yet.")
	if sessions, _ := s.service.WebSessions(); len(sessions) != 1 || sessions[0].How != store.HowSetup {
		t.Errorf("sessions: %+v", sessions)
	}
	if w := s.postLogin("me", "a good long password", s.formToken()); w.Code != http.StatusSeeOther {
		t.Errorf("the password from setup does not log in: %d", w.Code)
	}

	// Gone for good: a new code, or the used one, finds nothing.
	other := s.setupCode()
	want(t, s.get("GET", web.SetupPath+"?code="+other, ""), http.StatusNotFound, "There is nothing here")
	want(t, s.get("GET", web.SetupPath+"?code="+code, ""), http.StatusNotFound, "There is nothing here")
	want(t, s.postSetup(other, "intruder", "another long password", "another long password"), http.StatusNotFound, "There is nothing here")
	if w := s.postLogin("intruder", "another long password", s.formToken()); w.Code == http.StatusSeeOther {
		t.Error("a second setup set a password")
	}
}

// A setup that fails, for two passwords that differ, a short one, a bad
// name or a form from another site, saves nothing and uses up nothing.
func TestSetupPageRefused(t *testing.T) {
	s := newSite(t)
	code := s.setupCode()
	for name, c := range map[string]struct {
		w      *httptest.ResponseRecorder
		status int
		text   string
	}{
		"two that differ": {s.postSetup(code, "me", "a good long password", "a good long passwore"), http.StatusBadRequest, "The two passwords are not the same"},
		"short":           {s.postSetup(code, "me", "short", "short"), http.StatusBadRequest, "at least 10 characters"},
		"bad name":        {s.postSetup(code, " me", "a good long password", "a good long password"), http.StatusBadRequest, "no spaces at either end"},
		"another site": {s.postSetup(code, "me", "a good long password", "a good long password", func(r *http.Request) {
			r.Header.Set("Origin", "https://evil.example")
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		}), http.StatusForbidden, "the form came from another page"},
		"no code":    {s.postSetup("", "me", "a good long password", "a good long password"), http.StatusForbidden, "wrong, used or expired"},
		"wrong code": {s.postSetup("fipni_login_"+strings.Repeat("1", 40), "me", "a good long password", "a good long password"), http.StatusForbidden, "wrong, used or expired"},
	} {
		want(t, c.w, c.status, c.text)
		if sessionCookie(c.w) != nil {
			t.Errorf("%s: a session cookie", name)
		}
		if strings.Contains(c.w.Body.String(), "a good long password") {
			t.Errorf("%s: the password was put back in the page", name)
		}
	}
	if set, _ := s.service.WebPasswordSet(); set {
		t.Fatal("a refused setup set a password")
	}
	if w := s.postSetup(code, "me", "a good long password", "a good long password"); w.Code != http.StatusSeeOther {
		t.Fatalf("the code was used up by a refused setup: %d", w.Code)
	}
}

// A link from "fipni web" opens the setup page too, while no password is
// set, and its code works once, at either page.
func TestSetupWithALoginLink(t *testing.T) {
	s := newSite(t)
	link := s.link(time.Now())
	code := strings.TrimPrefix(link, web.LoginPath+"?code=")
	want(t, s.get("GET", web.SetupPath+"?code="+code, ""), http.StatusOK, "Choose a name and a password")
	if w := s.get("GET", link, ""); w.Code != http.StatusSeeOther {
		t.Fatalf("login with the link: %d", w.Code)
	}
	want(t, s.get("GET", web.SetupPath+"?code="+code, ""), http.StatusForbidden, "wrong, used or expired")

	es := newSiteWith(t, "es", nil)
	esSetup := es.get("GET", web.SetupPath+"?code="+es.setupCode(), "")
	want(t, esSetup, http.StatusOK, "Bienvenido a Fipni")
	want(t, esSetup, http.StatusOK, "Elige un nombre y una contraseña")
}
