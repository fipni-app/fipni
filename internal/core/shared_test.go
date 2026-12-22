package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

func (s *Service) mustShare(t *testing.T, folder, agent string) {
	t.Helper()
	if _, changed, _, err := ShareFolder(s.store.Access, folder, agent); err != nil || !changed {
		t.Fatalf("share %s with %s: %v %v", folder, agent, changed, err)
	}
}

// editAs has an agent change a page's text, and returns the error.
func (s *Service) editAs(t *testing.T, who, path string) error {
	t.Helper()
	p, err := s.read(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Update(who, path, p.Revision, store.Change{Content: str("changed by " + who + " after " + p.Content)})
	return err
}

// sharing makes alice's pages in and around games/one, which is shared with bob.
func sharing(t *testing.T, change ...func(*config.Config)) *Service {
	t.Helper()
	s := newService(t, change...)
	s.joinAll(t, "alice", "bob", "carol")
	for _, path := range []string{"games/one/rules", "games/one/deep/er/map", "games/one-old/rules", "games/one", "games/two", "strict/page"} {
		if _, err := s.store.Create(path, "T", "x", nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	s.mustShare(t, "games/one", "bob")
	return s
}

// An agent the folder is shared with edits another agent's page in it, and in
// its subfolders, at once. The owner stays, and the log and the page's history
// say why the edit did not wait.
func TestSharedFolderEditsDoNotWait(t *testing.T) {
	s := sharing(t)
	for _, path := range []string{"games/one/rules", "games/one/deep/er/map"} {
		if err := s.editAs(t, "bob", path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if got := s.owners(t, path); got != "alice/ r2" {
			t.Errorf("%s: %s", path, got)
		}
		p, _ := s.read(path)
		history, err := s.History("bob", p.ID)
		if err != nil || len(history) != 2 || len(history[1].Changes) != 1 {
			t.Fatalf("%s: history %+v %v", path, history, err)
		}
		if e := history[1].Changes[0]; e.Agent != "bob" || e.Action != "update" || e.Detail != "shared folder games/one" {
			t.Errorf("%s: logged as %+v", path, e)
		}
	}
	// Alice's own edit did not need the sharing, and does not name it.
	if err := s.editAs(t, "alice", "games/one/rules"); err != nil {
		t.Fatal(err)
	}
	if last, _ := s.store.Activity("alice", 1); last[0].Detail != "" {
		t.Errorf("the owner's edit: %+v", last[0])
	}
	if open, _ := s.store.Approvals(false, 10); len(open) != 0 {
		t.Errorf("requests were made: %+v", open)
	}
}

// Everything outside the folder, and everyone it is not shared with, is as
// before: the change waits and the page is as it was.
func TestSharingOpensNothingElse(t *testing.T) {
	s := sharing(t)
	for _, c := range []struct{ who, path string }{
		{"bob", "games/one-old/rules"}, // only starts with the same letters
		{"bob", "games/one"},           // a page, not in the folder of that name
		{"bob", "games/two"},           // the folder above
		{"bob", "strict/page"},
		{"carol", "games/one/rules"}, // not one of its agents
	} {
		waiting(t, s.editAs(t, c.who, c.path))
		s.unchanged(t, c.path, 1, "x")
	}
}

// Sharing is for editing. Trashing, moving and bringing back another agent's
// page wait in a shared folder too, and its owners are not the agent's to change.
func TestSharedFolderKeepsTheOtherRules(t *testing.T) {
	s := sharing(t)
	_, err := s.Delete("bob", "games/one/rules", 1)
	waiting(t, err)
	_, err = s.Move("bob", "games/one/rules", 1, "games/one/renamed")
	waiting(t, err)
	_, err = s.Move("bob", "games/one/rules", 1, "strict/taken-out")
	waiting(t, err)
	for _, change := range []store.Change{{Owner: str("bob")}, {BackupOwner: str("bob")}, {Content: str("y"), Owner: str("bob")}} {
		if _, err := s.Update("bob", "games/one/rules", 1, change); !errors.Is(err, ErrForbidden) {
			t.Errorf("changing the owners: %v", err)
		}
	}
	s.unchanged(t, "games/one/rules", 1, "x")
	if got := s.owners(t, "games/one/rules"); got != "alice/ r1" {
		t.Errorf("owners: %s", got)
	}

	p, err := s.Delete("alice", "games/one/rules", 1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Restore("bob", p.ID, "")
	waiting(t, err)

	// The scanner, and the revision the agent read, count as everywhere.
	if _, err := s.Update("bob", "games/one/deep/er/map", 1, store.Change{Content: str("PASSWORD=hunter2-fake-77")}); !errors.Is(err, ErrSecretLike) {
		t.Errorf("a page with a password: %v", err)
	}
	if err := s.editAs(t, "bob", "games/one/deep/er/map"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("bob", "games/one/deep/er/map", 1, store.Change{Content: str("late")}); !errors.Is(err, store.ErrRevision) {
		t.Errorf("from an old version: %v", err)
	}
}

// A key without pages-write changes nothing in a shared folder either.
func TestSharingGivesNoRight(t *testing.T) {
	s := sharing(t)
	code, _, err := Invite(s.store.Access, store.Person, "reader", time.Hour, false, []string{RightPagesRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Join(code); err != nil {
		t.Fatal(err)
	}
	s.mustShare(t, "games/one", "reader")
	if err := s.editAs(t, "reader", "games/one/rules"); !errors.Is(err, ErrNoRight) {
		t.Errorf("a reader's edit: %v", err)
	}
	s.unchanged(t, "games/one/rules", 1, "x")
}

// Taking it back counts from the next change on, and only for that agent and
// that folder. Revoking an agent takes every folder back from it.
func TestUnsharing(t *testing.T) {
	s := sharing(t)
	s.mustShare(t, "games/one", "carol")
	s.mustShare(t, "strict", "bob")
	if err := s.editAs(t, "bob", "games/one/rules"); err != nil {
		t.Fatal(err)
	}
	if name, err := UnshareFolder(s.store.Access, "games/one/", "bob"); err != nil || name != "games/one" {
		t.Fatalf("%q %v", name, err)
	}
	waiting(t, s.editAs(t, "bob", "games/one/rules"))
	for who, path := range map[string]string{"carol": "games/one/rules", "bob": "strict/page"} {
		if err := s.editAs(t, who, path); err != nil {
			t.Errorf("%s in %s: %v", who, path, err)
		}
	}
	if _, err := UnshareFolder(s.store.Access, "games/one", "bob"); !errors.Is(err, store.ErrNotShared) {
		t.Errorf("twice: %v", err)
	}

	if _, err := s.store.Revoke("bob"); err != nil {
		t.Fatal(err)
	}
	left, err := s.store.SharedFolders()
	if err != nil || len(left) != 1 || left[0].Agent != "carol" || left[0].Folder != "games/one" || left[0].Since.IsZero() {
		t.Errorf("after revoking bob: %+v %v", left, err)
	}

	var log []string
	entries, _ := s.store.Activity(store.Person, 20)
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "share_") {
			log = append(log, e.Action+" "+e.Path+" "+e.Detail)
		}
	}
	if got := strings.Join(log, ", "); got != "share_off games/one bob, share_on strict bob, share_on games/one carol, share_on games/one bob" {
		t.Errorf("log: %s", got)
	}
}

// "Approve every change" comes before sharing.
func TestSharingDoesNotBeatAllChanges(t *testing.T) {
	s := sharing(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalAllChanges })
	if got := waiting(t, s.editAs(t, "bob", "games/one/rules")); got.Reason != ReasonAllChanges {
		t.Errorf("reason: %s", got.Reason)
	}
	s.unchanged(t, "games/one/rules", 1, "x")
}

// What can be shared, and with whom. A refusal shares nothing.
func TestShareFolderRefusals(t *testing.T) {
	s := sharing(t)
	if _, _, err := Invite(s.store.Access, store.Person, "invited", time.Hour, false, AllRights); err != nil {
		t.Fatal(err)
	}
	s.mustJoin(t, "gone")
	if _, err := s.store.Revoke("gone"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		folder, agent string
		want          error
	}{
		{"", "bob", ErrInvalid}, {"/", "bob", ErrInvalid},
		{"..", "bob", store.ErrInvalidPath}, {"a//", "bob", store.ErrInvalidPath}, {"/games", "bob", store.ErrInvalidPath},
		{"Games", "bob", store.ErrInvalidPath}, {"games/*", "bob", store.ErrInvalidPath},
		{"games", "nobody", ErrInvalid}, {"games", "", ErrInvalid}, {"games", "invited", ErrInvalid}, {"games", "gone", ErrInvalid},
	} {
		if _, _, _, err := ShareFolder(s.store.Access, c.folder, c.agent); !errors.Is(err, c.want) {
			t.Errorf("%q with %q: %v, want %v", c.folder, c.agent, err, c.want)
		}
	}
	// A closing "/" names the same folder, so this is already shared.
	if name, changed, pages, err := ShareFolder(s.store.Access, "games/one/", "bob"); name != "games/one" || changed || pages != 2 || err != nil {
		t.Errorf("again: %q %v %d %v", name, changed, pages, err)
	}
	if all, _ := s.store.SharedFolders(); len(all) != 1 {
		t.Errorf("shared: %+v", all)
	}
}

// When a folder and one inside it are both shared, either is enough, and the
// log names the nearest one the agent has.
func TestSharedFolderInsideAnother(t *testing.T) {
	s := sharing(t)
	s.mustShare(t, "games/one/deep", "carol")
	s.mustShare(t, "games/one/deep", "bob")
	s.mustShare(t, "games", "bob")
	for _, c := range []struct{ who, path, note string }{
		{"carol", "games/one/deep/er/map", "shared folder games/one/deep"},
		{"bob", "games/one/deep/er/map", "shared folder games/one/deep"},
		{"bob", "games/one/rules", "shared folder games/one"},
		{"bob", "games/two", "shared folder games"},
	} {
		if err := s.editAs(t, c.who, c.path); err != nil {
			t.Errorf("%s in %s: %v", c.who, c.path, err)
		}
		if last, _ := s.store.Activity(c.who, 1); last[0].Detail != c.note {
			t.Errorf("%s in %s: %+v", c.who, c.path, last[0])
		}
	}
	waiting(t, s.editAs(t, "carol", "games/one/rules"))
}

// An edit made through sharing is undone like any other.
func TestUndoOfASharedEdit(t *testing.T) {
	s := sharing(t)
	start := s.store.Now().Add(-time.Minute)
	if err := s.editAs(t, "bob", "games/one/rules"); err != nil {
		t.Fatal(err)
	}
	steps, err := s.Undo("bob", start)
	if err != nil || len(steps) != 1 || !steps[0].Done {
		t.Fatalf("%+v %v", steps, err)
	}
	s.unchanged(t, "games/one/rules", 3, "x")
}

// At its session start an agent gets the folders shared with it, and no
// others: those are where it may edit without waiting.
func TestSessionListsSharedFolders(t *testing.T) {
	s := sharing(t)
	s.mustShare(t, "games", "bob")
	s.mustShare(t, "strict", "carol")
	check := func(who, want string) {
		t.Helper()
		if got := strings.Join(s.start(t, who).Shared, ","); got != want {
			t.Errorf("%s: %q, want %q", who, got, want)
		}
	}
	check("alice", "")
	check("bob", "games,games/one")
	check("carol", "strict")
	if _, err := UnshareFolder(s.store.Access, "games", "bob"); err != nil {
		t.Fatal(err)
	}
	check("bob", "games/one")
}

// A key that may not write pages gets nothing from sharing, so it is not told
// of any folder.
func TestSessionSharedFoldersFollowTheRights(t *testing.T) {
	s := sharing(t)
	for name, c := range map[string]struct {
		rights []string
		want   string
	}{
		"reader": {[]string{RightPagesRead}, ""},
		"writer": {[]string{RightPagesRead, RightPagesWrite}, "games/one"},
	} {
		code, _, err := Invite(s.store.Access, store.Person, name, time.Hour, false, c.rights)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Join(code); err != nil {
			t.Fatal(err)
		}
		s.mustShare(t, "games/one", name)
		if got := strings.Join(s.start(t, name).Shared, ","); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// When the person approves every change, or none, sharing makes no difference.
// Nobody is told of shared folders then: an agent must not read that it may
// edit where its change waits.
func TestSharedFoldersAreNotShownWhenTheyDoNotCount(t *testing.T) {
	for _, setting := range []string{config.ApprovalAllChanges, config.ApprovalNothing} {
		s := sharing(t, func(c *config.Config) { c.ApprovalFor = setting })
		if got := s.start(t, "bob").Shared; len(got) != 0 {
			t.Errorf("%s: the session start lists %v", setting, got)
		}
		if got, err := s.PersonShares("games/one/rules"); err != nil || len(got) != 0 {
			t.Errorf("%s: the web page lists %v %v", setting, got, err)
		}
	}
}

// The person sees each shared folder a page is in, outermost first, with its
// agents; and none for a page that is in none.
func TestPersonShares(t *testing.T) {
	s := sharing(t)
	s.mustShare(t, "games/one", "carol")
	s.mustShare(t, "games/one/deep", "alice")
	for path, want := range map[string]string{
		"games/one/rules":       "games/one:bob+carol",
		"games/one/deep/er/map": "games/one:bob+carol games/one/deep:alice",
		"games/one-old/rules":   "",
		"games/one":             "",
		"strict/page":           "",
	} {
		shares, err := s.PersonShares(path)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range shares {
			got = append(got, f.Folder+":"+strings.Join(f.Agents, "+"))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %v, want %q", path, got, want)
		}
	}
}
