package web_test

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/server"
	"github.com/fipni-app/fipni/internal/settings"
	"github.com/fipni-app/fipni/internal/store"
)

// withBackups gives the site a running backup scheduler, as "fipni serve" has,
// with scheduled backups off. It returns the backup folder.
func (s *site) withBackups() string {
	s.t.Helper()
	dir, start := s.withIdleBackups()
	start()
	return dir
}

// withIdleBackups is withBackups, but the scheduler does nothing until start.
func (s *site) withIdleBackups() (dir string, start func()) {
	s.t.Helper()
	dir = filepath.Join(s.t.TempDir(), "backups")
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	scheduler := &backup.Scheduler{Store: s.store, Log: quiet, Options: backup.Options{DataDir: s.dir, Dir: dir, Keep: 1, Version: "test", Now: time.Now}}
	start = func() {
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { scheduler.Run(ctx); close(done) }()
		s.t.Cleanup(func() { stop(); <-done })
	}
	s.manager = &settings.Manager{Dir: s.dir, Service: s.service, Backups: scheduler, Log: quiet}
	s.handler = server.New(s.service, i18n.New("en"), quiet, "test", s.manager)
	return dir, start
}

func (s *site) button(path, session, password string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.postDevices(path, session, url.Values{"csrf": {s.csrf(session)}, "password": {password}}, change...)
}

func zips(t *testing.T, dir string) []string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(dir, "*.zip"))
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// Backup now makes a backup, with the token meter's counts that were not saved
// yet, and Download ZIP sends that very file, as a file to save. Both ask for the
// web password. The download is in the activity log.
func TestBackupNowAndDownload(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	body(t, s.get("GET", "/web/settings", session), http.StatusOK, []string{"There is no backup in the folder yet.", `action="/web/settings/backup"`, "Web password, to make a backup"}, "Download ZIP")
	if err := s.store.AddToMeter("alice", 1234, 5678); err != nil {
		t.Fatal(err)
	}
	s.saved(s.button("/web/settings/backup", session, goodPassword), session, "A backup was made and checked.")
	files := zips(t, dir)
	if len(files) != 1 || !strings.HasSuffix(files[0], "-manual.zip") {
		t.Fatalf("backups: %v", files)
	}
	want(t, s.get("GET", "/web/settings", session), http.StatusOK, filepath.Base(files[0]))

	w := s.button("/web/settings/download", session, goodPassword)
	onDisk, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), onDisk) {
		t.Fatalf("%d, %d bytes, want %d", w.Code, w.Body.Len(), len(onDisk))
	}
	for name, value := range map[string]string{"Content-Type": "application/zip", "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff",
		"Content-Disposition": `attachment; filename="` + filepath.Base(files[0]) + `"`, "Content-Length": strconv.Itoa(len(onDisk))} {
		if got := w.Header().Get(name); got != value {
			t.Errorf("%s: %q, want %q", name, got, value)
		}
	}
	if log, err := s.store.Activity("", 1); err != nil || log[0].Action != "backup_downloaded" || log[0].Agent != store.Person {
		t.Errorf("activity log: %+v %v", log, err)
	}

	archive, err := zip.NewReader(bytes.NewReader(onDisk), int64(len(onDisk)))
	if err != nil {
		t.Fatal(err)
	}
	inside, err := archive.Open(store.DatabaseName)
	if err != nil {
		t.Fatal(err)
	}
	defer inside.Close()
	data, err := io.ReadAll(inside)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(t.TempDir(), "copy.db")
	if err := os.WriteFile(copied, data, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", copied)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var charsIn int
	if err := db.QueryRow("SELECT chars_in FROM token_meter WHERE agent = 'alice'").Scan(&charsIn); err != nil || charsIn != 1234 {
		t.Errorf("the token meter in the backup: %d %v", charsIn, err)
	}
}

// The latest backup by its date is sent, whatever else is in the folder: another
// install's backup, a file with another name, or a link in a backup's place.
func TestOnlyFipnisOwnLatestBackupIsSent(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	want(t, s.button("/web/settings/download", session, goodPassword), http.StatusInternalServerError, "Nothing was downloaded")
	for range 2 {
		s.saved(s.button("/web/settings/backup", session, goodPassword), session, "A backup was made")
	}
	files := zips(t, dir)
	if len(files) != 2 {
		t.Fatal(files)
	}
	put := func(name string) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte("not for you"), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	// Newer than both, but not from the future: that would not count anyway.
	time.Sleep(2 * time.Millisecond)
	newest := time.Now().UTC().Format("20060102T150405.000Z")
	put("fipni-00000000-" + newest + "-manual.zip")
	put("notes.zip")
	mine := strings.Split(filepath.Base(files[1]), "-")[1]
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("not for you"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "fipni-"+mine+"-"+newest+"-manual.zip")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	w := s.postDevices("/web/settings/download", session, url.Values{"csrf": {s.csrf(session)}, "password": {goodPassword},
		"file": {"notes.zip"}, "name": {"../secret"}})
	if got := w.Header().Get("Content-Disposition"); w.Code != http.StatusOK || !strings.Contains(got, filepath.Base(files[1])) || strings.Contains(w.Body.String(), "not for you") {
		t.Errorf("%d %q", w.Code, got)
	}
}

// A backup dated in the future, from when the clock was wrong, is not the latest
// one: neither on the page nor for the download.
func TestABackupFromTheFutureIsNotTheLatest(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	s.saved(s.button("/web/settings/backup", session, goodPassword), session, "A backup was made")
	now := zips(t, dir)[0]
	data, err := os.ReadFile(now)
	if err != nil {
		t.Fatal(err)
	}
	future := strings.Join(strings.Split(filepath.Base(now), "-")[:2], "-") + "-29990101T000000.000Z-manual.zip"
	if err := os.WriteFile(filepath.Join(dir, future), data, 0o600); err != nil {
		t.Fatal(err)
	}
	body(t, s.get("GET", "/web/settings", session), http.StatusOK, []string{filepath.Base(now)}, future)
	w := s.button("/web/settings/download", session, goodPassword)
	if got := w.Header().Get("Content-Disposition"); w.Code != http.StatusOK || !strings.Contains(got, filepath.Base(now)) {
		t.Errorf("%d %q", w.Code, got)
	}
	if err := os.Remove(now); err != nil {
		t.Fatal(err)
	}
	body(t, s.get("GET", "/web/settings", session), http.StatusOK, []string{"There is no backup in the folder yet."}, future)
	body(t, s.button("/web/settings/download", session, goodPassword), http.StatusInternalServerError, []string{"Nothing was downloaded"})
}

// rezip is a backup with one file in it changed, as a good ZIP file.
func rezip(t *testing.T, data []byte, name string, change func([]byte) []byte) []byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	made := zip.NewWriter(&out)
	found := false
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		r.Close()
		if f.Name == name {
			content, found = change(content), true
		}
		w, err := made.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := made.Close(); err != nil || !found {
		t.Fatalf("%s found: %v, %v", name, found, err)
	}
	return out.Bytes()
}

// The latest backup is checked before it is sent. One that is damaged, or another
// install's under this one's name, is not sent, and neither is an older one in its
// place: the page says what is wrong.
func TestABadLatestBackupIsNotSent(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	for range 2 {
		s.saved(s.button("/web/settings/backup", session, goodPassword), session, "A backup was made")
	}
	latest := zips(t, dir)[1]
	good, err := os.ReadFile(latest)
	if err != nil {
		t.Fatal(err)
	}
	id := s.store.InstallID()
	other := id[:8] + strings.Repeat("0", len(id)-8)
	for name, c := range map[string]struct {
		data []byte
		why  string
	}{
		"cut short":      {good[:len(good)/2], "not a usable backup"},
		"a changed file": {rezip(t, good, store.DatabaseName, func(b []byte) []byte { b[len(b)-1]++; return b }), "does not match its fingerprint"},
		"another install's": {rezip(t, good, "manifest.json", func(b []byte) []byte {
			return bytes.ReplaceAll(b, []byte(id), []byte(other))
		}), "belongs to another install"},
	} {
		if err := os.WriteFile(latest, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		w := s.button("/web/settings/download", session, goodPassword)
		body(t, w, http.StatusInternalServerError, []string{"Nothing was downloaded: the latest backup, " + filepath.Base(latest), c.why, "Make a new one with Backup now"})
		if w.Header().Get("Content-Disposition") != "" {
			t.Errorf("%s: sent", name)
		}
		if log, err := s.store.Activity("", 1); err != nil || log[0].Action == "backup_downloaded" {
			t.Errorf("%s: the activity log: %+v %v", name, log, err)
		}
	}
	if err := os.WriteFile(latest, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if w := s.button("/web/settings/download", session, goodPassword); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), good) {
		t.Errorf("as it was: %d, %d bytes, want %d", w.Code, w.Body.Len(), len(good))
	}
}

// Checking a large backup takes a while, so it ends when Fipni is asked to stop.
func TestAStopEndsTheCheckOfABackup(t *testing.T) {
	s := newSite(t)
	s.withBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	s.saved(s.button("/web/settings/backup", session, goodPassword), session, "A backup was made")
	running, stop := context.WithCancel(context.Background())
	stop()
	s.manager.Running = running
	file, _, err := s.manager.OpenLatestBackup(func() error { return nil })
	if file != nil || err == nil || !strings.Contains(err.Error(), "Fipni is being stopped") {
		t.Errorf("%v %v", file, err)
	}
}

// timed is a browser's connection that remembers the time it was given.
type timed struct {
	*httptest.ResponseRecorder
	until time.Time
}

func (w *timed) SetWriteDeadline(until time.Time) error {
	w.until = until
	return nil
}

// Making a backup and sending one can take longer than the server gives other
// answers, so both ask for more time.
func TestBackupAnswersGetMoreTime(t *testing.T) {
	s := newSite(t)
	s.withBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	for path, atLeast := range map[string]time.Duration{"/web/settings/backup": 10 * time.Minute, "/web/settings/download": 59 * time.Minute} {
		w := &timed{ResponseRecorder: httptest.NewRecorder()}
		started := time.Now()
		s.handler.ServeHTTP(w, devicesRequest(path, session, url.Values{"csrf": {s.csrf(session)}, "password": {goodPassword}}))
		if got := w.until.Sub(started); got < atLeast || got > 2*time.Hour {
			t.Errorf("%s: %d, with %v to answer, want at least %v", path, w.Code, got, atLeast)
		}
	}
}

// Backup now goes on when the browser goes away: the backup is made all the same,
// so its answer must not say that it failed.
func TestBackupNowOutlivesTheBrowser(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	gone := func(r *http.Request) {
		ctx, leave := context.WithCancel(r.Context())
		leave()
		*r = *r.WithContext(ctx)
	}
	s.saved(s.button("/web/settings/backup", session, goodPassword, gone), session, "A backup was made and checked.")
	if n := len(zips(t, dir)); n != 1 {
		t.Errorf("%d backups, want 1", n)
	}
}

// A second click on Backup now while the first is at work makes no second one, and
// the page says so.
func TestASecondBackupNowIsRefused(t *testing.T) {
	s := newSite(t)
	dir, start := s.withIdleBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	form := url.Values{"csrf": {s.csrf(session)}, "password": {goodPassword}}
	answers := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { answers <- s.postDevices("/web/settings/backup", session, form) }()
	}
	// Nothing makes a backup yet, so whichever came first waits.
	select {
	case w := <-answers:
		body(t, w, http.StatusConflict, []string{"already"}, "The backup failed")
	case <-time.After(10 * time.Second):
		t.Error("both clicks wait for a backup")
	}
	start()
	select {
	case w := <-answers:
		if w.Code != http.StatusSeeOther {
			t.Errorf("the first click: %d", w.Code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the first click got no answer")
	}
	if n := len(zips(t, dir)); n != 1 {
		t.Errorf("%d backups, want 1", n)
	}
}

// Nobody else makes a backup or gets one: not without the password, not with a wrong one, not
// logged out, not with an agent's key, not from another site, and never by GET.
func TestBackupButtonsAreProtected(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	s.setPassword("me", goodPassword)
	session := s.passwordSession("192.0.2.30:1000")
	s.saved(s.button("/web/settings/backup", session, goodPassword), session, "A backup was made")
	file := filepath.Base(zips(t, dir)[0])
	evil := func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }
	key := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.key) }
	refuse := func(name string, w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status || w.Header().Get("Content-Disposition") != "" || strings.HasPrefix(w.Body.String(), "PK") {
			t.Errorf("%s: %d, want %d", name, w.Code, status)
		}
	}
	for path, refused := range map[string]string{"/web/settings/download": "Nothing was downloaded: ", "/web/settings/backup": "No backup was made: "} {
		body(t, s.button(path, session, ""), http.StatusForbidden, []string{refused + "this change asks for the web password"})
		body(t, s.button(path, session, "wrong"), http.StatusForbidden, []string{refused + "wrong web password"})
		form := url.Values{"csrf": {s.csrf(session)}, "password": {goodPassword}}
		refuse("logged out", s.postDevices(path, "", form), http.StatusUnauthorized)
		refuse("an agent's key", s.postDevices(path, "", form, key), http.StatusUnauthorized)
		refuse("another site", s.postDevices(path, session, form, evil), http.StatusForbidden)
		refuse("no token", s.postDevices(path, session, url.Values{"password": {goodPassword}}), http.StatusForbidden)
		refuse("by GET", s.get("GET", path, session), http.StatusMethodNotAllowed)
	}
	for _, path := range []string{"/web/settings/" + file, "/web/settings/download/" + file, "/web/" + file, "/web/settings/download/../../" + file, "/" + file, "/api/v1/" + file} {
		if w := s.get("GET", path, session, key); w.Code == http.StatusOK || strings.HasPrefix(w.Body.String(), "PK") {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if n := len(zips(t, dir)); n != 1 {
		t.Errorf("%d backups, want 1", n)
	}
}

// While no web password is set, a one-time link opened a moment ago counts
// instead, and one opened long ago does not.
func TestBackupNowWithNoPasswordSet(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	session := s.login()
	s.saved(s.button("/web/settings/backup", session, ""), session, "A backup was made")
	s.agedBy(11 * time.Minute)
	want(t, s.button("/web/settings/backup", session, ""), http.StatusForbidden, "No backup was made: A change here asks for the web password, and none is set.")
	if n := len(zips(t, dir)); n != 1 {
		t.Errorf("%d backups, want 1", n)
	}
}

// A failed backup says so on the page, and a second click while one is being
// made makes none.
func TestBackupNowSaysWhatWentWrong(t *testing.T) {
	s := newSite(t)
	dir := s.withBackups()
	session := s.login()
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // a file where the folder should be
		t.Fatal(err)
	}
	want(t, s.button("/web/settings/backup", session, ""), http.StatusInternalServerError, "The backup failed: ")

	// Two at once, while no scheduler runs to end the first: one of them waits,
	// and the other is refused right away.
	manager := &settings.Manager{Backups: &backup.Scheduler{Store: s.store}}
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	answers := make(chan error, 2)
	for range 2 {
		go func() { _, err := manager.BackupNow(ctx); answers <- err }()
	}
	if err := <-answers; err != settings.ErrBackingUp {
		t.Errorf("the second one: %v", err)
	}
	stop()
	if err := <-answers; err != context.Canceled {
		t.Errorf("the first one: %v", err)
	}
}
