package web_test

import (
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/server"
	"github.com/fipni-app/fipni/internal/settings"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/internal/web"
)

type site struct {
	t       *testing.T
	dir     string // the data folder
	store   *store.Store
	service *core.Service
	handler http.Handler
	key     string // alice's key, which must never open the web page
	manager *settings.Manager
}

func newSite(t *testing.T) *site { return newSiteWith(t, "en", nil) }

func newSiteWith(t *testing.T, lang string, change func(*config.Config)) *site {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	start := config.Default()
	if change != nil {
		change(&start)
	}
	service := core.New(s, start)
	var key string
	for _, name := range []string{"alice", "bob"} {
		code, _, err := core.Invite(s.Access, store.Person, name, time.Hour, false, core.AllRights)
		if err != nil {
			t.Fatal(err)
		}
		if _, k, err := service.Join(code); err != nil {
			t.Fatal(err)
		} else if name == "alice" {
			key = k
		}
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := &settings.Manager{Dir: dir, Service: service, Log: quiet}
	return &site{t, dir, s, service, server.New(service, i18n.New(lang), quiet, "test", manager), key, manager}
}

// login opens a fresh link and returns the session.
func (s *site) login() string {
	s.t.Helper()
	w := s.get("GET", s.link(time.Now()), "")
	cookies := w.Result().Cookies()
	if w.Code != http.StatusSeeOther || len(cookies) != 1 {
		s.t.Fatalf("login: %d %v", w.Code, cookies)
	}
	return cookies[0].Value
}

// get sends a request, with a session cookie if one is given.
func (s *site) get(method, url, session string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest(method, url, nil)
	if session != "" {
		r.AddCookie(&http.Cookie{Name: web.CookieName, Value: session})
	}
	for _, c := range change {
		c(r)
	}
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)
	return w
}

func (s *site) link(made time.Time) string {
	s.t.Helper()
	code, _, err := core.NewWebLink(s.store.Access, made)
	if err != nil {
		s.t.Fatal(err)
	}
	return web.LoginPath + "?code=" + code
}

func want(t *testing.T, w *httptest.ResponseRecorder, status int, text string) {
	t.Helper()
	if w.Code != status || !strings.Contains(w.Body.String(), text) {
		t.Errorf("status %d, want %d with %q: %s", w.Code, status, text, w.Body)
	}
}

// The M9 promise for logging in: only a link from "fipni web" opens the web
// page, once; the browser then stays in until its session ends. Nothing else
// gets in: no cookie, a made-up session, an agent's key, a used or expired
// link.
func TestOnlyAOneTimeLinkOpensTheWebPage(t *testing.T) {
	s := newSite(t)
	const needed = "Log in first"

	want(t, s.get("GET", "/web/", ""), http.StatusUnauthorized, needed)
	want(t, s.get("GET", "/web/", "fipni_session_"+strings.Repeat("0", 64)), http.StatusUnauthorized, needed)
	want(t, s.get("GET", "/web/", s.key), http.StatusUnauthorized, needed)
	withKey := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.key) }
	want(t, s.get("GET", "/web/", "", withKey), http.StatusUnauthorized, needed)

	link := s.link(time.Now())
	in := s.get("GET", link, "")
	if in.Code != http.StatusSeeOther || in.Header().Get("Location") != web.Prefix {
		t.Fatalf("login: %d %v", in.Code, in.Header())
	}
	cookies := in.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies: %v", cookies)
	}
	c := cookies[0]
	if c.Name != web.CookieName || c.Path != web.Prefix || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure ||
		c.Expires.Before(time.Now().Add(29*24*time.Hour)) || c.Expires.After(time.Now().Add(31*24*time.Hour)) {
		t.Errorf("cookie: %+v", c)
	}
	want(t, s.get("GET", "/web/", c.Value), http.StatusOK, "No pages here yet.")
	want(t, s.get("HEAD", "/web/", c.Value), http.StatusOK, "")

	// The same link again, and one made 11 minutes ago, are refused.
	want(t, s.get("GET", link, ""), http.StatusForbidden, "wrong, used or expired")
	want(t, s.get("GET", s.link(time.Now().Add(-11*time.Minute)), ""), http.StatusForbidden, "wrong, used or expired")
	want(t, s.get("GET", web.LoginPath+"?code="+s.key, ""), http.StatusForbidden, "wrong, used or expired")

	// Over the encrypted address the cookie is never sent without encryption.
	secure := s.get("GET", s.link(time.Now()), "", func(r *http.Request) { r.TLS = &tls.ConnectionState{} })
	if cookies := secure.Result().Cookies(); len(cookies) != 1 || !cookies[0].Secure {
		t.Errorf("over the encrypted address: %+v", cookies)
	}
	if w := s.get("GET", "/web", ""); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != web.Prefix {
		t.Errorf("/web: %d %v", w.Code, w.Header())
	}
}

// Only opening a link uses it up. A HEAD, which chat programs and proxies send
// to look at a link, logs nobody in, says nothing about the code and leaves the
// link for the person.
func TestLookingAtALoginLinkDoesNotUseIt(t *testing.T) {
	s := newSite(t)
	link := s.link(time.Now())
	good := s.get("HEAD", link, "")
	want(t, good, http.StatusOK, "")
	if cookies := good.Result().Cookies(); len(cookies) != 0 {
		t.Errorf("a HEAD got cookies: %v", cookies)
	}
	wrong := s.get("HEAD", web.LoginPath+"?code=fipni_login_"+strings.Repeat("0", 40), "")
	if wrong.Code != good.Code || wrong.Body.String() != good.Body.String() {
		t.Errorf("a HEAD tells a wrong code (%d) from a good one (%d)", wrong.Code, good.Code)
	}
	if sessions, err := s.service.WebSessions(); err != nil || len(sessions) != 0 {
		t.Errorf("a HEAD started a session: %v %v", sessions, err)
	}
	want(t, s.get("GET", link, ""), http.StatusSeeOther, "")
}

// Viewing only reads: anything but GET and HEAD is refused, logged in
// or not, except POST to log in or set up the login, to dismiss a tidy-up
// warning, to log out this browser or others, and to choose a light or dark look. The page says it may not be shown inside
// another site's, run scripts or load anything from elsewhere.
func TestTheWebPageOnlyReads(t *testing.T) {
	s := newSite(t)
	in := s.get("GET", s.link(time.Now()), "")
	session := in.Result().Cookies()[0].Value
	for _, method := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		for url, allow := range map[string]string{"/web/": "GET, HEAD", web.LoginPath: "GET, HEAD, POST"} {
			if method == "POST" && url == web.LoginPath {
				continue // the login form
			}
			w := s.get(method, url, session)
			want(t, w, http.StatusMethodNotAllowed, "changes nothing")
			if w.Header().Get("Allow") != allow {
				t.Errorf("%s %s: Allow %q", method, url, w.Header().Get("Allow"))
			}
		}
	}
	w := s.get("GET", "/web/", session)
	for name, value := range map[string]string{
		"Content-Security-Policy": "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "same-origin",
		"Cache-Control":           "no-store",
		"Content-Type":            "text/html; charset=utf-8",
	} {
		if got := w.Header().Get(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
}

// Every page, logged in or not and in both languages, links to Fipni's source
// in its footer: the license asks that people using it over a network can get
// the source. The link only leads away; the page still loads nothing from there.
func TestFooterLinksToTheSource(t *testing.T) {
	const link = `<a href="https://github.com/fipni-app/fipni" rel="noreferrer">`
	for lang, text := range map[string]string{"en": "Source code", "es": "Código fuente"} {
		s := newSiteWith(t, lang, nil)
		for name, session := range map[string]string{"logged out": "", "logged in": s.login()} {
			body := s.get("GET", "/web/", session).Body.String()
			footer := body[strings.Index(body, "<footer>"):]
			if !strings.Contains(footer, link+text+"</a></footer>") {
				t.Errorf("%s, %s: the footer is %q", lang, name, footer)
			}
		}
	}
}

// Wrong links are slowed down, as joining is: after ten in a minute from
// one address, even a good one from there waits.
func TestWrongLoginLinksAreSlowedDown(t *testing.T) {
	s := newSite(t)
	for range 10 {
		want(t, s.get("GET", web.LoginPath+"?code=fipni_login_"+strings.Repeat("0", 40), ""), http.StatusForbidden, "wrong, used or expired")
	}
	w := s.get("GET", s.link(time.Now()), "")
	want(t, w, http.StatusTooManyRequests, "Too many wrong links")
	if w.Header().Get("Retry-After") != "60" || len(w.Result().Cookies()) != 0 {
		t.Errorf("slowed down: %v", w.Header())
	}
}

// Wrong links are counted for each address apart: one that keeps sending them
// waits, and a good link still works from elsewhere. What a request says about
// its own address changes nothing, and neither do failed tries at joining.
func TestWrongLinksAreCountedByAddress(t *testing.T) {
	s := newSite(t)
	const wrong = web.LoginPath + "?code=wrong"
	from := func(address string) func(*http.Request) {
		return func(r *http.Request) { r.RemoteAddr = address }
	}
	claims := func(r *http.Request) {
		for _, name := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded"} {
			r.Header.Set(name, "198.51.100.7")
		}
	}

	for range 10 {
		r := httptest.NewRequest("POST", "/api/v1/join", strings.NewReader(`{"code":"wrong"}`))
		r.RemoteAddr = "192.0.2.1:1000"
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)
		want(t, w, http.StatusForbidden, "bad_invite")
	}
	for i := range 10 {
		want(t, s.get("GET", wrong, "", from(fmt.Sprintf("192.0.2.1:%d", 2000+i))), http.StatusForbidden, "wrong, used or expired")
	}
	link := s.link(time.Now())
	want(t, s.get("GET", link, "", from("192.0.2.1:3000")), http.StatusTooManyRequests, "Too many wrong links")
	want(t, s.get("GET", link, "", from("192.0.2.1:3000"), claims), http.StatusTooManyRequests, "Too many wrong links")
	want(t, s.get("GET", link, "", from("192.0.2.2:1000")), http.StatusSeeOther, "")

	// All addresses together: at 100, even one never seen before waits.
	for i := range 89 {
		want(t, s.get("GET", wrong, "", from(fmt.Sprintf("198.51.100.%d:1000", i/9))), http.StatusForbidden, "wrong, used or expired")
	}
	want(t, s.get("GET", s.link(time.Now()), "", from("203.0.113.1:1000")), http.StatusSeeOther, "")
	want(t, s.get("GET", wrong, "", from("203.0.113.1:1000")), http.StatusForbidden, "wrong, used or expired")
	want(t, s.get("GET", s.link(time.Now()), "", from("203.0.113.2:1000")), http.StatusTooManyRequests, "Too many wrong links")
}

// The menu that holds the sidebar can be closed on a narrow screen. Its Menu
// button shows whenever it is closed, at any width, so a window widened
// afterwards is never left with no sidebar and nothing to open it. The rule
// is outside the narrow-screen part of the style sheet. (A real browser
// checks it too; docs/decisions/m16.md says how.)
func TestAClosedMenuKeepsItsButton(t *testing.T) {
	s := newSite(t)
	css := s.get("GET", "/web/style.css", "").Body.String()
	narrow := strings.Index(css, "@media (max-width: 800px)")
	rule := strings.Index(css, ".menu:not([open]) > summary { display: block; }")
	if narrow < 0 || rule < 0 || rule > narrow {
		t.Errorf("a closed menu's button is not shown at every width (rule at %d, narrow part at %d)", rule, narrow)
	}
	page := s.get("GET", "/web/", s.login()).Body.String()
	if !strings.Contains(page, `<details class="menu" open>`) {
		t.Errorf("the menu does not start open:\n%s", page)
	}
}

// A word that is too long for its line goes on in the next one: it does not make the whole
// page wider than the window. The breadcrumbs and, in a narrow window, the only column get
// their width from the words in them, unless they are told not to. Only a browser shows it
// for certain.
func TestALongWordStaysInThePage(t *testing.T) {
	css := newSite(t).get("GET", "/web/style.css", "").Body.String()
	for _, rule := range []string{`(?m)^body \{[^}]*overflow-wrap: break-word;`, `(?m)^\.crumbs \{[^}]*overflow-wrap: anywhere;`,
		`(?s)@media \(max-width: 800px\) \{\s*\.shell \{ grid-template-columns: minmax\(0, 1fr\); \}`} {
		if !regexp.MustCompile(rule).MatchString(css) {
			t.Errorf("the style sheet has nothing like %s", rule)
		}
	}
}

// On narrow phone screens, wide Health/Meter/Devices tables scroll inside
// their own container instead of widening the page, search expands cleanly,
// and status notices wrap as full cards rather than stretched pills.
func TestMobileWebLayoutRules(t *testing.T) {
	css := newSite(t).get("GET", "/web/style.css", "").Body.String()
	_, narrow, ok := strings.Cut(css, "@media (max-width: 800px)")
	if !ok {
		t.Fatal("missing @media (max-width: 800px) block")
	}
	for _, want := range []string{
		"table { display: block; overflow-x: auto;",
		".tools form.search { flex: 1 1 100%; }",
		"p.good, p.bad, p.warning { display: block; border-radius: var(--radius-md);",
		".settings input:not([type=\"hidden\"]), .settings select { width: 100%;",
	} {
		if !strings.Contains(narrow, want) {
			t.Errorf("missing mobile rule %q in narrow media query", want)
		}
	}
}

// A link opened through a trusted proxy keeps the browser's address, not the
// proxy's, with the session; from anywhere else, a forwarded address is not
// taken.
func TestLinkLoginKeepsTheBrowsersAddress(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.TrustedProxies = []string{"10.0.0.2"} })
	for _, c := range []struct{ remote, want string }{{"10.0.0.2:80", "198.51.100.1"}, {"192.0.2.4:80", "192.0.2.4"}} {
		w := s.get("GET", s.link(time.Now()), "", func(r *http.Request) {
			r.RemoteAddr = c.remote
			r.Header.Set("X-Forwarded-For", "198.51.100.1")
		})
		if w.Code != http.StatusSeeOther {
			t.Fatalf("login from %s: %d", c.remote, w.Code)
		}
		sessions, err := s.service.WebSessions()
		if err != nil || len(sessions) == 0 || sessions[0].Address != c.want {
			t.Errorf("from %s: %+v %v, want %s", c.remote, sessions, err, c.want)
		}
		if _, err := s.service.WebLogoutAll(); err != nil {
			t.Fatal(err)
		}
	}
}
