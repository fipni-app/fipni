package web_test

import (
	"database/sql"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

const goodPassword = "a good long password"

// saveSettings sends one form of the Settings page, filled in like the page's own:
// pairs are a setting's name and what is typed; what is not named stays as it is.
func (s *site) saveSettings(session, password string, pairs ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	form := url.Values{"csrf": {s.csrf(session)}, "password": {password}}
	shown := s.get("GET", "/web/settings", session).Body.String()
	for i := 0; i < len(pairs); i += 2 {
		m := regexp.MustCompile(`name="was_` + pairs[i] + `" value="([^"]*)"`).FindStringSubmatch(shown)
		if m == nil {
			s.t.Fatalf("the page has no field %s", pairs[i])
		}
		form.Set("was_"+pairs[i], m[1])
		form.Set(pairs[i], pairs[i+1])
	}
	return s.postDevices("/web/settings/save", session, form)
}

func (s *site) csrf(session string) string {
	s.t.Helper()
	return pageCSRF(s.t, s.get("GET", "/web/meter", session).Body.String())
}

// saved checks that a form was taken, and what the page then says.
func (s *site) saved(w *httptest.ResponseRecorder, session, says string) {
	s.t.Helper()
	to := w.Header().Get("Location")
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(to, "/web/settings?done=") {
		s.t.Fatalf("%d %q\n%s", w.Code, to, w.Body)
	}
	want(s.t, s.get("GET", to, session), http.StatusOK, says)
}

func (s *site) configFile() string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, "config.json"))
	if err != nil && !os.IsNotExist(err) {
		s.t.Fatal(err)
	}
	return string(data)
}

// The page shows every setting with its help, marks what is not the default,
// and only shows the four that are not changed here. Only a logged-in browser
// sees it, and it is in the menu.
func TestSettingsPage(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.BackupKeep = 5; c.ApprovalFor = config.ApprovalAllChanges })
	want(t, s.get("GET", "/web/settings", ""), http.StatusUnauthorized, "Log in first")
	session := s.login()
	want(t, s.get("GET", "/web/", session), http.StatusOK, `<a href="/web/settings">Settings</a>`)
	body(t, s.get("GET", "/web/settings", session), http.StatusOK, []string{
		`<label for="depth_warning">Warn about folders this deep</label>`,
		`<input type="number" min="1" id="backup_keep" name="backup_keep" value="5"`,
		`<label for="backup_keep">Scheduled backups to keep</label> <span class="path">backup_keep</span> <span class="pill">Changed from default</span>`,
		"Default: 14", `name="reset" value="backup_keep"`,
		`<option value="all_changes" selected>Every change</option>`, "Default: Changes to another agent&#39;s page",
		"<strong>Address on this computer</strong>", "127.0.0.1:8765", s.dir + "-backups",
	}, `name="listen"`, `name="network_listen"`, `name="network_names"`, `name="backup_dir"`,
		`name="reset" value="depth_warning"`, "Default: 10", "<script")

	es := newSiteWith(t, "es", nil)
	want(t, es.get("GET", "/web/settings", es.login()), http.StatusOK, "Avisar de carpetas así de profundas")
}

// An everyday setting is saved in one step and counts at once; Reset puts it back.
func TestSaveAnEverydaySetting(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	s.saved(s.saveSettings(session, "", "depth_warning", "3"), session, "Saved. It counts from now on.")
	if got := s.service.Settings().DepthWarning; got != 3 || s.configFile() != "{\n  \"depth_warning\": 3\n}\n" {
		t.Errorf("depth_warning %d, %s", got, s.configFile())
	}
	page := s.get("GET", "/web/settings", session)
	body(t, page, http.StatusOK, []string{`name="reset" value="depth_warning"`}, "since Fipni started")
	// The Enter key presses a form's first button: that must never be a Reset.
	for _, form := range strings.Split(page.Body.String(), `<form class="settings"`)[1:] {
		if first := regexp.MustCompile(`<button[^>]*>`).FindString(form); !strings.Contains(first, `class="unseen"`) || strings.Contains(first, "reset") {
			t.Errorf("a form's first button is %s", first)
		}
	}
	s.saved(s.postDevices("/web/settings/save", session, url.Values{"csrf": {s.csrf(session)}, "reset": {"depth_warning"},
		"depth_warning": {"77"}, "was_depth_warning": {"3"}}), session, "Back to its default.")
	if got := s.service.Settings().DepthWarning; got != 10 || s.configFile() != "{}\n" {
		t.Errorf("after the reset: %d, %s", got, s.configFile())
	}
	s.saved(s.saveSettings(session, "", "depth_warning", "10"), session, "Nothing to save")
}

// What matters for safety asks for the web password: without it, or with a wrong
// one, nothing changes, the page says why and keeps what was typed, never the
// password. A wrong one is on the health page. With it, the change is made.
func TestImportantSettingsAskForThePassword(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	want(t, s.get("GET", "/web/settings", session), http.StatusOK, `<input type="password" name="password"`)

	body(t, s.saveSettings(session, "", "approval_for", "nothing"), http.StatusForbidden,
		[]string{"Nothing was changed: this change asks for the web password", `<option value="nothing" selected>`})
	body(t, s.saveSettings(session, "not the password", "approval_for", "nothing"), http.StatusForbidden,
		[]string{"Nothing was changed: wrong web password", `<option value="nothing" selected>`}, "not the password")
	body(t, s.postDevices("/web/settings/save", session, url.Values{"csrf": {s.csrf(session)}, "reset": {"approval_for"}}),
		http.StatusForbidden, []string{"asks for the web password"})
	if s.service.Settings().ApprovalFor != config.ApprovalOthersPages || s.configFile() != "" {
		t.Fatalf("changed without the password: %s", s.configFile())
	}
	want(t, s.get("GET", "/web/health", session), http.StatusOK, "password asked for a change")

	s.saved(s.saveSettings(session, goodPassword, "approval_for", "nothing"), session, "Saved.")
	if s.service.Settings().ApprovalFor != config.ApprovalNothing {
		t.Error("not changed with the password")
	}
	log, err := s.store.Activity("", 5)
	if err != nil || log[0].Action != "settings_changed" || log[0].Detail != "approval_for" {
		t.Errorf("activity log: %+v %v", log, err)
	}
}

// A right password takes its try back: many changes in a row lock nobody out.
func TestRightPasswordsOnSettingsAreNotCounted(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	for i := range 7 {
		s.saved(s.saveSettings(session, goodPassword, "backup_keep", strconv.Itoa(20+i)), session, "Saved.")
	}
}

// Wrong passwords here and on the login page count together: this page is no
// second place to guess at, and five wrong ones lock both, even for the right one.
func TestThePasswordHereLocksLikeTheLoginPage(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	at := from("192.0.2.30:1000")
	session := s.passwordSession("192.0.2.30:1000")
	post := func(password string) *httptest.ResponseRecorder {
		return s.postDevices("/web/settings/save", session, url.Values{"csrf": {s.csrf(session)}, "password": {password},
			"backup_keep": {"3"}, "was_backup_keep": {"14"}}, at)
	}
	for range 3 {
		want(t, post("wrong"), http.StatusForbidden, "wrong web password")
	}
	token := s.formToken()
	for range 2 {
		want(t, s.postLogin("me", "wrong", token, at), http.StatusUnauthorized, "Wrong name or password")
	}
	want(t, post(goodPassword), http.StatusTooManyRequests, "too many wrong tries")
	want(t, s.postLogin("me", goodPassword, token, at), http.StatusTooManyRequests, "Too many wrong tries")
	if s.service.Settings().BackupKeep != 14 {
		t.Error("changed while locked")
	}
	// The health page tells the person of that one too.
	events, err := s.store.LoginEvents()
	if err != nil || !slices.ContainsFunc(events, func(e store.LoginEvent) bool {
		return e.How == store.HowConfirm && e.Outcome == store.LoginLocked && e.Username == "me" && e.Address == "192.0.2.30"
	}) {
		t.Errorf("the refused try is not recorded: %+v %v", events, err)
	}
	// An everyday setting needs no password, so the lock does not touch it.
	s.saved(s.saveSettings(session, "", "todo_stale_days", "7"), session, "Saved.")
}

// While no web password is set, a browser that a one-time link let in may save
// important changes for ten minutes; later, it is told how to go on.
func TestWithNoPasswordSetAFreshLinkCounts(t *testing.T) {
	s := newSite(t)
	session := s.login()
	want(t, s.get("GET", "/web/settings", session), http.StatusOK, "No web password is set. You came in with a one-time link")
	s.saved(s.saveSettings(session, "", "backup_keep", "3"), session, "Saved.")

	s.agedBy(core.WebLinkLife + time.Second)
	want(t, s.get("GET", "/web/settings", session), http.StatusOK, "and none is set. On Fipni&#39;s computer, run fipni web password")
	want(t, s.saveSettings(session, "", "backup_keep", "4"), http.StatusForbidden, "and none is set")
	if got := s.service.Settings().BackupKeep; got != 3 {
		t.Errorf("backup_keep %d, want 3", got)
	}
	s.saved(s.saveSettings(session, "", "depth_warning", "4"), session, "Saved.")
}

// Only a link is as good as the password: a session that began with a password
// does not count, however new it is, should there be none any more.
func TestOnlyALinkStandsInForThePassword(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	s.database("DELETE FROM web_admin")
	want(t, s.saveSettings(session, "", "backup_keep", "3"), http.StatusForbidden, "and none is set")
}

// agedBy makes every session look as if it had started that much earlier.
func (s *site) agedBy(age time.Duration) {
	s.t.Helper()
	s.database("UPDATE web_sessions SET created = ?", time.Now().Add(-age).UnixNano())
}

// database changes the site's database behind Fipni's back.
func (s *site) database(change string, values ...any) {
	s.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(s.dir, store.DatabaseName))
	if err != nil {
		s.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(change, values...); err != nil {
		s.t.Fatal(err)
	}
}

// Once a password is set, a fresh link no longer stands in for it.
func TestAFreshLinkDoesNotReplaceASetPassword(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.login()
	want(t, s.saveSettings(session, "", "backup_keep", "3"), http.StatusForbidden, "this change asks for the web password")
	s.saved(s.saveSettings(session, goodPassword, "backup_keep", "3"), session, "Saved.")
}

// The form is taken only by POST, from a logged-in browser, from this site and
// with the session's token; what is only shown is refused, even with the password.
func TestTheSettingsFormIsProtected(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	good := func() url.Values {
		return url.Values{"csrf": {s.csrf(session)}, "depth_warning": {"3"}, "was_depth_warning": {"10"}, "password": {goodPassword}}
	}
	const path = "/web/settings/save"
	want(t, s.get("GET", path, session), http.StatusMethodNotAllowed, "only shows")
	want(t, s.postDevices(path, "", good()), http.StatusUnauthorized, "Log in first")
	want(t, s.postDevices(path, session, good(), func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }), http.StatusForbidden, "Nothing was changed")
	want(t, s.postDevices(path, session, good(), func(r *http.Request) { r.Header.Del("Origin"); r.Header.Del("Sec-Fetch-Site") }), http.StatusForbidden, "Nothing was changed")
	want(t, s.postDevices(path, session, good(), func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }), http.StatusForbidden, "Nothing was changed")
	bad := good()
	bad.Set("csrf", strings.Repeat("0", len(bad.Get("csrf"))))
	want(t, s.postDevices(path, session, bad), http.StatusForbidden, "Nothing was changed")
	want(t, s.postDevices(path, session, url.Values{"csrf": {s.csrf(session)}, "x": {strings.Repeat("a", 17<<10)}}), http.StatusBadRequest, "Nothing was changed")
	key := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.key) }
	want(t, s.postDevices(path, "", good(), key), http.StatusUnauthorized, "Log in first")
	for _, name := range []string{"listen", "network_listen", "network_names", "backup_dir"} {
		form := good()
		form.Set(name, "127.0.0.1:1")
		want(t, s.postDevices(path, session, form), http.StatusBadRequest, name+" cannot be changed on this page")
		want(t, s.postDevices(path, session, url.Values{"csrf": {s.csrf(session)}, "reset": {name}, "password": {goodPassword}}), http.StatusBadRequest, name+" cannot be changed on this page")
	}
	want(t, s.postDevices(path, session, url.Values{"csrf": {s.csrf(session)}, "reset": {"nonsense"}}), http.StatusBadRequest, "is not a setting")
	if s.configFile() != "" || s.service.Settings().DepthWarning != 10 {
		t.Errorf("something was changed: %s", s.configFile())
	}
}

// A page left open does not undo what was changed since: only what the person
// changed in it is sent on.
func TestAnOldSettingsPageUndoesNothing(t *testing.T) {
	s := newSite(t)
	session := s.login()
	form := url.Values{"csrf": {s.csrf(session)}, "depth_warning": {"10"}, "was_depth_warning": {"10"}, "todo_stale_days": {"9"}, "was_todo_stale_days": {"30"}}
	s.saved(s.saveSettings(session, "", "depth_warning", "4"), session, "Saved.")
	s.saved(s.postDevices("/web/settings/save", session, form), session, "Saved.")
	if c := s.service.Settings(); c.DepthWarning != 4 || c.TodoStaleDays != 9 {
		t.Errorf("%+v", c)
	}
}

// formOf is the form of the Settings page that holds a field, with every value as
// a browser would send it back.
func formOf(t *testing.T, page, field string) url.Values {
	t.Helper()
	attribute := func(tag, name string) string {
		if m := regexp.MustCompile(` ` + name + `="([^"]*)"`).FindStringSubmatch(tag); m != nil {
			return html.UnescapeString(m[1])
		}
		return ""
	}
	for _, form := range regexp.MustCompile(`(?s)<form class="settings"[^>]*>.*?</form>`).FindAllString(page, -1) {
		if !strings.Contains(form, ` name="`+field+`"`) {
			continue
		}
		out := url.Values{}
		for _, input := range regexp.MustCompile(`<input [^>]*>`).FindAllString(form, -1) {
			out.Set(attribute(input, "name"), attribute(input, "value"))
		}
		for _, choice := range regexp.MustCompile(`(?s)(<select [^>]*>)(.*?)</select>`).FindAllStringSubmatch(form, -1) {
			selected := regexp.MustCompile(`<option value="[^"]*" selected>`).FindString(choice[2])
			out.Set(attribute(choice[1], "name"), attribute(selected, "value"))
		}
		return out
	}
	t.Fatalf("no form with %s:\n%s", field, page)
	return nil
}

// After a refusal, the page keeps what the person changed and shows the rest as it
// is now. Sent again, with the password this time, it changes what they changed
// and leaves alone what was changed elsewhere since the page was opened.
func TestTryingAgainUndoesNothing(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	const path = "/web/settings/save"
	for _, c := range []struct {
		name     string
		first    map[string]string // what the first try gets wrong
		status   int
		approval string // set elsewhere, while the page is open
	}{
		{"no password", map[string]string{"brake_changes": "90"}, http.StatusForbidden, config.ApprovalAllChanges},
		{"a wrong value", map[string]string{"brake_changes": "none", "password": goodPassword}, http.StatusBadRequest, config.ApprovalNothing},
		{"a Reset with no password", map[string]string{"brake_changes": "70", "brake_window": "20m", "reset": "brake_window"}, http.StatusForbidden, config.ApprovalAllChanges},
	} {
		old := formOf(t, s.get("GET", "/web/settings", session).Body.String(), "brake_changes")
		s.saved(s.saveSettings(session, goodPassword, "approval_for", c.approval), session, "Saved.")
		for name, value := range c.first {
			old.Set(name, value)
		}
		w := s.postDevices(path, session, old)
		body(t, w, c.status, []string{"Nothing was changed"}, "changed elsewhere")
		again := formOf(t, w.Body.String(), "brake_changes")
		if got := again["approval_for"][0]; got != c.approval || again.Get("was_approval_for") != c.approval || again.Get("brake_changes") != c.first["brake_changes"] {
			t.Errorf("%s: the page shows approval_for %q and brake_changes %q", c.name, got, again.Get("brake_changes"))
		}
		again.Set("brake_changes", "9")
		again.Set("password", goodPassword)
		s.saved(s.postDevices(path, session, again), session, "Saved.")
		if now := s.service.Settings(); now.ApprovalFor != c.approval || now.BrakeChanges != 9 || !strings.Contains(s.configFile(), `"approval_for": "`+c.approval+`"`) {
			t.Errorf("%s: after trying again: %+v\n%s", c.name, now, s.configFile())
		}
		if log, err := s.store.Activity("", 1); err != nil || log[0].Detail != "brake_changes" {
			t.Errorf("%s: the activity log: %+v %v", c.name, log, err)
		}
		s.saved(s.saveSettings(session, goodPassword, "brake_changes", "60", "approval_for", config.ApprovalOthersPages), session, "Saved.")
	}
}

// If the setting they changed is itself another one by now, the page says so.
func TestTryingAgainSaysWhatChangedElsewhere(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	old := formOf(t, s.get("GET", "/web/settings", session).Body.String(), "approval_for")
	s.saved(s.saveSettings(session, goodPassword, "approval_for", config.ApprovalAllChanges), session, "Saved.")
	old.Set("approval_for", config.ApprovalNothing)
	w := s.postDevices("/web/settings/save", session, old)
	body(t, w, http.StatusForbidden, []string{"This was changed elsewhere since you opened the page: it is now Every change.", `<option value="nothing" selected>`})
}

// A mistake in a value says which one, keeps what was typed and costs no try of
// the password. A mistake in config.json itself is shown too.
func TestSettingsMistakes(t *testing.T) {
	s := newSite(t)
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	for range 7 {
		body(t, s.saveSettings(session, "wrong", "backup_every", `soon"><b>`), http.StatusBadRequest,
			[]string{`Nothing was changed: backup_every must be`, `value="soon&#34;&gt;&lt;b&gt;"`}, "wrong web password", "<b>")
	}
	s.saved(s.saveSettings(session, goodPassword, "backup_every", "6h"), session, "Saved.")

	if err := os.WriteFile(filepath.Join(s.dir, "config.json"), []byte(`{"backup_kep": 3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	want(t, s.get("GET", "/web/settings", session), http.StatusOK, "config.json has a mistake")
	want(t, s.saveSettings(session, "", "depth_warning", "3"), http.StatusBadRequest, "nothing was written to it")
	want(t, s.get("GET", "/web/settings?done=%3Cb%3E", session), http.StatusOK, "Settings")
}

// With the AI helper sending text to another computer, the page says so.
func TestSettingsSayWhereTextGoes(t *testing.T) {
	const warning = "is not this computer, so page text"
	s := newSiteWith(t, "en", func(c *config.Config) { c.AIURL, c.AIModel = "http://192.0.2.9:1234", "m" })
	want(t, s.get("GET", "/web/settings", s.login()), http.StatusOK, "http://192.0.2.9:1234 "+warning)
	here := newSiteWith(t, "en", func(c *config.Config) { c.AIURL, c.AIModel = "http://127.0.0.1:1234", "m" })
	body(t, here.get("GET", "/web/settings", here.login()), http.StatusOK, nil, warning)
}

// The Settings' forms send a browser back to Settings, not to an address that only
// takes a POST.
func TestTheThemeButtonAfterARefusedSettingsForm(t *testing.T) {
	s := newSite(t)
	session := s.login()
	w := s.postTheme(session, url.Values{"csrf": {s.csrf(session)}, "to": {"dark"}, "next": {"/web/settings/save"}}.Encode())
	if got := w.Header().Get("Location"); got != "/web/settings" {
		t.Errorf("back to %q", got)
	}
}

// The page says when a change was made but the disk did not confirm it; it does
// not say that nothing was changed.
func TestSavedButNotConfirmedByTheDisk(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder that can be written to but not read")
	}
	s := newSite(t)
	session := s.login()
	if err := os.Chmod(s.dir, 0o300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(s.dir, 0o700)
	w := s.saveSettings(session, "", "depth_warning", "4")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("%d: %s", w.Code, w.Body)
	}
	body(t, s.get("GET", w.Header().Get("Location"), session), http.StatusOK,
		[]string{"Saved, and in use now. But the disk did not confirm it"}, "Nothing was changed")
	if s.service.Settings().DepthWarning != 4 || !strings.Contains(s.configFile(), `"depth_warning": 4`) {
		t.Errorf("in use: %d; the file: %s", s.service.Settings().DepthWarning, s.configFile())
	}
}
