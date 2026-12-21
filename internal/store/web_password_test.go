package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newSession(token, how string, expires time.Time) NewSession {
	return NewSession{TokenHash: token, Expires: expires, Address: "192.0.2.7", Browser: "Firefox", System: "Linux", How: how}
}

// The web name and password: none at first; setting them and changing them
// are logged, and each logs out every browser.
func TestWebAdminSetAndChanged(t *testing.T) {
	s := open(t, t.TempDir())
	if _, _, found := mustAdmin(t)(s.WebAdmin()); found {
		t.Fatal("a new install has a web password")
	}
	for _, token := range []string{"a", "b"} {
		linkLogin(t, s, newSession(token, HowLink, time.Now().Add(time.Hour)))
	}
	saveCode(t, s, "a setup link shown before")
	if ended := must[int64](t)(s.SetWebAdmin("me", "hash-1")); ended != 2 {
		t.Errorf("setting the password ended %d sessions, want 2", ended)
	}
	if must[bool](t)(s.ValidSession("a")) || must[bool](t)(s.ValidSession("b")) {
		t.Fatal("a browser is still logged in after the password was set")
	}
	if must[bool](t)(s.LoginCodeValid("a setup link shown before")) {
		t.Error("a link from before the password was set still works")
	}
	user, hash, found := mustAdmin(t)(s.WebAdmin())
	if !found || user != "me" || hash != "hash-1" {
		t.Fatalf("web admin: %q %q %v", user, hash, found)
	}

	if err := s.StartWebSession(newSession("c", HowPassword, time.Now().Add(time.Hour)), "me", "hash-1"); err != nil {
		t.Fatal(err)
	}
	saveCode(t, s, "a link made before")
	if ended := must[int64](t)(s.SetWebAdmin("other", "hash-2")); ended != 1 {
		t.Errorf("changing the password ended %d sessions, want 1", ended)
	}
	if must[bool](t)(s.ValidSession("c")) {
		t.Fatal("a browser is still logged in after the password was changed")
	}
	if must[bool](t)(s.LoginCodeValid("a link made before")) {
		t.Error("a link from before the password was changed still works")
	}
	if user, hash, _ := mustAdmin(t)(s.WebAdmin()); user != "other" || hash != "hash-2" {
		t.Fatalf("after the change: %q %q", user, hash)
	}
	// Both are in the activity log, without the name: agents can read the log.
	var actions []string
	for _, e := range must[[]Entry](t)(s.Activity("", 10)) {
		if strings.HasPrefix(e.Action, "web_password_") {
			actions = append(actions, e.Action)
			if e.Detail != "" {
				t.Errorf("%s says %q, want nothing", e.Action, e.Detail)
			}
		}
	}
	if len(actions) != 2 || actions[0] != "web_password_changed" || actions[1] != "web_password_set" {
		t.Errorf("in the log: %q", actions)
	}
}

// A login whose password was checked against a hash that is no longer the
// stored one starts no session and records no success: the password was
// changed, or cleared by a restore, while it was being checked.
func TestNoSessionForAPasswordChangedMeanwhile(t *testing.T) {
	s := open(t, t.TempDir())
	start := func(token, hash string) error {
		return s.StartWebSession(newSession(token, HowPassword, time.Now().Add(time.Hour)), "me", hash)
	}
	wantErr(t, start("early", "hash-1"), ErrBadLogin)
	if _, err := s.SetWebAdmin("me", "hash-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetWebAdmin("me", "hash-2"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, start("late", "hash-1"), ErrBadLogin)
	if len(must[[]WebSession](t)(s.WebSessions())) != 0 || len(must[[]LoginEvent](t)(s.LoginEvents())) != 0 {
		t.Fatal("a login with the password from before the change started a session, or is recorded as one")
	}
	if err := start("now", "hash-2"); err != nil {
		t.Fatal(err)
	}
	if !must[bool](t)(s.ValidSession("now")) {
		t.Error("a login with the password as it is now started no session")
	}
}

// The first-run setup works once, with a live code, and only while no
// password is set. It ends every other code. Refused, it uses nothing up.
func TestSetupWebAdminOnce(t *testing.T) {
	s := open(t, t.TempDir())
	saveCode(t, s, "code-1")
	saveCode(t, s, "code-2")
	wantErr(t, s.SetupWebAdmin("unknown", "me", "hash", newSession("x", HowSetup, time.Now().Add(time.Hour))), ErrBadLogin)
	if _, _, found := mustAdmin(t)(s.WebAdmin()); found {
		t.Fatal("a wrong code set the password")
	}
	if err := s.SetupWebAdmin("code-1", "me", "hash", newSession("s1", HowSetup, time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if user, hash, found := mustAdmin(t)(s.WebAdmin()); !found || user != "me" || hash != "hash" {
		t.Fatalf("after setup: %q %q %v", user, hash, found)
	}
	got, ok := mustSession(t)(s.WebSession("s1"))
	if !ok || got.How != HowSetup || got.Browser != "Firefox" || got.System != "Linux" || got.Address != "192.0.2.7" {
		t.Fatalf("the setup's session: %+v %v", got, ok)
	}
	if must[bool](t)(s.LoginCodeValid("code-2")) {
		t.Error("another link from before the setup still works")
	}
	saveCode(t, s, "code-2")
	wantErr(t, s.SetupWebAdmin("code-2", "intruder", "hash-2", newSession("s2", HowSetup, time.Now().Add(time.Hour))), ErrWebAdminSet)
	if user, _, _ := mustAdmin(t)(s.WebAdmin()); user != "me" {
		t.Fatalf("setup ran twice: %q", user)
	}
	if !must[bool](t)(s.LoginCodeValid("code-2")) {
		t.Error("a refused setup used up its code")
	}
	if must[bool](t)(s.LoginCodeValid("code-1")) {
		t.Error("the setup's code still works")
	}
	if must[bool](t)(s.ValidSession("s2")) {
		t.Error("a refused setup started a session")
	}
	events := must[[]LoginEvent](t)(s.LoginEvents())
	if len(events) != 1 || events[0].How != HowSetup || events[0].Outcome != LoginSuccess || events[0].Username != "me" {
		t.Errorf("login events: %+v", events)
	}
}

// A code is valid until it expires; asking does not use it up.
func TestLoginCodeValid(t *testing.T) {
	s := open(t, t.TempDir())
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.Access.now = func() time.Time { return clock }
	if err := s.SaveLoginCode("code", clock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if !must[bool](t)(s.LoginCodeValid("code")) {
			t.Fatal("a live code is not valid")
		}
	}
	if must[bool](t)(s.LoginCodeValid("other")) {
		t.Error("an unknown code is valid")
	}
	clock = clock.Add(time.Hour)
	if must[bool](t)(s.LoginCodeValid("code")) {
		t.Error("an expired code is valid")
	}
}

// Only the newest KeepLoginEvents tries to log in are kept, newest first.
func TestLoginEventsKeepTheNewest(t *testing.T) {
	s := open(t, t.TempDir())
	start := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for i := range KeepLoginEvents + 10 {
		if err := s.RecordLogin(LoginEvent{At: start.Add(time.Duration(i) * time.Minute), Address: fmt.Sprint(i), How: HowPassword, Outcome: LoginFailed}); err != nil {
			t.Fatal(err)
		}
	}
	events := must[[]LoginEvent](t)(s.LoginEvents())
	if len(events) != KeepLoginEvents {
		t.Fatalf("%d kept, want %d", len(events), KeepLoginEvents)
	}
	if events[0].Address != fmt.Sprint(KeepLoginEvents+9) || events[len(events)-1].Address != "10" {
		t.Errorf("kept from %s to %s", events[0].Address, events[len(events)-1].Address)
	}
	if !events[0].At.Equal(start.Add(time.Duration(KeepLoginEvents+9) * time.Minute)) {
		t.Errorf("time: %v", events[0].At)
	}
}

// Tries that worked and tries that did not are counted apart: a flood of wrong
// ones, or of tries refused by the lockout, pushes no login off the list, and
// logins push off no wrong try.
func TestLoginEventsKeepLoginsThroughAFlood(t *testing.T) {
	s := open(t, t.TempDir())
	record := func(n int, address, outcome string) {
		t.Helper()
		for range n {
			if err := s.RecordLogin(LoginEvent{At: time.Now(), Address: address, How: HowPassword, Outcome: outcome}); err != nil {
				t.Fatal(err)
			}
		}
	}
	record(1, "first", LoginFailed)
	record(2, "mine", LoginSuccess)
	record(KeepLoginEvents-1, "flood", LoginLocked)
	count := func() map[string]int {
		n := map[string]int{}
		for _, e := range must[[]LoginEvent](t)(s.LoginEvents()) {
			n[e.Address]++
		}
		return n
	}
	if n := count(); n["first"] != 1 || n["mine"] != 2 || n["flood"] != KeepLoginEvents-1 {
		t.Fatalf("kept: %v", n)
	}
	record(10, "flood", LoginFailed)
	if n := count(); n["first"] != 0 || n["mine"] != 2 || n["flood"] != KeepLoginEvents {
		t.Errorf("after more wrong tries: %v", n)
	}
	record(KeepLoginEvents, "later", LoginSuccess)
	if n := count(); n["mine"] != 0 || n["later"] != KeepLoginEvents || n["flood"] != KeepLoginEvents {
		t.Errorf("after more logins: %v", n)
	}
}

// The list of signed-in devices: live sessions only, the one seen last first.
// One can be ended by its number, or all at once; each is logged.
func TestWebSessionsListedAndEnded(t *testing.T) {
	s := open(t, t.TempDir())
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.Access.now = func() time.Time { return clock }
	if _, err := s.SetWebAdmin("me", "hash"); err != nil {
		t.Fatal(err)
	}
	for i, token := range []string{"old", "phone", "laptop"} {
		session := newSession(token, HowPassword, clock.Add(time.Hour))
		if token == "old" {
			session.Expires = clock.Add(time.Minute)
		}
		session.Browser = token
		if err := s.StartWebSession(session, "me", "hash"); err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(time.Duration(i+1) * time.Minute)
	}
	// "old" has expired now.
	list := must[[]WebSession](t)(s.WebSessions())
	if len(list) != 2 || list[0].Browser != "laptop" || list[1].Browser != "phone" {
		t.Fatalf("sessions: %+v", list)
	}
	if list[0].Created.IsZero() || list[0].LastSeen.IsZero() || list[0].Address != "192.0.2.7" || list[0].System != "Linux" {
		t.Errorf("what is kept: %+v", list[0])
	}
	if found := must[bool](t)(s.EndSessionByID(list[1].ID)); !found {
		t.Fatal("the phone's session was not found")
	}
	if must[bool](t)(s.ValidSession("phone")) || !must[bool](t)(s.ValidSession("laptop")) {
		t.Fatal("ending one session ended the wrong one")
	}
	if found := must[bool](t)(s.EndSessionByID(list[1].ID)); found {
		t.Error("ending a session twice found it")
	}
	linkLogin(t, s, newSession("tablet", HowLink, clock.Add(time.Hour)))
	saveCode(t, s, "a link made before")
	if ended := must[int64](t)(s.EndAllSessions()); ended != 2 {
		t.Errorf("log out all ended %d, want 2", ended)
	}
	if len(must[[]WebSession](t)(s.WebSessions())) != 0 || must[bool](t)(s.ValidSession("laptop")) {
		t.Error("a session outlived log out all")
	}
	if must[bool](t)(s.LoginCodeValid("a link made before")) {
		t.Error("a link from before log out all still works")
	}
	var actions []string
	for _, e := range must[[]Entry](t)(s.Activity("", 2)) {
		actions = append(actions, e.Action)
	}
	if len(actions) != 2 || actions[0] != "web_logout_all" || actions[1] != "web_link" {
		t.Errorf("log: %q", actions)
	}
	found := false
	for _, e := range must[[]Entry](t)(s.Activity("", 10)) {
		found = found || e.Action == "web_session_ended"
	}
	if !found {
		t.Error("ending one session is not in the log")
	}
}

// A session's number is never given to a later one, even after every session
// has ended: an old list of devices must not end a newer session.
func TestSessionNumbersAreNotReused(t *testing.T) {
	s := open(t, t.TempDir())
	seen := map[int64]bool{}
	for i := range 6 {
		linkLogin(t, s, newSession(fmt.Sprint("tok-", i), HowLink, time.Now().Add(time.Hour)))
		id := must[[]WebSession](t)(s.WebSessions())[0].ID
		if seen[id] {
			t.Fatalf("session %d has number %d, which an ended one had", i, id)
		}
		seen[id] = true
		if i%2 == 0 {
			must[bool](t)(s.EndSessionByID(id))
		} else {
			must[int64](t)(s.EndAllSessions())
		}
	}
}

// "Last seen" is saved at most once a minute, not on every page.
func TestLastSeenOnceAMinute(t *testing.T) {
	s := open(t, t.TempDir())
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.Access.now = func() time.Time { return clock }
	linkLogin(t, s, newSession("tok", HowLink, clock.Add(time.Hour)))
	clock = clock.Add(59 * time.Second)
	if got, _ := mustSession(t)(s.WebSession("tok")); !got.LastSeen.Equal(clock.Add(-59 * time.Second)) {
		t.Errorf("saved again within the minute: %v", got.LastSeen)
	}
	clock = clock.Add(time.Second)
	if got, _ := mustSession(t)(s.WebSession("tok")); !got.LastSeen.Equal(clock) {
		t.Errorf("not saved after a minute: %v", got.LastSeen)
	}
	if list := must[[]WebSession](t)(s.WebSessions()); !list[0].LastSeen.Equal(clock) {
		t.Errorf("the list shows %v", list[0].LastSeen)
	}
}

// While another program holds the database, a session is still found, with an
// older "last seen" time. Saving it is tried once, not at every page, and works
// again a minute later.
func TestLastSeenNotSavedIsNoError(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.Access.now = func() time.Time { return clock }
	linkLogin(t, s, newSession("tok", HowLink, clock.Add(time.Hour)))
	start := clock
	if _, err := s.Access.db.Exec("PRAGMA busy_timeout = 50"); err != nil { // not 5 seconds
		t.Fatal(err)
	}
	other, err := connect(filepath.Join(dir, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	writing, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}

	clock = clock.Add(2 * time.Minute)
	for range 2 {
		if got, ok := mustSession(t)(s.WebSession("tok")); !ok || !got.LastSeen.Equal(start) {
			t.Fatalf("while the database is held: %+v %v", got, ok)
		}
	}
	if err := writing.Rollback(); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(59 * time.Second)
	if got, _ := mustSession(t)(s.WebSession("tok")); !got.LastSeen.Equal(start) {
		t.Errorf("tried again within the minute: %v", got.LastSeen)
	}
	clock = clock.Add(time.Second)
	if got, _ := mustSession(t)(s.WebSession("tok")); !got.LastSeen.Equal(clock) {
		t.Errorf("not saved a minute later: %v", got.LastSeen)
	}
}

// A restore clears the web password with the keys: an old backup must not
// bring back a password changed since.
func TestRevokeAllKeysClearsTheWebPassword(t *testing.T) {
	s := open(t, t.TempDir())
	if _, err := s.SetWebAdmin("me", "hash"); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeAllKeys(); err != nil {
		t.Fatal(err)
	}
	if _, _, found := mustAdmin(t)(s.WebAdmin()); found {
		t.Error("the web password outlived a restore")
	}
}

// Browsers logged in before the upgrade stay logged in; what was not kept
// then is empty.
func TestUpgradeKeepsWebSessions(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE web_sessions; " +
		"CREATE TABLE web_sessions (token_hash TEXT PRIMARY KEY, expires INTEGER NOT NULL); " +
		fmt.Sprintf("INSERT INTO web_sessions VALUES ('kept', %d); PRAGMA user_version = 20", time.Now().Add(time.Hour).UnixNano()))
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	got, ok := mustSession(t)(s.WebSession("kept"))
	if !ok || !got.Created.IsZero() || got.How != HowLink || got.ID == 0 {
		t.Fatalf("after the upgrade: %+v %v", got, ok)
	}
	must[bool](t)(s.EndSessionByID(got.ID))
	linkLogin(t, s, newSession("later", HowLink, time.Now().Add(time.Hour)))
	if later, _ := mustSession(t)(s.WebSession("later")); later.ID == got.ID {
		t.Errorf("a session kept by the upgrade gave its number %d to a later one", got.ID)
	}
}

// saveCode saves a one-time code that lasts an hour.
func saveCode(t *testing.T, s *Store, code string) {
	t.Helper()
	if err := s.SaveLoginCode(code, s.Access.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// linkLogin starts a session with a one-time link, made for it.
func linkLogin(t *testing.T, s *Store, session NewSession) {
	t.Helper()
	code := "code for " + session.TokenHash
	saveCode(t, s, code)
	if err := s.UseLoginCode(code, session); err != nil {
		t.Fatal(err)
	}
}

func mustSession(t *testing.T) func(WebSession, bool, error) (WebSession, bool) {
	return func(s WebSession, ok bool, err error) (WebSession, bool) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return s, ok
	}
}

func mustAdmin(t *testing.T) func(string, string, bool, error) (string, string, bool) {
	return func(a, b string, ok bool, err error) (string, string, bool) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return a, b, ok
	}
}
