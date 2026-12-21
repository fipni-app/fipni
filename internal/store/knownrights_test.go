package store

import (
	"testing"
	"time"
)

// KnownRights gives the rights on record for a name: its open invite's, else
// its key's, else those of an invite it never used.
func TestKnownRightsInOrder(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	all := "pages-read,pages-write,secret-names,secret-create,secret-read"
	known := func(name, want string) {
		t.Helper()
		rights, ok, err := s.KnownRights(name)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && ok || want != "" && (!ok || rights != want) {
			t.Errorf("%s: %q, known %v; want %q", name, rights, ok, want)
		}
	}
	known("nobody", "")

	// A name invited and never joined: its invite's rights, open or run out.
	if err := s.SaveInvite("bob", "code-b", now.Add(time.Hour), false, "pages-read", Person); err != nil {
		t.Fatal(err)
	}
	known("bob", "pages-read")
	*now = now.Add(2 * time.Hour)
	known("bob", "pages-read")

	// An agent with a key: its key's rights; with a lower invite open, the
	// invite's; once that has run out unused, the key's again.
	if err := s.SaveInvite("alice", "code-a1", now.Add(time.Hour), false, all, Person); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redeem("code-a1", "key-a"); err != nil {
		t.Fatal(err)
	}
	known("alice", all)
	if err := s.SaveInvite("alice", "code-a2", now.Add(time.Hour), true, "pages-read", Person); err != nil {
		t.Fatal(err)
	}
	known("alice", "pages-read")
	*now = now.Add(2 * time.Hour)
	known("alice", all)

	// A restore cancels every key and invite and keeps the agent's rights.
	if err := s.RevokeAllKeys(); err != nil {
		t.Fatal(err)
	}
	known("alice", all)
}
