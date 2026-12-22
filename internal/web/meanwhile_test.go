package web_test

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/settings"
	"github.com/fipni-app/fipni/internal/store"
)

// arriving does something the moment a form's text begins to arrive: after the
// first look at who sent it, and before anything is done with it.
type arriving struct {
	io.ReadCloser
	then func()
}

func (a *arriving) Read(p []byte) (int, error) {
	if a.then != nil {
		a.then()
		a.then = nil
	}
	return a.ReadCloser.Read(p)
}

func whileItArrives(then func()) func(*http.Request) {
	return func(r *http.Request) { r.Body = &arriving{r.Body, then} }
}

// A browser that is logged out while its form is still arriving changes nothing
// any more, also with the right password, and nothing in the activity log says
// that it did.
func TestLoggedOutWhileAFormArrives(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	s.setPassword("me", goodPassword)
	s.saved(s.button("/web/settings/backup", s.login(), goodPassword), s.login(), "A backup was made")
	if _, err := s.service.Stop("alice"); err != nil {
		t.Fatal(err)
	}
	for path, form := range map[string]url.Values{
		"/web/settings/save":     {"backup_keep": {"9"}, "was_backup_keep": {"14"}},
		"/web/settings/save?2":   {"depth_warning": {"9"}, "was_depth_warning": {"10"}},
		"/web/settings/password": {"web_name": {"me"}, "new": {newPassword}, "again": {newPassword}},
		"/web/settings/backup":   {},
		"/web/settings/download": {},
		"/web/settings/test-ai":  {},
		unpausePath:              s.unpauseForm(s.login(), "", goodPassword),
		"/web/devices/revoke":    {"id": {"1"}},
	} {
		session := s.passwordSession("192.0.2.30:1000")
		form.Set("csrf", s.csrf(session))
		form.Set("password", goodPassword)
		w := s.postDevices(path, session, form, whileItArrives(func() {
			if _, err := s.service.WebLogoutAll(); err != nil {
				t.Error(err)
			}
		}))
		body(t, w, http.StatusUnauthorized, []string{"Log in first"})
		if log, err := s.store.Activity("", 1); err != nil || log[0].Action != "web_logout_all" {
			t.Errorf("%s: after the logout, the activity log says %+v %v", path, log, err)
		}
	}
	if c := s.service.Settings(); c.BackupKeep != 14 || c.DepthWarning != 10 || s.configFile() != "" {
		t.Errorf("settings changed: %+v %s", c, s.configFile())
	}
	if n := len(zips(t, dir)); n != 1 || s.may("bob") {
		t.Errorf("%d backups, want 1; bob is let in: %v", n, s.may("bob"))
	}
	if w := s.postLogin("me", goodPassword, s.formToken()); w.Code != http.StatusSeeOther {
		t.Errorf("the password changed: %d", w.Code)
	}
}

// What was confirmed is looked at once more just before it is done. A browser
// logged out after its password was found right changes no setting, gets no backup
// and unpauses nobody.
func TestLoggedOutAfterTheConfirmation(t *testing.T) {
	s := newSiteWith(t, "en", func(c *config.Config) { c.BackupKeep = 5 })
	dir := s.withBackups()
	s.setPassword("me", goodPassword)
	s.saved(s.button("/web/settings/backup", s.login(), goodPassword), s.login(), "A backup was made")
	if len(zips(t, dir)) != 1 {
		t.Fatal("no backup")
	}
	if _, err := s.service.Stop("alice"); err != nil {
		t.Fatal(err)
	}
	client := core.WebClient{Session: s.passwordSession("192.0.2.30:1000")}
	proof, err := s.service.WebConfirm(goodPassword, client)
	if err != nil {
		t.Fatal(err)
	}
	holds := func() error { return s.service.WebProofHolds(proof) }
	if err := holds(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.WebLogoutAll(); err != nil {
		t.Fatal(err)
	}

	if _, err := s.manager.Change([]settings.Change{{Name: "backup_keep", Value: "9"}}, holds); !errors.Is(err, store.ErrWebSessionOver) {
		t.Errorf("changing a setting: %v", err)
	}
	if s.service.Settings().BackupKeep != 5 || s.configFile() != "" {
		t.Errorf("a setting changed: %s", s.configFile())
	}
	if file, _, err := s.manager.OpenLatestBackup(holds); !errors.Is(err, store.ErrWebSessionOver) || file != nil {
		t.Errorf("opening the latest backup: %v %v", file, err)
	}
	stops, err := s.store.Stops()
	if err != nil || len(stops) != 1 {
		t.Fatalf("%+v %v", stops, err)
	}
	if err := s.service.PersonResume(stops[0], proof); !errors.Is(err, store.ErrWebSessionOver) || s.may("bob") {
		t.Errorf("unpausing: %v", err)
	}
	if log, err := s.store.Activity("", 1); err != nil || log[0].Action != "web_logout_all" {
		t.Errorf("the activity log says %+v %v", log, err)
	}
}
