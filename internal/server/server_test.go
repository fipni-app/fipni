package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/server"
	"github.com/fipni-app/fipni/internal/store"
)

// door is Fipni's front door on a fresh data folder, with one agent, alice.
type door struct {
	t       *testing.T
	store   *store.Store
	handler http.Handler
	key     string // alice's
}

func newDoor(t *testing.T) *door {
	t.Helper()
	return newDoorWith(t, func(*config.Config) {})
}

// newDoorWith is newDoor with some settings changed.
func newDoorWith(t *testing.T, change func(*config.Config)) *door {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	settings := config.Default()
	change(&settings)
	service := core.New(s, settings)
	code := invite(t, s, "alice")
	_, key, err := service.Join(code)
	if err != nil {
		t.Fatal(err)
	}
	return &door{t, s, server.New(service, i18n.New("en"), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", nil), key}
}

func invite(t *testing.T, s *store.Store, name string) string {
	t.Helper()
	code, _, err := core.Invite(s.Access, store.Person, name, time.Hour, false, core.AllRights)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// send makes a request from 192.0.2.1, with "Authorization: Bearer KEY" when
// key is not empty.
func (d *door) send(method, target, key string, body []byte, change ...func(*http.Request)) *httptest.ResponseRecorder {
	d.t.Helper()
	r := httptest.NewRequest(method, target, bytes.NewReader(body))
	r.RemoteAddr = "192.0.2.1:1000"
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	for _, c := range change {
		c(r)
	}
	w := httptest.NewRecorder()
	d.handler.ServeHTTP(w, r)
	return w
}

// errorCode is the "code" of an error answer, or "".
func errorCode(w *httptest.ResponseRecorder) string {
	var answer struct {
		Error struct{ Code string }
	}
	json.Unmarshal(w.Body.Bytes(), &answer)
	return answer.Error.Code
}

func want(t *testing.T, what string, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status || errorCode(w) != code {
		t.Errorf("%s: %d %q, want %d %q: %s", what, w.Code, errorCode(w), status, code, w.Body)
	}
}

// Every request needs an agent's key, to every address, a made-up one
// included, and MCP's: without one the answer says how to give it.
func TestEveryRequestNeedsAKey(t *testing.T) {
	d := newDoor(t)
	wellFormed := "fipni_key_" + strings.Repeat("0", 64) // the shape of a key, but no agent's
	for _, target := range []string{"/api/v1/pages", "/mcp", "/no/such/place"} {
		for what, change := range map[string]func(*http.Request){
			"no key":         func(*http.Request) {},
			"another key":    func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+wellFormed) },
			"no Bearer word": func(r *http.Request) { r.Header.Set("Authorization", d.key) },
			"another word":   func(r *http.Request) { r.Header.Set("Authorization", "Basic "+d.key) },
		} {
			w := d.send("GET", target, "", nil, change)
			want(t, target+", "+what, w, http.StatusUnauthorized, "unauthorized")
			if got := w.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("%s, %s: WWW-Authenticate %q", target, what, got)
			}
		}
	}
	want(t, "with alice's key", d.send("GET", "/api/v1/pages", d.key, nil), http.StatusOK, "")
	if w := d.send("GET", "/no/such/place", d.key, nil); w.Code != http.StatusNotFound {
		t.Errorf("an address that does not exist, with a key: %d", w.Code)
	}
}

// Every answer, whichever door it comes from, tells the browser not to keep
// it and not to guess what it holds.
func TestEveryAnswerHasTheSafeHeaders(t *testing.T) {
	d := newDoor(t)
	for what, w := range map[string]*httptest.ResponseRecorder{
		"refused":         d.send("GET", "/api/v1/pages", "", nil),
		"with a key":      d.send("GET", "/api/v1/pages", d.key, nil),
		"web page":        d.send("GET", "/web/", "", nil),
		"join, refused":   d.send("POST", "/api/v1/join", "", []byte(`{"code":"x"}`)),
		"/web, redirects": d.send("GET", "/web", "", nil),
	} {
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q", what, got)
		}
		if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options %q", what, got)
		}
	}
}

// The person's web page has a door of its own: it never asks for an agent's
// key, and an agent's key does not open it.
func TestTheWebPageHasItsOwnDoor(t *testing.T) {
	d := newDoor(t)
	w := d.send("GET", "/web", "", nil)
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/web/" {
		t.Errorf("/web: %d to %q", w.Code, w.Header().Get("Location"))
	}
	for _, key := range []string{"", d.key} {
		w := d.send("GET", "/web/", key, nil)
		if w.Code == http.StatusOK || w.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("/web/ with key %v: %d, WWW-Authenticate %q", key != "", w.Code, w.Header().Get("WWW-Authenticate"))
		}
	}
}

// A browser visiting the bare address "/" without an agent key is sent straight
// to /web/, while API/CLI clients without Accept: text/html, non-GET/HEAD
// requests, and requests carrying an Authorization header still require a key.
func TestBrowserAtRootRedirectsToWebPage(t *testing.T) {
	d := newDoor(t)
	browser := func(r *http.Request) { r.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8") }

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		w := d.send(method, "/", "", nil, browser)
		if w.Code != http.StatusFound || w.Header().Get("Location") != "/web/" {
			t.Errorf("%s / as browser: %d to %q, want 302 to /web/", method, w.Code, w.Header().Get("Location"))
		}
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s / Cache-Control %q", method, got)
		}
	}

	want(t, "GET / without Accept: text/html", d.send("GET", "/", "", nil), http.StatusUnauthorized, "unauthorized")
	want(t, "POST / as browser", d.send("POST", "/", "", nil, browser), http.StatusUnauthorized, "unauthorized")
	want(t, "GET / with bad key as browser", d.send("GET", "/", "wrong", nil, browser), http.StatusUnauthorized, "unauthorized")
	if w := d.send("GET", "/", d.key, nil, browser); w.Code == http.StatusFound {
		t.Errorf("GET / with valid key should not redirect to /web/: %d", w.Code)
	}
}

// Joining needs no key, so a web page may not do it, and what it reads is
// small.
func TestJoiningIsGuarded(t *testing.T) {
	d := newDoor(t)
	code := invite(t, d.store, "bob")
	body := []byte(`{"code":"` + code + `"}`)
	fromAPage := func(r *http.Request) { r.Header.Set("Origin", "http://example.invalid") }
	want(t, "from a web page", d.send("POST", "/api/v1/join", "", body, fromAPage), http.StatusForbidden, "forbidden")
	want(t, "too long", d.send("POST", "/api/v1/join", "", append(body, bytes.Repeat([]byte(" "), 4<<10)...)), http.StatusRequestEntityTooLarge, "too_large")
	// The invite was not used up by either.
	if w := d.send("POST", "/api/v1/join", "", body); w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Errorf("joining: %d %s", w.Code, w.Body)
	}
}

// Ten failed tries a minute from one address make it wait; another address
// does not.
func TestFailedJoinsMakeAnAddressWait(t *testing.T) {
	d := newDoor(t)
	wrong := []byte(`{"code":"fipni_invite_` + strings.Repeat("0", 40) + `"}`)
	for i := range 10 {
		if w := d.send("POST", "/api/v1/join", "", wrong); w.Code == http.StatusTooManyRequests {
			t.Fatalf("made to wait after %d tries", i)
		}
	}
	w := d.send("POST", "/api/v1/join", "", wrong)
	want(t, "the 11th try", w, http.StatusTooManyRequests, "slow_down")
	if got := w.Header().Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After %q", got)
	}
	other := func(r *http.Request) { r.RemoteAddr = "192.0.2.2:1000" }
	if w := d.send("POST", "/api/v1/join", "", wrong, other); w.Code == http.StatusTooManyRequests {
		t.Error("another address waits too")
	}
}

// Tries made at the same moment count for each other: no more than ten of a
// hundred wrong codes are looked at, also when they all come at once.
func TestJoinsAtTheSameMomentAreCounted(t *testing.T) {
	d := newDoor(t)
	wrong := []byte(`{"code":"fipni_invite_` + strings.Repeat("0", 40) + `"}`)
	var looked, waits atomic.Int64
	var tries sync.WaitGroup
	start := make(chan struct{})
	for range 100 {
		tries.Go(func() {
			<-start
			switch w := d.send("POST", "/api/v1/join", "", wrong); w.Code {
			case http.StatusForbidden:
				looked.Add(1)
			case http.StatusTooManyRequests:
				waits.Add(1)
			}
		})
	}
	close(start)
	tries.Wait()
	if looked.Load() != 10 || waits.Load() != 90 {
		t.Errorf("%d codes were looked at and %d tries had to wait, want 10 and 90", looked.Load(), waits.Load())
	}
}

// Only tries that fail slow an address down: many agents can join from one
// computer, one after the other. One that cannot be read has failed too.
func TestAJoinThatWorksIsNotCounted(t *testing.T) {
	d := newDoor(t)
	for i := range 12 {
		body := []byte(`{"code":"` + invite(t, d.store, fmt.Sprintf("bot-%d", i)) + `"}`)
		if w := d.send("POST", "/api/v1/join", "", body); w.Code != http.StatusCreated {
			t.Fatalf("agent %d: %d %s", i, w.Code, w.Body)
		}
	}
	good := []byte(`{"code":"` + invite(t, d.store, "last") + `"}`)
	for i, bad := range []string{"x", "[]", `{"code":"wrong"}`, `{"code":"x","name":"y"}`, `{"code":"` + strings.Repeat("a", 5000) + `"}`,
		"{\"code\":\"\xff\"}", "", "x", "x", "x"} {
		if w := d.send("POST", "/api/v1/join", "", []byte(bad)); w.Code == http.StatusTooManyRequests || w.Code < 400 {
			t.Errorf("bad try %d: %d", i, w.Code)
		}
	}
	want(t, "a good code after ten bad tries", d.send("POST", "/api/v1/join", "", good), http.StatusTooManyRequests, "slow_down")
}

// What an agent sends is read whole, but no more than the largest page needs,
// and only as UTF-8 text.
func TestWhatIsSentIsChecked(t *testing.T) {
	d := newDoor(t)
	want(t, "not UTF-8", d.send("POST", "/api/v1/pages", d.key, []byte("{\"path\":\"p\",\"title\":\"T\",\"content\":\"\xff\"}")), http.StatusBadRequest, "invalid")
	huge := append([]byte(`{"path":"p","title":"T","content":"`), bytes.Repeat([]byte("a"), server.MaxBodyBytes)...)
	want(t, "too long", d.send("POST", "/api/v1/pages", d.key, huge), http.StatusRequestEntityTooLarge, "too_large")
	if pages, err := d.store.List(); err != nil || len(pages) != 0 {
		t.Errorf("a page was made: %v %v", pages, err)
	}
	// The largest page, every character of it escaped as JSON allows
	// ("a" as a, six bytes), gets through.
	largest := `{"path":"p","title":"T","content":"` + strings.Repeat(`\u0061`, 1<<20) + `"}`
	if w := d.send("POST", "/api/v1/pages", d.key, []byte(largest)); w.Code != http.StatusCreated {
		t.Errorf("the largest page, escaped: %d %.200s", w.Code, w.Body)
	}
}

// The kill switch is answered at the door, for every agent.
func TestTheKillSwitchIsAnsweredAtTheDoor(t *testing.T) {
	d := newDoor(t)
	if _, _, err := d.store.Access.Stop("", store.Person); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/api/v1/pages", "/mcp"} {
		if w := d.send("GET", target, d.key, nil); w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
	}
}

// The token meter counts characters in and out for each request with a
// valid key, and nothing for one without.
func TestTheMeterCountsEachRequest(t *testing.T) {
	d := newDoor(t)
	d.send("GET", "/api/v1/pages", "", nil)
	body := []byte(`{"path":"notes/café","title":"Ça","content":"Grüße, €5"}`)
	w := d.send("POST", "/api/v1/pages", d.key, body)
	if w.Code != http.StatusCreated {
		t.Fatalf("making a page: %d %s", w.Code, w.Body)
	}
	days, err := d.store.Access.Meter(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 1 || days[0].Agent != "alice" ||
		days[0].CharsIn != int64(utf8.RuneCount(body)) || days[0].CharsOut != int64(utf8.RuneCount(w.Body.Bytes())) {
		t.Errorf("meter %+v; sent %d characters, got back %d", days, utf8.RuneCount(body), utf8.RuneCount(w.Body.Bytes()))
	}
}
