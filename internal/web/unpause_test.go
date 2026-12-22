package web_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

const unpausePath = "/web/health/unpause"

// may says whether an agent is let in now.
func (s *site) may(agent string) bool {
	s.t.Helper()
	_, stopped, err := s.store.StoppedFor(agent)
	if err != nil {
		s.t.Fatal(err)
	}
	return !stopped
}

// unpauseForm is the form of an agent's Unpause button, "" for the kill switch, as
// the health page has it now.
func (s *site) unpauseForm(session, agent, password string) url.Values {
	s.t.Helper()
	page := s.get("GET", "/web/health", session).Body.String()
	m := regexp.MustCompile(`name="agent" value="` + agent + `">\s*<input type="hidden" name="since" value="(\d+)">`).FindStringSubmatch(page)
	if m == nil {
		s.t.Fatalf("no Unpause button for %q:\n%s", agent, page)
	}
	return url.Values{"csrf": {s.csrf(session)}, "agent": {agent}, "since": {m[1]}, "password": {password}}
}

// While the kill switch is on, the health page says so and since when, by whom,
// with an Unpause button that asks for the web password and is in the activity
// log. With nothing paused, there is no such button.
func TestUnpauseTheKillSwitch(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	body(t, s.get("GET", "/web/health", session), http.StatusOK, nil, "Unpause", unpausePath)
	if _, err := s.service.Stop("alice"); err != nil {
		t.Fatal(err)
	}
	form := s.unpauseForm(session, "", "")
	body(t, s.get("GET", "/web/health", session), http.StatusOK, []string{"Fipni is paused: the kill switch has been on since", "(by alice)", "Unpause Fipni", unpausePath})

	post := func(password string) *httptest.ResponseRecorder {
		form.Set("password", password)
		return s.postDevices(unpausePath, session, form)
	}
	body(t, post(""), http.StatusForbidden, []string{"Nothing was unpaused: this change asks for the web password", "Unpause Fipni"})
	body(t, post("wrong one"), http.StatusForbidden, []string{"Nothing was unpaused: wrong web password"}, "wrong one")
	if s.may("bob") {
		t.Fatal("unpaused without the password")
	}
	w := post(goodPassword)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/web/health?done=unpaused" || !s.may("bob") {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
	body(t, s.get("GET", "/web/health?done=unpaused", session), http.StatusOK, []string{"Unpaused. It counts from now on."}, "Unpause Fipni")
	if log, err := s.store.Activity("", 1); err != nil || log[0].Action != "resume" || log[0].Agent != store.Person || log[0].Detail != "" {
		t.Errorf("activity log: %+v %v", log, err)
	}
	// Clicked again on an old page: nothing is paused any more, and nothing breaks.
	if w := post(goodPassword); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/web/health" {
		t.Errorf("again: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// An agent that the runaway brake paused has a button of its own, which lets in
// that agent only: the kill switch stays on.
func TestUnpauseOneAgent(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.BrakeChanges = 1 })
	session := s.login()
	for i, path := range []string{"one", "two"} {
		_, err := s.service.Create("alice", core.NewPage{Path: path, Title: path, Content: "x"})
		if (i == 1) != errors.Is(err, core.ErrPaused) {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if _, err := s.service.Stop("bob"); err != nil {
		t.Fatal(err)
	}
	want(t, s.get("GET", "/web/health", session), http.StatusOK, "alice is paused since")
	want(t, s.get("GET", "/web/health", session), http.StatusOK, "(by the runaway brake, for too many changes or refused requests in a short time)")
	// With no password set, each button says what counts instead.
	if page := s.get("GET", "/web/health", session).Body.String(); strings.Count(page, "No web password is set. You came in with a one-time link") != 2 {
		t.Errorf("the page does not say how to unpause:\n%s", page)
	}
	w := s.postDevices(unpausePath, session, s.unpauseForm(session, "alice", "")) // fresh from a link, no password set
	if w.Code != http.StatusSeeOther {
		t.Fatalf("%d\n%s", w.Code, w.Body)
	}
	stops, err := s.store.Stops()
	if err != nil || len(stops) != 1 || stops[0].Agent != "" {
		t.Errorf("still paused: %+v %v", stops, err)
	}
	// Fipni itself is still paused, so the page does not say "Unpaused".
	body(t, s.get("GET", w.Header().Get("Location"), session), http.StatusOK, []string{"Unpause Fipni"}, "Unpause alice", "It counts from now on")
}

// A page left open unpauses nothing that was paused after it, the kill switch or an
// agent: it says so, shows who paused it now, and that one has to be looked at first.
func TestAnOldHealthPageLeavesANewPauseAlone(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	for agent, pause := range map[string]func(by string) error{
		"":      func(by string) error { _, err := s.service.Stop(by); return err },
		"alice": func(string) error { _, err := s.store.Pause("alice", "60 changes in 10m"); return err },
	} {
		if err := pause("alice"); err != nil {
			t.Fatal(err)
		}
		old := s.unpauseForm(session, agent, goodPassword)
		if err := s.store.Resume(agent); err != nil {
			t.Fatal(err)
		}
		if err := pause("bob"); err != nil {
			t.Fatal(err)
		}
		w := s.postDevices(unpausePath, session, old)
		body(t, w, http.StatusConflict, []string{"Nothing was unpaused: it was unpaused and paused again since you opened this page", unpausePath}, "Unpaused.")
		if agent == "" {
			want(t, w, http.StatusConflict, "(by bob)")
		}
		if log, err := s.store.Activity("", 1); err != nil || log[0].Action == "resume" || s.may("alice") {
			t.Errorf("%q: unpaused by an old page: %+v %v", agent, log, err)
		}
		w = s.postDevices(unpausePath, session, s.unpauseForm(session, agent, goodPassword))
		if w.Code != http.StatusSeeOther || !s.may("alice") {
			t.Errorf("%q: with the page as it is now: %d", agent, w.Code)
		}
	}
}

// The form must say what to unpause, once: leaving the name out does not mean
// everyone.
func TestUnpauseNamesWhatItUnpauses(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	if _, err := s.service.Stop("alice"); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(url.Values){
		"no agent":            func(form url.Values) { form.Del("agent") },
		"two agents":          func(form url.Values) { form.Add("agent", "alice") },
		"no moment":           func(form url.Values) { form.Del("since") },
		"two moments":         func(form url.Values) { form.Add("since", "1") },
		"a moment in letters": func(form url.Values) { form.Set("since", "now") },
	} {
		form := s.unpauseForm(session, "", goodPassword)
		change(form)
		w := s.postDevices(unpausePath, session, form)
		if want(t, w, http.StatusBadRequest, "Nothing was unpaused: the form was too old"); s.may("bob") {
			t.Fatalf("%s: unpaused", name)
		}
	}
}

// Nobody but the person unpauses: not an agent with its key, not another site,
// not without the page's token, never by GET, and not once a link is no longer
// fresh while no password is set.
func TestUnpauseIsProtected(t *testing.T) {
	s := newSite(t)
	session := s.login()
	if _, err := s.service.Stop("alice"); err != nil {
		t.Fatal(err)
	}
	form := s.unpauseForm(session, "", "")
	want(t, s.postDevices(unpausePath, "", form), http.StatusUnauthorized, "Log in first")
	want(t, s.postDevices(unpausePath, "", form, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.key) }), http.StatusUnauthorized, "Log in first")
	want(t, s.postDevices(unpausePath, session, form, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }), http.StatusForbidden, "Nothing was unpaused")
	want(t, s.postDevices(unpausePath, session, url.Values{}), http.StatusForbidden, "Nothing was unpaused")
	want(t, s.get("GET", unpausePath, session), http.StatusMethodNotAllowed, "only shows")
	s.agedBy(core.WebLinkLife + 1)
	want(t, s.postDevices(unpausePath, session, form), http.StatusForbidden, "none is set")
	if s.may("bob") {
		t.Error("unpaused")
	}
	if w := s.postTheme(session, url.Values{"csrf": {s.csrf(session)}, "to": {"dark"}, "next": {unpausePath}}.Encode()); w.Header().Get("Location") != "/web/health" {
		t.Errorf("the theme button goes back to %q", w.Header().Get("Location"))
	}
}
