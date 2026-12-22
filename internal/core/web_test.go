package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/store"
)

var client = WebClient{Address: "192.0.2.9", Browser: "Firefox", System: "Linux"}

// The rules for a web name.
func TestCheckWebName(t *testing.T) {
	for name, ok := range map[string]bool{
		"me": true, "frída": true, strings.Repeat("a", MaxWebName): true, "two words": true,
		"": false, " me": false, "me ": false, strings.Repeat("a", MaxWebName+1): false,
		"me\n": false, "m\x00e": false, "me\u202e": false, "\xff": false,
	} {
		if err := CheckWebName(name); (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// The rules for a web password: 10 to 256 characters, counted as letters,
// not bytes.
func TestCheckWebPassword(t *testing.T) {
	for password, want := range map[string]error{
		strings.Repeat("a", MinWebPassword):          nil,
		strings.Repeat("ñ", MinWebPassword):          nil,
		strings.Repeat("a", MaxWebPassword):          nil,
		strings.Repeat("ñ", MaxWebPassword):          nil,
		strings.Repeat("a", MinWebPassword-1):        ErrWebPasswordShort,
		"":                                           ErrWebPasswordShort,
		strings.Repeat("a", MaxWebPassword+1):        ErrWebPasswordLong,
		strings.Repeat("a", MinWebPassword) + "\xff": ErrWebPasswordLong,
	} {
		if err := CheckWebPassword(password); !errors.Is(err, want) && !(err == nil && want == nil) {
			t.Errorf("%d characters: %v, want %v", len(password), err, want)
		}
	}
}

// SetWebPassword keeps only a hash, and refuses a name or password that
// breaks the rules without changing anything.
func TestSetWebPassword(t *testing.T) {
	s := newService(t)
	if _, err := SetWebPassword(s.store.Access, "me", "short"); !errors.Is(err, ErrWebPasswordShort) {
		t.Fatalf("a short password: %v", err)
	}
	if _, err := SetWebPassword(s.store.Access, " me", "a good long password"); !errors.Is(err, ErrWebName) {
		t.Fatalf("a bad name: %v", err)
	}
	if set, _ := s.WebPasswordSet(); set {
		t.Fatal("a refused password was set")
	}
	if _, err := SetWebPassword(s.store.Access, "me", "a good long password"); err != nil {
		t.Fatal(err)
	}
	user, hash, found, err := s.store.WebAdmin()
	if err != nil || !found || user != "me" || !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, "a good long password") {
		t.Fatalf("stored: %q %q %v %v", user, hash, found, err)
	}
}

// The login page: the right name and password start a 30-day session; a
// wrong password or name fails the same way, and each try is recorded. A
// wrong name is recorded as "".
func TestWebPasswordLogin(t *testing.T) {
	s := newService(t)
	if _, _, err := s.WebPasswordLogin("me", "a good long password", client); !errors.Is(err, store.ErrBadLogin) {
		t.Fatalf("with no password set: %v", err)
	}
	if _, err := SetWebPassword(s.store.Access, "me", "a good long password"); err != nil {
		t.Fatal(err)
	}
	for _, try := range []struct{ name, password string }{
		{"me", "a good long passwore"},
		{"Me", "a good long password"},
		{"a good long password", "me"},
		{"me", strings.Repeat("x", 5000)},
	} {
		if session, _, err := s.WebPasswordLogin(try.name, try.password, client); !errors.Is(err, store.ErrBadLogin) || session != "" {
			t.Errorf("%q / %d characters: %q %v", try.name, len(try.password), session, err)
		}
	}
	session, expires, err := s.WebPasswordLogin("me", "a good long password", client)
	if err != nil || session == "" {
		t.Fatalf("the right name and password: %v", err)
	}
	if d := time.Until(expires); d < WebSessionLife-time.Minute || d > WebSessionLife {
		t.Errorf("the session lasts %v", d)
	}
	got, ok, err := s.WebSession(session)
	if err != nil || !ok || got.How != store.HowPassword || got.Address != client.Address || got.Browser != "Firefox" || got.System != "Linux" {
		t.Fatalf("session: %+v %v %v", got, ok, err)
	}
	events, err := s.WebLoginEvents()
	if err != nil || len(events) != 6 { // the first, with no password set, too
		t.Fatalf("events: %+v %v", events, err)
	}
	if e := events[0]; e.Outcome != store.LoginSuccess || e.Username != "me" || e.Address != client.Address || e.How != store.HowPassword {
		t.Errorf("the success: %+v", e)
	}
	wantNames := []string{"me", "", "", "me"} // newest first: too long, two wrong names, a wrong password
	for i, want := range wantNames {
		e := events[4-i]
		if e.Outcome != store.LoginFailed || e.Username != want {
			t.Errorf("failure %d: %+v, want name %q", i, e, want)
		}
	}
	for _, e := range events {
		if strings.Contains(e.Username, "password") {
			t.Errorf("a password typed as a name was recorded: %+v", e)
		}
	}
}

// Changing the password logs every browser out, also one whose login with the
// old password is still being checked when it changes. Checking is slow, and
// one at a time, so of several logins at once the later ones are still waiting
// when the first is in; that is when this changes the password.
func TestPasswordChangedDuringALogin(t *testing.T) {
	s := newService(t)
	newHash := auth.HashPassword("a newer long password")
	for range 20 {
		if _, err := SetWebPassword(s.store.Access, "me", "a good long password"); err != nil {
			t.Fatal(err)
		}
		const logins = 8
		results := make(chan error, logins)
		for range logins {
			go func() {
				_, _, err := s.WebPasswordLogin("me", "a good long password", client)
				results <- err
			}()
		}
		if err := <-results; err != nil {
			t.Fatal(err)
		}
		if _, err := s.store.SetWebAdmin("me", newHash); err != nil {
			t.Fatal(err)
		}
		refused := 0
		for range logins - 1 {
			if err := <-results; errors.Is(err, store.ErrBadLogin) {
				refused++
			} else if err != nil {
				t.Fatal(err)
			}
		}
		if left, err := s.WebSessions(); err != nil || len(left) != 0 {
			t.Fatalf("%d browsers are still logged in with the old password: %v", len(left), err)
		}
		if refused > 0 {
			events, err := s.WebLoginEvents()
			if err != nil || events[0].Outcome != store.LoginFailed || events[0].Username != "me" {
				t.Errorf("a refused login is not recorded as one: %+v %v", events[0], err)
			}
			return
		}
	}
	t.Fatal("no login was ever under way when the password changed, so nothing was tested")
}

// A try the lockout refused is recorded as locked, with the name only if it
// is the web page's.
func TestWebLoginLocked(t *testing.T) {
	s := newService(t)
	if _, err := SetWebPassword(s.store.Access, "me", "a good long password"); err != nil {
		t.Fatal(err)
	}
	if err := s.WebLoginLocked("me", client); err != nil {
		t.Fatal(err)
	}
	if err := s.WebLoginLocked("my secret password", client); err != nil {
		t.Fatal(err)
	}
	events, _ := s.WebLoginEvents()
	if len(events) != 2 || events[0].Username != "" || events[1].Username != "me" ||
		events[0].Outcome != store.LoginLocked || events[1].Outcome != store.LoginLocked {
		t.Errorf("events: %+v", events)
	}
}

// The first-run setup: a live code opens it while no password is set; the
// name and password are checked before the code is used up; it works once.
func TestWebSetup(t *testing.T) {
	s := newService(t)
	code, _, err := NewWebSetupLink(s.store.Access, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.WebSetupCode(code); err != nil || !ok {
		t.Fatalf("a fresh setup code: %v %v", ok, err)
	}
	if ok, _ := s.WebSetupCode("fipni_login_" + strings.Repeat("0", 40)); ok {
		t.Error("an unknown code opens the setup page")
	}
	if _, _, err := s.WebSetup(code, "me", "short", client); !errors.Is(err, ErrWebPasswordShort) {
		t.Fatalf("a short password: %v", err)
	}
	if ok, _ := s.WebSetupCode(code); !ok {
		t.Fatal("a refused password used up the code")
	}
	session, _, err := s.WebSetup(code, "me", "a good long password", client)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, _ := s.WebSession(session); !ok || got.How != store.HowSetup {
		t.Fatalf("the setup's session: %+v %v", got, ok)
	}
	if _, _, err := s.WebPasswordLogin("me", "a good long password", client); err != nil {
		t.Errorf("the password from setup does not log in: %v", err)
	}
	other, _, _ := NewWebSetupLink(s.store.Access, time.Now())
	if ok, _ := s.WebSetupCode(other); ok {
		t.Error("the setup page opens after a password was set")
	}
	if _, _, err := s.WebSetup(other, "intruder", "another long password", client); !errors.Is(err, store.ErrWebAdminSet) {
		t.Errorf("a second setup: %v", err)
	}
	if _, _, err := s.WebPasswordLogin("intruder", "another long password", client); err == nil {
		t.Error("a second setup changed the password")
	}
}

// A setup link from "fipni serve" lasts an hour; one from "fipni web" ten
// minutes.
func TestWebLinkLives(t *testing.T) {
	s := newService(t)
	now := time.Now()
	if _, expires, _ := NewWebSetupLink(s.store.Access, now); !expires.Equal(now.Add(time.Hour)) {
		t.Errorf("setup link until %v", expires)
	}
	if _, expires, _ := NewWebLink(s.store.Access, now); !expires.Equal(now.Add(10 * time.Minute)) {
		t.Errorf("login link until %v", expires)
	}
}

// A right password confirms nothing if this browser was logged out, or the
// password changed, while it was being checked. As in the test of a login above,
// of several at once the later ones are still waiting when the first is done.
func TestLoggedOutDuringAConfirmation(t *testing.T) {
	s := newService(t)
	for range 20 {
		if _, err := SetWebPassword(s.store.Access, "me", "a good long password"); err != nil {
			t.Fatal(err)
		}
		session, _, err := s.WebPasswordLogin("me", "a good long password", client)
		if err != nil {
			t.Fatal(err)
		}
		browser := client
		browser.Session = session
		const tries = 8
		results := make(chan error, tries)
		for range tries {
			go func() {
				_, err := s.WebConfirm("a good long password", browser)
				results <- err
			}()
		}
		if err := <-results; err != nil {
			t.Fatal(err)
		}
		if _, err := s.WebLogoutAll(); err != nil {
			t.Fatal(err)
		}
		over := 0
		for range tries - 1 {
			if err := <-results; errors.Is(err, store.ErrWebSessionOver) {
				over++
			} else if err != nil {
				t.Fatal(err)
			}
		}
		if over > 0 {
			return
		}
	}
	t.Fatal("no password was ever being checked when the browser was logged out, so nothing was tested")
}
