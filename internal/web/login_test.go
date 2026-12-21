package web_test

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/internal/web"
)

const firefox = "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0"

func (s *site) setPassword(name, password string) {
	s.t.Helper()
	if _, err := core.SetWebPassword(s.store.Access, name, password); err != nil {
		s.t.Fatal(err)
	}
}

// formToken opens the login page and returns the form's CSRF token, which is
// both in the cookie and in the form.
func (s *site) formToken(change ...func(*http.Request)) string {
	s.t.Helper()
	w := s.get("GET", web.LoginPath, "", change...)
	if w.Code != http.StatusOK {
		s.t.Fatalf("login page: %d", w.Code)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == web.LoginCookie {
			if !strings.Contains(w.Body.String(), `name="csrf" value="`+c.Value+`"`) {
				s.t.Fatalf("the form does not carry the cookie's token:\n%s", w.Body)
			}
			return c.Value
		}
	}
	s.t.Fatalf("no form token: %v", w.Result().Cookies())
	return ""
}

// postLogin sends the login form as a browser on this site would: Origin
// is the site, with the token in the cookie and in the form.
func (s *site) postLogin(name, password, token string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	form := url.Values{"name": {name}, "password": {password}, "csrf": {token}}
	r := httptest.NewRequest("POST", web.LoginPath, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://example.com")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("User-Agent", firefox)
	r.AddCookie(&http.Cookie{Name: web.LoginCookie, Value: token})
	for _, c := range change {
		c(r)
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func sessionCookie(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == web.CookieName && c.Value != "" {
			return c
		}
	}
	return nil
}

func from(addr string) func(*http.Request) { return func(r *http.Request) { r.RemoteAddr = addr } }

// With no password set, the login page says how to set one, and has no form.
// With one, it has the form, the hint for a forgotten password, and a form
// token in a cookie that only the login page gets and no script can read.
func TestLoginPage(t *testing.T) {
	s := newSite(t)
	w := s.get("GET", web.LoginPath, "")
	want(t, w, http.StatusOK, "has no password yet")
	if strings.Contains(w.Body.String(), "<form class=\"login\"") || len(w.Result().Cookies()) != 0 {
		t.Errorf("a form with no password set:\n%s", w.Body)
	}
	s.setPassword("me", "a good long password")
	w = s.get("GET", web.LoginPath, "")
	want(t, w, http.StatusOK, `<form class="login" method="post" action="/web/login">`)
	want(t, w, http.StatusOK, "Forgot the password?")
	want(t, w, http.StatusOK, "fipni web password")
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != web.LoginCookie || cookies[0].Path != web.LoginPath || !cookies[0].HttpOnly ||
		cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Secure || len(cookies[0].Value) != 64 {
		t.Errorf("form cookie: %+v", cookies)
	}
	if secure := s.get("GET", web.LoginPath, "", func(r *http.Request) { r.TLS = &tls.ConnectionState{} }); !secure.Result().Cookies()[0].Secure {
		t.Error("the form cookie is not Secure over the encrypted address")
	}

	es := newSiteWith(t, "es", nil)
	want(t, es.get("GET", web.LoginPath, ""), http.StatusOK, "aún no tiene contraseña")
	es.setPassword("yo", "una contraseña larga")
	w = es.get("GET", web.LoginPath, "")
	want(t, w, http.StatusOK, "¿Olvidaste la contraseña?")
	want(t, w, http.StatusOK, "Contraseña")

	// A browser already logged in goes on to the web page.
	session := s.login()
	if w := s.get("GET", web.LoginPath, session); w.Code != http.StatusSeeOther || w.Header().Get("Location") != web.Prefix {
		t.Errorf("logged in: %d %v", w.Code, w.Header())
	}
	// A page that needs a login links to the login page.
	want(t, s.get("GET", "/web/health", ""), http.StatusUnauthorized, `<a href="/web/login">Go to the login page</a>`)
}

// The right name and password log in for 30 days: the cookie is like the
// link's, the form's token is cleared, and the session knows the browser.
func TestPasswordLogin(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	w := s.postLogin("me", "a good long password", s.formToken())
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != web.Prefix {
		t.Fatalf("login: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	c := sessionCookie(w)
	if c == nil || c.Path != web.Prefix || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure ||
		c.Expires.Before(time.Now().Add(29*24*time.Hour)) || c.Expires.After(time.Now().Add(31*24*time.Hour)) {
		t.Fatalf("session cookie: %+v", c)
	}
	cleared := false
	for _, k := range w.Result().Cookies() {
		cleared = cleared || (k.Name == web.LoginCookie && k.MaxAge < 0)
	}
	if !cleared {
		t.Error("the form's token is not cleared")
	}
	want(t, s.get("GET", "/web/", c.Value), http.StatusOK, "No pages here yet.")
	sessions, err := s.service.WebSessions()
	if err != nil || len(sessions) != 1 || sessions[0].Browser != "Firefox" || sessions[0].System != "Linux" ||
		sessions[0].Address != "192.0.2.1" || sessions[0].How != store.HowPassword {
		t.Errorf("sessions: %+v %v", sessions, err)
	}
	// Over the encrypted address, the cookie is never sent without encryption.
	secure := s.postLogin("me", "a good long password", s.formToken(), func(r *http.Request) {
		r.TLS = &tls.ConnectionState{}
		r.Header.Set("Origin", "https://example.com")
	})
	if c := sessionCookie(secure); c == nil || !c.Secure {
		t.Errorf("over the encrypted address: %+v", c)
	}
}

// A wrong password or name, a form from another site, and a form without
// its token are all refused, and start no session.
func TestPasswordLoginRefused(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	token := s.formToken()
	for name, c := range map[string]struct {
		w      *httptest.ResponseRecorder
		status int
		text   string
	}{
		"wrong password": {s.postLogin("me", "a good long passwore", token, from("192.0.2.10:1")), http.StatusUnauthorized, "Wrong name or password"},
		"wrong name":     {s.postLogin("you", "a good long password", token, from("192.0.2.11:1")), http.StatusUnauthorized, "Wrong name or password"},
		"another site": {s.postLogin("me", "a good long password", token, func(r *http.Request) {
			r.Header.Set("Origin", "https://evil.example")
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		}), http.StatusForbidden, "came from another page"},
		"no token cookie": {s.postLogin("me", "a good long password", token, func(r *http.Request) { r.Header.Del("Cookie") }),
			http.StatusForbidden, "came from another page"},
		"a token not the cookie's": {s.postLogin("me", "a good long password", strings.Repeat("ab", 32), func(r *http.Request) {
			r.Header.Set("Cookie", web.LoginCookie+"="+token)
		}), http.StatusForbidden, "came from another page"},
		"an empty token": {s.postLogin("me", "a good long password", ""), http.StatusForbidden, "came from another page"},
	} {
		want(t, c.w, c.status, c.text)
		if sessionCookie(c.w) != nil {
			t.Errorf("%s: a session cookie was given", name)
		}
	}
	if sessions, _ := s.service.WebSessions(); len(sessions) != 0 {
		t.Errorf("a refused login started a session: %+v", sessions)
	}
	events, _ := s.service.WebLoginEvents()
	if len(events) != 2 || events[0].Outcome != store.LoginFailed || events[1].Outcome != store.LoginFailed {
		t.Errorf("only the two wrong tries are recorded: %+v", events)
	}
}

// Five wrong tries from one address lock that address out for 15 minutes,
// even with the right password; another address still logs in. Headers that
// claim another address do not help, unless they come from a trusted proxy.
func TestLockoutByAddressOnTheLoginPage(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	token := s.formToken()
	claim := func(i int) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("X-Forwarded-For", "198.51.100."+string(rune('1'+i))) }
	}
	for i := range 5 {
		want(t, s.postLogin("name"+string(rune('a'+i)), "wrong password", token, from("192.0.2.1:1000"), claim(i)),
			http.StatusUnauthorized, "Wrong name or password")
	}
	w := s.postLogin("me", "a good long password", token, from("192.0.2.1:2000"), claim(9))
	want(t, w, http.StatusTooManyRequests, "Too many wrong tries")
	if w.Header().Get("Retry-After") != "900" || sessionCookie(w) != nil {
		t.Errorf("locked: Retry-After %q, cookie %v", w.Header().Get("Retry-After"), sessionCookie(w))
	}
	if w := s.postLogin("me", "a good long password", token, from("192.0.2.2:1000")); w.Code != http.StatusSeeOther {
		t.Errorf("another address is locked out too: %d", w.Code)
	}
	events, _ := s.service.WebLoginEvents()
	if len(events) < 2 || events[1].Outcome != store.LoginLocked || events[1].Username != "me" || events[1].Address != "192.0.2.1" {
		t.Errorf("the locked try is not recorded as such: %+v", events)
	}
	// The one-time link is not locked out: it is the way in for the person.
	if w := s.get("GET", s.link(time.Now()), "", from("192.0.2.1:3000")); w.Code != http.StatusSeeOther {
		t.Errorf("a link from a locked address: %d", w.Code)
	}
}

// Five wrong passwords for the name, from five addresses, lock the name:
// the right password from a sixth is refused too.
func TestLockoutByNameOnTheLoginPage(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	token := s.formToken()
	for i := range 5 {
		want(t, s.postLogin("me", "wrong password", token, from("192.0.2."+string(rune('1'+i))+":1")),
			http.StatusUnauthorized, "Wrong name or password")
	}
	want(t, s.postLogin("me", "a good long password", token, from("203.0.113.1:1")), http.StatusTooManyRequests, "Too many wrong tries")
	if sessions, _ := s.service.WebSessions(); len(sessions) != 0 {
		t.Errorf("a locked name logged in: %+v", sessions)
	}
}

// burst posts n login forms at the same moment, and counts the answers.
func (s *site) burst(n int, post func(i int) *httptest.ResponseRecorder) (wrong, locked, slowed int) {
	s.t.Helper()
	answers := make([]*httptest.ResponseRecorder, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			answers[i] = post(i)
		})
	}
	close(start)
	wg.Wait()
	for _, w := range answers {
		switch body := w.Body.String(); {
		case w.Code == http.StatusUnauthorized && strings.Contains(body, "Wrong name or password"):
			wrong++
		case w.Code == http.StatusTooManyRequests && strings.Contains(body, "Too many wrong tries"):
			locked++
		case w.Code == http.StatusTooManyRequests && strings.Contains(body, "Too many wrong links or passwords"):
			slowed++
		default:
			s.t.Errorf("an answer of another kind: %d %s", w.Code, body)
		}
	}
	return wrong, locked, slowed
}

// Forty wrong passwords for one name at the same moment, each from another
// address: five are checked, as when they come one by one, and the rest are
// refused unchecked. The right password is refused then too.
func TestLockoutHoldsForManyAtOnce(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	token := s.formToken()
	wrong, locked, slowed := s.burst(40, func(i int) *httptest.ResponseRecorder {
		return s.postLogin("me", "wrong password", token, from(fmt.Sprintf("192.0.2.%d:1", i+1)))
	})
	if wrong != 5 || locked != 35 || slowed != 0 {
		t.Errorf("%d checked, %d locked, %d slowed down; want 5, 35, 0", wrong, locked, slowed)
	}
	want(t, s.postLogin("me", "a good long password", token, from("203.0.113.1:1")), http.StatusTooManyRequests, "Too many wrong tries")
	if sessions, _ := s.service.WebSessions(); len(sessions) != 0 {
		t.Errorf("a locked name logged in: %+v", sessions)
	}
}

// The limit of ten tries a minute holds for many at once too: from one
// address, ten reach the lockout, which lets five be checked.
func TestSlowDownHoldsForManyAtOnce(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	token := s.formToken()
	wrong, locked, slowed := s.burst(40, func(i int) *httptest.ResponseRecorder {
		return s.postLogin("me", "wrong password", token, from(fmt.Sprintf("192.0.2.1:%d", 1000+i)))
	})
	if wrong != 5 || locked != 5 || slowed != 30 {
		t.Errorf("%d checked, %d locked, %d slowed down; want 5, 5, 30", wrong, locked, slowed)
	}
}

// A flood of wrong passwords stops no one-time link and no setup code, from the
// same address or, at a hundred in a minute from all, from any. A flood of wrong
// links does not stop the login form either.
func TestLinksWorkDuringAPasswordFlood(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	token := s.formToken()
	wrong, locked, slowed := s.burst(105, func(i int) *httptest.ResponseRecorder {
		return s.postLogin("me", "wrong password", token, from(fmt.Sprintf("192.0.2.%d:1", i%21+1)))
	})
	if wrong != 5 || locked != 95 || slowed != 5 {
		t.Fatalf("%d checked, %d locked, %d slowed down; want 5, 95, 5", wrong, locked, slowed)
	}
	for _, address := range []string{"192.0.2.1:2", "203.0.113.1:1"} {
		if w := s.get("GET", s.link(time.Now()), "", from(address)); w.Code != http.StatusSeeOther {
			t.Errorf("a link from %s: %d", address, w.Code)
		}
	}

	s = newSite(t)
	s.setPassword("me", "a good long password")
	for range 11 {
		s.get("GET", web.LoginPath+"?code=wrong", "")
	}
	want(t, s.get("GET", s.link(time.Now()), ""), http.StatusTooManyRequests, "Too many wrong links")
	if w := s.postLogin("me", "a good long password", s.formToken()); w.Code != http.StatusSeeOther {
		t.Errorf("the login form during a flood of links: %d", w.Code)
	}
}

// Logging in again and again with the right password is never counted: not
// for the lockout, nor for the ten tries a minute.
func TestRightPasswordsAreNotCounted(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	token := s.formToken()
	for i := range 12 {
		if w := s.postLogin("me", "a good long password", token); w.Code != http.StatusSeeOther {
			t.Fatalf("login %d: %d", i+1, w.Code)
		}
	}
	for i := range 12 {
		if w := s.get("GET", s.link(time.Now()), ""); w.Code != http.StatusSeeOther {
			t.Fatalf("link %d: %d", i+1, w.Code)
		}
	}
}

// Behind a reverse proxy, the login form works when the proxy passes on the
// Host the browser asked for (docs/web.md says how in nginx), with the port if
// there is one. If it puts its own there instead, the form seems to come from
// another site.
func TestLoginBehindAProxyNeedsTheBrowsersHost(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", "a good long password")
	token := s.formToken()
	for _, c := range []struct {
		host, origin string
		status       int
	}{
		{"wiki.example", "https://wiki.example", http.StatusSeeOther},
		{"wiki.example:8443", "https://wiki.example:8443", http.StatusSeeOther},
		{"127.0.0.1:8765", "https://wiki.example", http.StatusForbidden},
		{"wiki.example", "https://wiki.example:8443", http.StatusForbidden},
	} {
		w := s.postLogin("me", "a good long password", token, func(r *http.Request) {
			r.Host = c.host
			r.Header.Set("Origin", c.origin)
		})
		if w.Code != c.status {
			t.Errorf("Host %s, Origin %s: %d, want %d", c.host, c.origin, w.Code, c.status)
		}
	}
}

// Behind a trusted proxy, two browsers are counted apart, by the address the
// proxy forwards.
func TestLockoutBehindATrustedProxy(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.TrustedProxies = []string{"10.0.0.1"} })
	s.setPassword("me", "a good long password")
	token := s.formToken()
	via := func(browser string) func(*http.Request) {
		return func(r *http.Request) {
			r.RemoteAddr = "10.0.0.1:443"
			r.Header.Set("X-Forwarded-For", browser)
		}
	}
	for i := range 5 {
		s.postLogin("x"+string(rune('a'+i)), "wrong password", token, via("198.51.100.1"))
	}
	want(t, s.postLogin("me", "a good long password", token, via("198.51.100.1")), http.StatusTooManyRequests, "Too many wrong tries")
	if w := s.postLogin("me", "a good long password", token, via("198.51.100.2")); w.Code != http.StatusSeeOther {
		t.Errorf("another browser behind the proxy is locked out: %d", w.Code)
	}
	sessions, _ := s.service.WebSessions()
	if len(sessions) != 1 || sessions[0].Address != "198.51.100.2" {
		t.Errorf("sessions: %+v", sessions)
	}
}
