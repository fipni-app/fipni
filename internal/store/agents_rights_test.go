package store

import (
	"testing"
	"time"
)

// The list of agents gives what each key may do. An open invite is shown apart,
// and one that ran out unused is not shown at all.
func TestAgentsListGivesTheKeysOwnRights(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	all := "pages-read,pages-write,secret-names,secret-create,secret-read"
	if err := s.SaveInvite("alice", "code-1", now.Add(time.Hour), false, all, Person); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Redeem("code-1", "key-1"); err != nil {
		t.Fatal(err)
	}
	// A new invite with fewer rights; alice has not used it yet.
	if err := s.SaveInvite("alice", "code-2", now.Add(time.Hour), true, "pages-read", Person); err != nil {
		t.Fatal(err)
	}
	g := agentNamed(t, s, "alice")
	if g.Rights != all || g.InviteRights != "pages-read" || g.InviteBy != Person || g.Invited.IsZero() {
		t.Errorf("with an open invite: rights %q, invite rights %q by %q until %v; want the key's %q and the invite's pages-read apart",
			g.Rights, g.InviteRights, g.InviteBy, g.Invited, all)
	}
	// The invite runs out unused: only the key's rights are left.
	*now = now.Add(2 * time.Hour)
	g = agentNamed(t, s, "alice")
	if g.Rights != all || g.InviteRights != "" || g.InviteBy != "" || !g.Invited.IsZero() {
		t.Errorf("after the invite ran out: rights %q, invite rights %q by %q until %v; want only the key's %q",
			g.Rights, g.InviteRights, g.InviteBy, g.Invited, all)
	}
	// A name that was invited and never joined has no key, so no rights of a
	// key; its open invite is shown as one.
	if err := s.SaveInvite("bob", "code-3", now.Add(time.Hour), false, "pages-read", Person); err != nil {
		t.Fatal(err)
	}
	g = agentNamed(t, s, "bob")
	if g.HasKey || g.Rights != "" || g.InviteRights != "pages-read" {
		t.Errorf("an invite never used: key %v, rights %q, invite rights %q", g.HasKey, g.Rights, g.InviteRights)
	}
	// Once that invite has run out too, it gives nothing at all.
	*now = now.Add(2 * time.Hour)
	g = agentNamed(t, s, "bob")
	if g.HasKey || g.Rights != "" || g.InviteRights != "" || g.InviteBy != "" || !g.Invited.IsZero() {
		t.Errorf("an invite never used, run out: key %v, rights %q, invite rights %q by %q until %v", g.HasKey, g.Rights, g.InviteRights, g.InviteBy, g.Invited)
	}
}

func agentNamed(t *testing.T, s *Store, name string) Agent {
	t.Helper()
	all, err := s.Agents()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range all {
		if g.Name == name {
			return g
		}
	}
	t.Fatalf("%s is not in the list", name)
	return Agent{}
}
