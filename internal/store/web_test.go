package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// A web page login code works once, before it expires, and starts a session
// that ends when its time is up. Making and using one are in the log.
func TestWebLoginCodesWorkOnceAndExpire(t *testing.T) {
	s := open(t, t.TempDir())
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.Access.now = func() time.Time { return clock }

	if err := s.SaveLoginCode("code-1", clock.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveLoginCode("code-2", clock.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	wantErr(t, s.UseLoginCode("unknown", NewSession{TokenHash: "session-x", Expires: clock.Add(time.Hour)}), ErrBadLogin)
	if err := s.UseLoginCode("code-1", NewSession{TokenHash: "session-1", Expires: clock.Add(12 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	wantErr(t, s.UseLoginCode("code-1", NewSession{TokenHash: "session-again", Expires: clock.Add(time.Hour)}), ErrBadLogin)
	for session, want := range map[string]bool{"session-1": true, "session-x": false, "session-again": false} {
		if got := must[bool](t)(s.ValidSession(session)); got != want {
			t.Errorf("session %s valid = %v, want %v", session, got, want)
		}
	}

	// Ten minutes on, code-2 has expired.
	clock = clock.Add(10 * time.Minute)
	wantErr(t, s.UseLoginCode("code-2", NewSession{TokenHash: "session-2", Expires: clock.Add(time.Hour)}), ErrBadLogin)
	if must[bool](t)(s.ValidSession("session-2")) {
		t.Error("an expired code started a session")
	}

	// The session lasts until its end, and not a moment longer.
	clock = time.Date(2026, 3, 1, 23, 59, 59, 0, time.UTC)
	if !must[bool](t)(s.ValidSession("session-1")) {
		t.Error("the session ended early")
	}
	clock = time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	if must[bool](t)(s.ValidSession("session-1")) {
		t.Error("the session outlived its end")
	}

	var actions []string
	for _, e := range must[[]Entry](t)(s.Activity("", 10)) {
		actions = append(actions, e.Agent+" "+e.Action)
	}
	if got := len(actions); got != 3 || actions[0] != Person+" web_login" || actions[1] != Person+" web_link" || actions[2] != Person+" web_link" {
		t.Errorf("log: %q", actions)
	}
}

// Ending a session removes it at once, so the same fingerprint is no longer
// valid. Ending one that is already gone is not an error.
func TestEndingAWebSession(t *testing.T) {
	s := open(t, t.TempDir())
	if err := s.SaveLoginCode("code", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.UseLoginCode("code", NewSession{TokenHash: "session-live", Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession("session-live"); err != nil {
		t.Fatal(err)
	}
	if must[bool](t)(s.ValidSession("session-live")) {
		t.Error("an ended session is still valid")
	}
	if err := s.EndSession("session-live"); err != nil {
		t.Fatal(err)
	}
	var last string
	for _, e := range must[[]Entry](t)(s.Activity("", 1)) {
		last = e.Agent + " " + e.Action
	}
	if last != Person+" web_logout" {
		t.Errorf("log: %q", last)
	}
}

// A data folder from before the web page gets its tables.
func TestUpgradeAddsTheWebLogin(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; PRAGMA user_version = 13")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	if err := s.SaveLoginCode("code", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.UseLoginCode("code", NewSession{TokenHash: "session", Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
}
