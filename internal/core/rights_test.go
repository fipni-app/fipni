package core

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// joinWith invites and joins an agent whose key holds only the given rights.
func (s *Service) joinWith(t *testing.T, name string, rights ...string) {
	t.Helper()
	code, _, err := Invite(s.store.Access, store.Person, name, time.Hour, false, rights)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Join(code); err != nil {
		t.Fatal(err)
	}
}

func TestParseRights(t *testing.T) {
	for text, want := range map[string]string{
		"all":                                    strings.Join(AllRights, ","),
		"pages-read":                             "pages-read",
		" pages-write , pages-read ":             "pages-read,pages-write",
		"secret-names,pages-read,secret-names":   "pages-read,secret-names",
		"secret-read,secret-names,secret-create": "secret-names,secret-create,secret-read",
	} {
		got, err := ParseRights(text)
		if err != nil || strings.Join(got, ",") != want {
			t.Errorf("ParseRights(%q) = %v, %v; want %s", text, got, err, want)
		}
	}
	for _, bad := range []string{"", ",", "everything", "pages-read,", "PAGES-READ", "pages-write", "secret-read", "all,pages-read"} {
		if got, err := ParseRights(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseRights(%q) = %v, %v; want refused", bad, got, err)
		}
	}
}

// A key that may only read pages can do every kind of reading, and no kind of
// change. Refusals are logged like any other.
func TestReadOnlyKeyCannotChangePages(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice")
	s.joinWith(t, "reader", RightPagesRead)
	page, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "alice's"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("alice", NewPage{Path: "gone", Title: "T"}); err != nil {
		t.Fatal(err)
	}
	gone, err := s.Delete("alice", "gone", 1)
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.Create("reader", NewPage{Path: "new", Title: "T"})
	want(t, err, ErrNoRight)
	_, err = s.Update("reader", "p", 1, store.Change{Content: str("changed")})
	want(t, err, ErrNoRight)
	_, err = s.Delete("reader", "p", 1)
	want(t, err, ErrNoRight)
	_, err = s.Restore("reader", gone.ID, "")
	want(t, err, ErrNoRight)
	if code := ErrorCode(err); code != "no_right" {
		t.Errorf("code %q", code)
	}
	s.unchanged(t, "p", 1, "alice's")
	if _, err := s.store.Trashed(gone.ID); err != nil {
		t.Errorf("the trashed page came back: %v", err)
	}

	if _, err := s.Read("reader", "p"); err != nil {
		t.Error(err)
	}
	if _, err := s.List("reader", "", true); err != nil {
		t.Error(err)
	}
	if _, err := s.Search("reader", store.SearchQuery{Text: "alice"}); err != nil {
		t.Error(err)
	}
	if _, err := s.Index("reader", ""); err != nil {
		t.Error(err)
	}
	if _, err := s.Tags("reader"); err != nil {
		t.Error(err)
	}
	if _, err := s.Trash("reader"); err != nil {
		t.Error(err)
	}
	if _, err := s.History("reader", page.ID); err != nil {
		t.Error(err)
	}
	if _, err := s.Revision("reader", page.ID, 1); err != nil {
		t.Error(err)
	}
	if _, err := s.Activity("reader", "", 10); err != nil {
		t.Error(err)
	}

	entries, _ := s.store.Activity("reader", 10)
	var refused []string
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "refused") {
			refused = append(refused, e.Action+" "+e.Detail)
		}
	}
	if len(refused) != 4 || !strings.Contains(strings.Join(refused, "|"), "no_right") {
		t.Errorf("refusals logged: %q", refused)
	}
}

// A key without pages-read cannot look at pages at all.
func TestKeyWithoutPagesReadCannotRead(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.joinWith(t, "vault", RightSecretNames)
	page, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "private"})
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]error{}
	_, checks["read"] = s.Read("vault", "p")
	_, checks["list"] = s.List("vault", "", true)
	_, checks["search"] = s.Search("vault", store.SearchQuery{Text: "private"})
	_, checks["index"] = s.Index("vault", "")
	_, checks["tags"] = s.Tags("vault")
	_, checks["trash"] = s.Trash("vault")
	_, checks["history"] = s.History("vault", page.ID)
	_, checks["revision"] = s.Revision("vault", page.ID, 1)
	_, checks["activity"] = s.Activity("vault", "", 10)
	_, checks["create"] = s.Create("vault", NewPage{Path: "q", Title: "T"})
	for name, err := range checks {
		if !errors.Is(err, ErrNoRight) {
			t.Errorf("%s: %v, want no_right", name, err)
		}
	}
}

// The check is also inside the change itself, so an approval given while an
// agent could write does not let it write after its rights were reduced.
func TestApprovedChangeStillNeedsTheRight(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "alice's"}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Update("bob", "p", 1, store.Change{Content: str("bob's")})
	request := waiting(t, err)
	s.decide(t, request.ID, true)
	// The person gives bob a new key that may only read.
	code, _, err := Invite(s.store.Access, store.Person, "bob", time.Hour, true, []string{RightPagesRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Join(code); err != nil {
		t.Fatal(err)
	}
	_, err = s.ApplyApproval("bob", request.ID)
	want(t, err, ErrNoRight)
	s.unchanged(t, "p", 1, "alice's")
}

// Rights that cannot be read count as none, never as all.
func TestUnreadableRightsCountAsNone(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, config.Default())
	s.joinAll(t, "alice")
	// A second connection to the same database, as damage from outside would be.
	db, err := sql.Open("sqlite", filepath.Join(dir, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T"}); err != nil {
		t.Fatal(err)
	}
	for _, stored := range []string{"", "everything", "pages-write"} {
		if _, err := db.Exec("UPDATE agents SET rights = ? WHERE name = 'alice'", stored); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Read("alice", "p"); err == nil {
			t.Errorf("rights %q: reading was allowed", stored)
		}
		if _, err := s.Create("alice", NewPage{Path: "q", Title: "T"}); err == nil {
			t.Errorf("rights %q: writing was allowed", stored)
		}
	}
}

// A caller with no key, or a revoked one, has no rights at all, even if core
// is called directly.
func TestNoKeyNoRights(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	if _, err := s.Read("stranger", "p"); !errors.Is(err, ErrForbidden) {
		t.Errorf("stranger: %v", err)
	}
	if _, err := s.store.Revoke("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T"}); !errors.Is(err, ErrForbidden) {
		t.Errorf("revoked: %v", err)
	}
	if _, err := s.Read("", "p"); !errors.Is(err, ErrForbidden) {
		t.Errorf("nobody: %v", err)
	}
}

// The inviter ceiling: a key never holds more than whoever invited it. Only a
// person invites today, but the rule is in core, so it is tested with an agent
// as the inviter.
func TestInviterCeiling(t *testing.T) {
	s := newService(t)
	a := s.store.Access
	s.joinWith(t, "limited", RightPagesRead, RightSecretNames)
	s.joinAll(t, "full")

	// A stronger key is refused, and no invite is left behind.
	for _, asked := range [][]string{
		{RightPagesRead, RightPagesWrite},
		{RightSecretNames, RightSecretRead},
		AllRights,
	} {
		_, _, err := Invite(a, "limited", "child", time.Hour, false, asked)
		want(t, err, ErrForbidden)
	}
	agents, _ := a.Agents()
	if slices.ContainsFunc(agents, func(g store.Agent) bool { return g.Name == "child" }) {
		t.Fatalf("a refused invite was saved: %+v", agents)
	}

	// The same or fewer rights are allowed, and the key gets exactly those.
	code, _, err := Invite(a, "limited", "child", time.Hour, false, []string{RightPagesRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Join(code); err != nil {
		t.Fatal(err)
	}
	child, err := AgentPrincipal(a, "child")
	if err != nil || strings.Join(child.Rights, ",") != RightPagesRead {
		t.Errorf("child: %+v %v", child, err)
	}
	agents, _ = a.Agents()
	for _, g := range agents {
		if g.Name == "child" && g.InvitedBy != "limited" {
			t.Errorf("invited by %q", g.InvitedBy)
		}
	}
	_, err = s.Create("child", NewPage{Path: "p", Title: "T"})
	want(t, err, ErrNoRight)

	// The child cannot pass on more than it has either.
	_, _, err = Invite(a, "child", "grandchild", time.Hour, false, []string{RightPagesRead, RightSecretNames})
	want(t, err, ErrForbidden)

	// An agent with every right may give every right.
	if _, _, err := Invite(a, "full", "peer", time.Hour, false, AllRights); err != nil {
		t.Error(err)
	}

	// An agent cannot give another agent's name a new key, which would let it
	// act as that agent, nor invite itself.
	_, _, err = Invite(a, "full", "limited", time.Hour, true, []string{RightPagesRead})
	want(t, err, ErrForbidden)
	_, _, err = Invite(a, "full", "full", time.Hour, true, AllRights)
	want(t, err, ErrForbidden)

	// Nor take over a name a person has invited but that has not joined yet.
	if _, _, err := Invite(a, store.Person, "expected", time.Hour, false, AllRights); err != nil {
		t.Fatal(err)
	}
	_, _, err = Invite(a, "full", "expected", time.Hour, false, []string{RightPagesRead})
	want(t, err, ErrForbidden)
	agents, _ = a.Agents()
	for _, g := range agents {
		if g.Name == "expected" && (g.InviteBy != store.Person || g.InviteRights != strings.Join(AllRights, ",")) {
			t.Errorf("the person's invite was replaced: %+v", g)
		}
	}

	// A name without a key, or a revoked one, cannot invite.
	_, _, err = Invite(a, "nobody", "x1", time.Hour, false, []string{RightPagesRead})
	want(t, err, ErrForbidden)
	if _, err := a.Revoke("full"); err != nil {
		t.Fatal(err)
	}
	_, _, err = Invite(a, "full", "x2", time.Hour, false, []string{RightPagesRead})
	want(t, err, ErrForbidden)
}

// A replaced key takes the rights of its new invite, so a person can reduce
// what an agent may do.
func TestReplacedKeyTakesNewRights(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "bot")
	code, _, err := Invite(s.store.Access, store.Person, "bot", time.Hour, true, []string{RightPagesRead})
	if err != nil {
		t.Fatal(err)
	}
	// Until the new invite is used, the old key keeps its rights.
	if p, _ := AgentPrincipal(s.store.Access, "bot"); !p.Has(RightPagesWrite) {
		t.Errorf("rights changed before the invite was used: %v", p.Rights)
	}
	if _, _, err := s.Join(code); err != nil {
		t.Fatal(err)
	}
	if p, _ := AgentPrincipal(s.store.Access, "bot"); p.Has(RightPagesWrite) || !p.Has(RightPagesRead) {
		t.Errorf("rights after: %v", p.Rights)
	}
}

// Every code core can give has words in both languages.
func TestEveryErrorCodeHasAMessage(t *testing.T) {
	for _, known := range knownErrors {
		for _, lang := range []string{i18n.English, i18n.Spanish} {
			key := "error_" + known.code
			if got := i18n.New(lang).T(key); got == key {
				t.Errorf("%s has no %s message", key, lang)
			}
		}
	}
}
