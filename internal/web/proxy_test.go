package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/web"
)

// viaProxy is a request that comes through the reverse proxy at 10.0.0.1 from
// a browser that asked it for https://wiki.example.
func viaProxy(proto string) func(*http.Request) {
	return func(r *http.Request) {
		r.RemoteAddr = "10.0.0.1:5000"
		r.Host = "wiki.example"
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		r.Header.Set("X-Forwarded-Proto", proto)
		if r.Method == "POST" {
			r.Header.Set("Origin", proto+"://wiki.example")
		}
	}
}

func cookies(t *testing.T, w *httptest.ResponseRecorder, wanted ...string) map[string]*http.Cookie {
	t.Helper()
	out := map[string]*http.Cookie{}
	for _, c := range w.Result().Cookies() {
		out[c.Name] = c
	}
	for _, name := range wanted {
		if out[name] == nil {
			t.Fatalf("no cookie %s: %d %v", name, w.Code, w.Result().Cookies())
		}
	}
	return out
}

// Behind an HTTPS reverse proxy in trusted_proxies, every cookie is Secure:
// the browser never sends it without encryption. The same request from an
// address not in the list, or through the proxy over plain http, gets a cookie
// that is not, as a browser would throw a Secure one away there.
func TestCookiesAreSecureBehindATrustedHTTPSProxy(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.TrustedProxies = []string{"10.0.0.1"} })
	s.setPassword("me", "a good long password")
	stranger := func(r *http.Request) {
		viaProxy("https")(r)
		r.RemoteAddr = "10.0.0.2:5000"
	}
	for _, c := range []struct {
		name   string
		via    func(*http.Request)
		secure bool
	}{
		{"https", viaProxy("https"), true},
		{"http", viaProxy("http"), false},
		{"not a trusted proxy", stranger, false},
	} {
		check := func(what string, w *httptest.ResponseRecorder, name string) *http.Cookie {
			t.Helper()
			got := cookies(t, w, name)[name]
			if got.Secure != c.secure {
				t.Errorf("%s, %s: Secure is %v", c.name, what, got.Secure)
			}
			return got
		}
		form := check("the login form", s.get("GET", web.LoginPath, "", c.via), web.LoginCookie)
		in := s.postLogin("me", "a good long password", form.Value, c.via)
		session := check("logging in", in, web.CookieName).Value
		check("the login form's cookie, cleared", in, web.LoginCookie)
		check("a one-time link", s.get("GET", s.link(time.Now()), "", c.via), web.CookieName)
		csrf := pageCSRF(t, s.get("GET", "/web/", session, c.via).Body.String())
		check("the theme", s.postTheme(session, url.Values{"csrf": {csrf}, "to": {"dark"}}.Encode(), c.via), web.ThemeCookie)
		check("logging out", s.postLogout(session, url.Values{"csrf": {csrf}}.Encode(), c.via), web.CookieName)
	}
}

// Behind a trusted HTTPS proxy a form must come from the https page: the same
// name over plain http is another site, which anyone on the way could write.
// The scheme's usual port counts as none, on either side.
func TestOriginBehindATrustedHTTPSProxy(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.TrustedProxies = []string{"10.0.0.1"} })
	s.setPassword("me", "a good long password")
	token := s.formToken()
	for _, c := range []struct {
		proto, host, origin string
		status              int
	}{
		{"https", "wiki.example", "https://wiki.example", http.StatusSeeOther},
		{"https", "wiki.example", "http://wiki.example", http.StatusForbidden},
		{"https", "wiki.example:443", "https://wiki.example", http.StatusSeeOther},
		{"https", "Wiki.example", "https://wiki.example", http.StatusSeeOther},
		{"https", "wiki.example:80", "https://wiki.example", http.StatusForbidden},
		{"https", "wiki.example:8443", "https://wiki.example:8443", http.StatusSeeOther},
		{"https", "wiki.example:8443", "https://wiki.example", http.StatusForbidden},
		{"https", "wiki.example", "https://evil.example", http.StatusForbidden},
		{"http", "wiki.example:80", "http://wiki.example", http.StatusSeeOther},
		{"http", "wiki.example:443", "http://wiki.example", http.StatusForbidden},
	} {
		w := s.postLogin("me", "a good long password", token, viaProxy(c.proto), func(r *http.Request) {
			r.Host = c.host
			r.Header.Set("Origin", c.origin)
		})
		if w.Code != c.status {
			t.Errorf("%s, Host %s, Origin %s: %d, want %d", c.proto, c.host, c.origin, w.Code, c.status)
		}
	}
}

// The cookie that ends a session is Secure in the same cases as the one that began
// it: a browser does not let go of a Secure one for another that is not.
func TestLoggingOutBehindAnHTTPSProxy(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.TrustedProxies = []string{"10.0.0.1"} })
	s.setPassword("me", goodPassword)
	for proto, secure := range map[string]bool{"https": true, "http": false} {
		for name, form := range map[string]url.Values{"/web/devices/logout-all": {}, "/web/devices/revoke": {"id": {""}}, "/web/logout": {}} {
			session := s.passwordSession("192.0.2.30:1000")
			form.Set("csrf", s.csrf(session))
			if form.Has("id") {
				mine, found, err := s.service.WebSession(session)
				if err != nil || !found {
					t.Fatal(found, err)
				}
				form.Set("id", strconv.FormatInt(mine.ID, 10))
			}
			w := s.postDevices(name, session, form, viaProxy(proto))
			if c := cookies(t, w, web.CookieName)[web.CookieName]; c.Value != "" || c.MaxAge >= 0 || c.Secure != secure || s.live(session) {
				t.Errorf("%s over %s: %d, cookie %+v", name, proto, w.Code, c)
			}
		}
	}
}
