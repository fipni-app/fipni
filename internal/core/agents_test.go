package core

import (
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// newService returns a Service with the default settings, which are the ones
// the maintainer chose; change can alter them first.
func newService(t *testing.T, change ...func(*config.Config)) *Service {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	settings := config.Default()
	for _, c := range change {
		c(&settings)
	}
	return New(s, settings)
}

// approvalsOff turns approvals off, for tests about other rules.
func approvalsOff(c *config.Config) { c.ApprovalFor = config.ApprovalNothing }

func (s *Service) mustJoin(t *testing.T, name string) string {
	t.Helper()
	code, _, err := Invite(s.store.Access, store.Person, name, time.Hour, false, AllRights)
	if err != nil {
		t.Fatal(err)
	}
	got, key, err := s.Join(code)
	if err != nil || got != name {
		t.Fatalf("join: %q %v", got, err)
	}
	return key
}

func want(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Errorf("error = %v, want %v", err, target)
	}
}

func TestInviteWorksOnce(t *testing.T) {
	s := newService(t)
	code, _, err := Invite(s.store.Access, store.Person, "bot", time.Hour, false, AllRights)
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := s.Join(code)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Join(code)
	want(t, err, store.ErrBadInvite)
	if name, err := s.Authenticate(key); err != nil || name != "bot" {
		t.Errorf("%q %v", name, err)
	}
	for _, wrong := range []string{"", code, key + "0", key[:len(key)-1], auth.NewKey(), auth.Fingerprint(key)} {
		_, err := s.Authenticate(wrong)
		want(t, err, store.ErrNoSuchAgent)
	}
	for _, wrong := range []string{"", "x", auth.NewInviteCode(), key} {
		_, _, err := s.Join(wrong)
		want(t, err, store.ErrBadInvite)
	}
}

// A key made before the program was renamed from Fifi starts "fifi_key_".
// Agents keep using theirs, so it must still let them in.
func TestKeyFromBeforeTheRenameStillWorks(t *testing.T) {
	s := newService(t)
	code, _, err := Invite(s.store.Access, store.Person, "bot", time.Hour, false, AllRights)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := "fifi_key_" + strings.Repeat("0a", 32) // fake, the shape of an old key
	if _, err := s.store.Redeem(auth.Fingerprint(code), auth.Fingerprint(oldKey)); err != nil {
		t.Fatal(err)
	}
	if name, err := s.Authenticate(oldKey); err != nil || name != "bot" {
		t.Errorf("old key: %q %v", name, err)
	}
	for _, wrong := range []string{oldKey + "0", oldKey[:len(oldKey)-1], "fifi_key_" + strings.Repeat("0b", 32)} {
		_, err := s.Authenticate(wrong)
		want(t, err, store.ErrNoSuchAgent)
	}
}

func TestManyAtOnceStillOnlyOneJoins(t *testing.T) {
	s := newService(t)
	code, _, err := Invite(s.store.Access, store.Person, "bot", time.Hour, false, AllRights)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 20)
	for range 20 {
		wg.Go(func() {
			_, _, err := s.Join(code)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	joined := 0
	for err := range results {
		if err == nil {
			joined++
		} else {
			want(t, err, store.ErrBadInvite)
		}
	}
	if joined != 1 {
		t.Errorf("%d joins with one code", joined)
	}
}

func TestSecretsAreNotStored(t *testing.T) {
	s := newService(t)
	open, _, err := Invite(s.store.Access, store.Person, "waiting", time.Hour, false, AllRights)
	if err != nil {
		t.Fatal(err)
	}
	key := s.mustJoin(t, "bot")
	seen := 0
	_, err = s.store.Snapshot(func(name string, content io.Reader) error {
		data, err := io.ReadAll(content)
		seen += len(data)
		for _, secret := range []string{open, key, strings.TrimPrefix(key, "fipni_key_"), strings.TrimPrefix(open, "fipni_invite_")} {
			if strings.Contains(string(data), secret) {
				t.Errorf("%s holds a key or code as written", name)
			}
		}
		return err
	})
	if err != nil || seen == 0 {
		t.Fatal(err, seen)
	}
}

func TestExpiryReplacementAndRevoking(t *testing.T) {
	s := newService(t)
	a := s.store.Access
	// An invite that has run out.
	code := auth.NewInviteCode()
	if err := a.SaveInvite("late", auth.Fingerprint(code), time.Now().Add(-time.Second), false, "pages-read,pages-write", "person"); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.Join(code)
	want(t, err, store.ErrBadInvite)

	oldKey := s.mustJoin(t, "bot")
	_, _, err = Invite(a, store.Person, "bot", time.Hour, false, AllRights)
	want(t, err, store.ErrAgentExists) // nobody gets a second key by accident
	code, _, err = Invite(a, store.Person, "bot", time.Hour, true, AllRights)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(oldKey); err != nil {
		t.Error("the old key must work until the new invite is used")
	}
	_, newKey, err := s.Join(code)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(oldKey)
	want(t, err, store.ErrNoSuchAgent)

	// Only the newest invite for a name works.
	first, _, _ := Invite(a, store.Person, "twice", time.Hour, false, AllRights)
	second, _, _ := Invite(a, store.Person, "twice", time.Hour, false, AllRights)
	_, _, err = s.Join(first)
	want(t, err, store.ErrBadInvite)
	if _, _, err := s.Join(second); err != nil {
		t.Error(err)
	}

	pending, _, _ := Invite(a, store.Person, "bot", time.Hour, true, AllRights)
	if _, err := a.Revoke("bot"); err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(newKey)
	want(t, err, store.ErrNoSuchAgent)
	_, _, err = s.Join(pending)
	want(t, err, store.ErrBadInvite)
	for _, replace := range []bool{false, true} {
		_, _, err = Invite(a, store.Person, "bot", time.Hour, replace, AllRights)
		want(t, err, store.ErrRevoked) // a new agent must not inherit the name
	}
	for _, name := range []string{"bot", "nobody"} {
		_, err := a.Revoke(name)
		want(t, err, store.ErrNoSuchAgent)
	}

	for _, bad := range []string{"", "Person", "person", "brake", "-x", "a b", "a/b", strings.Repeat("a", 33), "año"} {
		_, _, err := Invite(a, store.Person, bad, time.Hour, false, AllRights)
		want(t, err, ErrInvalid)
	}
	// The words name both names no agent may have.
	if _, _, err := Invite(a, store.Person, "brake", time.Hour, false, AllRights); err == nil || !strings.Contains(err.Error(), `"brake"`) || !strings.Contains(err.Error(), `"person"`) {
		t.Errorf("invite brake: %v", err)
	}
	for _, life := range []time.Duration{0, time.Second, 8 * 24 * time.Hour} {
		_, _, err := Invite(a, store.Person, "x", life, false, AllRights)
		want(t, err, ErrInvalid)
	}
}

func str(s string) *string { return &s }

// With approvals off, the M4 rules still hold: others may edit, never take.
func TestOwnership(t *testing.T) {
	s := newService(t, approvalsOff)
	for _, name := range []string{"alice", "bob", "carol"} {
		s.mustJoin(t, name)
	}
	page, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "1", BackupOwner: "bob"})
	if err != nil || page.Owner != "alice" || page.BackupOwner != "bob" || page.UpdatedBy != "alice" {
		t.Fatalf("%+v %v", page, err)
	}
	for _, bad := range []string{"alice", "nobody"} {
		_, err := s.Create("alice", NewPage{Path: "q", Title: "T", BackupOwner: bad})
		want(t, err, ErrInvalid)
	}
	_, err = s.Create("", NewPage{Path: "q", Title: "T"})
	want(t, err, ErrForbidden)

	// Others may edit the text (approvals are off here), but not take the page.
	edit, err := s.Update("carol", "p", 1, store.Change{Content: str("2")})
	if err != nil || edit.Owner != "alice" || edit.UpdatedBy != "carol" {
		t.Fatalf("%+v %v", edit, err)
	}
	for _, change := range []store.Change{{Owner: str("carol")}, {BackupOwner: str("carol")}, {BackupOwner: str("")},
		{Owner: str("carol"), Content: str("mine now")}} {
		_, err := s.Update("carol", "p", 2, change)
		want(t, err, ErrForbidden)
	}
	// "By" cannot be faked by the caller.
	faked, err := s.Update("carol", "p", 2, store.Change{Content: str("3"), By: "alice"})
	if err != nil || faked.UpdatedBy != "carol" {
		t.Errorf("%+v %v", faked, err)
	}
	for _, change := range []store.Change{{Owner: str("")}, {Owner: str("nobody")}, {BackupOwner: str("nobody")}, {Owner: str("bob")}} {
		_, err := s.Update("alice", "p", 3, change)
		want(t, err, ErrInvalid)
	}
	_, err = s.Update("alice", "p", 1, store.Change{Owner: str("carol")})
	want(t, err, store.ErrRevision)

	// The backup owner may step in.
	got, err := s.Update("bob", "p", 3, store.Change{Owner: str("bob"), BackupOwner: str("carol")})
	if err != nil || got.Owner != "bob" || got.BackupOwner != "carol" || got.Content != "3" {
		t.Fatalf("%+v %v", got, err)
	}
	// When neither has access any more, someone else can take the page over.
	if _, err := s.store.Revoke("bob"); err != nil {
		t.Fatal(err)
	}
	_, err = s.Update("alice", "p", 4, store.Change{Owner: str("alice")})
	want(t, err, ErrForbidden) // carol still has access
	if _, err := s.store.Revoke("carol"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "p", 4, store.Change{Owner: str("alice"), BackupOwner: str("")}); err != nil {
		t.Error(err)
	}
}

func TestPagesFromBeforeAgentsCanBeTaken(t *testing.T) {
	s := newService(t)
	s.mustJoin(t, "alice")
	if _, err := s.store.Create("old", "T", "x", nil, store.Author{}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Update("alice", "old", 1, store.Change{Owner: str("alice")})
	if err != nil || got.Owner != "alice" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestActivityShowsWhoDidWhat(t *testing.T) {
	s := newService(t, approvalsOff)
	s.mustJoin(t, "alice")
	s.mustJoin(t, "bob")
	page, err := s.Create("alice", NewPage{Path: "p", Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("bob", "p", 1, store.Change{Content: str("2")}); err != nil {
		t.Fatal(err)
	}
	s.Update("bob", "p", 1, store.Change{Content: str("stale")})
	s.Update("bob", "p", 2, store.Change{Owner: str("bob")})
	if _, err := s.Delete("alice", "p", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore("bob", page.ID, ""); err != nil {
		t.Fatal(err)
	}
	line := func(e store.Entry) string {
		code, _, _ := strings.Cut(e.Detail, ":") // a refusal's reason follows its code
		return strings.TrimRight(strings.Join([]string{e.Agent, e.Action, e.Path, code}, " "), " ")
	}
	entries, err := s.store.Activity("", 6)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, line(e))
	}
	wanted := []string{"bob restore_page p", "alice delete p", "bob refused update p forbidden",
		"bob refused update p revision_conflict", "bob update p", "alice create p"}
	if strings.Join(got, "|") != strings.Join(wanted, "|") {
		t.Errorf("log:\n got %q\nwant %q", got, wanted)
	}
	if only, err := s.Activity("bob", "alice", 100); err != nil || len(only) != 3 { // join, create, delete
		t.Errorf("alice only: %v %v", only, err)
	}
	for _, bad := range []int{-1, 501} {
		_, err := s.Activity("alice", "", bad)
		want(t, err, ErrInvalid)
	}
}
