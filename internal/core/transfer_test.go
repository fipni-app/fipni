package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// transferred is a short description of a transfer, page by page.
func transferred(t Transfer) string {
	var out []string
	for _, s := range t.Steps {
		what := s.Path
		if s.ClearBackup {
			what += " backup cleared"
		}
		if s.Done {
			what += " done"
		}
		if s.Error != "" {
			what += " failed"
		}
		out = append(out, what)
	}
	return fmt.Sprintf("%s; backup only %d", strings.Join(out, ", "), t.BackupOnly)
}

// owners are a page's owner, backup owner and revision.
func (s *Service) owners(t *testing.T, path string) string {
	t.Helper()
	p, err := s.store.Get(path)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s/%s r%d", p.Owner, p.BackupOwner, p.Revision)
}

func (s *Service) mustOwn(t *testing.T, who, path, backup string) Result {
	t.Helper()
	r, err := s.Create(who, NewPage{Path: path, Title: "T " + path, Content: "Text of " + path + ".\r\nNo newline at the end",
		Tags: []string{"kept", "two"}, Sources: []store.Source{{From: "the manual", Checked: "2026-01-02"}}, BackupOwner: backup})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Only the old owner's pages change, and in them only the owners. The trash,
// to-dos and secrets are the same before and after. Planning changes nothing.
func TestTransferOwner(t *testing.T) {
	v := newVault(t, approvalsOff)
	v.joinAll(t, "alice", "bob", "carol")
	s := v.Service
	mine := s.mustOwn(t, "alice", "wiki/mine", "carol")
	s.mustOwn(t, "alice", "wiki/with-bob", "bob")
	s.mustOwn(t, "alice", "top", "")
	s.mustOwn(t, "carol", "wiki/carols", "alice")
	s.mustOwn(t, "carol", "wiki/other", "")
	binned := s.mustOwn(t, "alice", "wiki/binned", "")
	if _, err := s.Delete("alice", "wiki/binned", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTodo("alice", NewTodo{Title: "a to-do", For: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	rest := func() string {
		t.Helper()
		trash, err1 := s.store.Trash()
		todos, _, err2 := s.store.Todos(store.TodoQuery{Limit: 10})
		kept, err3 := s.store.Secrets()
		identity, _, err4 := s.store.AgentIdentity("alice")
		if err := errors.Join(err1, err2, err3, err4); err != nil || len(trash) != 1 || len(todos) != 1 || len(kept) != 1 {
			t.Fatalf("%v: %d in the trash, %d to-dos, %d secrets", err, len(trash), len(todos), len(kept))
		}
		return fmt.Sprintf("%+v %+v %+v %+v", trash, todos, kept, identity)
	}
	before := rest()

	plan, err := PlanTransfer(s.store.Access, "alice", "bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := transferred(plan), "top, wiki/mine, wiki/with-bob backup cleared; backup only 1"; got != want {
		t.Fatalf("plan:\n got %s\nwant %s", got, want)
	}
	if got := s.owners(t, "wiki/mine"); got != "alice/carol r1" {
		t.Fatalf("planning changed a page: %s", got)
	}

	done, err := s.TransferOwner("alice", "bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := transferred(done), "top done, wiki/mine done, wiki/with-bob backup cleared done; backup only 1"; got != want {
		t.Errorf("done:\n got %s\nwant %s", got, want)
	}
	for path, want := range map[string]string{"top": "bob/ r2", "wiki/mine": "bob/carol r2", "wiki/with-bob": "bob/ r2",
		"wiki/carols": "carol/alice r1", "wiki/other": "carol/ r1"} {
		if got := s.owners(t, path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	if after := rest(); after != before {
		t.Errorf("the trash, to-dos or secrets changed:\nbefore %s\nafter  %s", before, after)
	}
	if _, err := s.ReadSecret("alice", "DEPLOY_TOKEN"); err != nil {
		t.Errorf("alice can no longer read her secret: %v", err)
	}
	if _, err := s.ReadSecret("bob", "DEPLOY_TOKEN"); !errors.Is(err, ErrForbidden) {
		t.Errorf("bob reading alice's secret: %v", err)
	}
	if old, err := s.store.Trashed(binned.ID); err != nil || old.Owner != "alice" {
		t.Errorf("the page in the trash: %+v %v", old, err)
	}

	// Everything but the owners, the revision, who and when is as it was.
	now, err := s.store.Get("wiki/mine")
	if err != nil {
		t.Fatal(err)
	}
	if now.ID != mine.ID || now.Title != mine.Title || now.Content != mine.Content || !slices.Equal(now.Tags, mine.Tags) ||
		!slices.Equal(now.Sources, mine.Sources) || !now.Created.Equal(mine.Created) || now.UpdatedBy != store.Person {
		t.Errorf("the page changed:\nbefore %+v\nafter  %+v", mine.Page, now)
	}
	history, err := s.PersonHistory(mine.ID)
	if err != nil || len(history) != 2 || len(history[1].Changes) != 1 {
		t.Fatalf("history: %+v %v", history, err)
	}
	if e := history[1].Changes[0]; e.Agent != store.Person || e.Action != store.ActionTransferOwner || e.Detail != "owner alice to bob" {
		t.Errorf("history: %+v", e)
	}

	// Again: nothing is left to do.
	again, err := s.TransferOwner("alice", "bob", "")
	if err != nil || transferred(again) != "; backup only 1" {
		t.Errorf("again: %s %v", transferred(again), err)
	}
	if problems, err := s.store.Check(); err != nil || len(problems) != 0 {
		t.Errorf("check: %v %v", problems, err)
	}
}

// With a folder, only the pages in it and its subfolders: not a page with the
// folder's own name, nor folders whose names only start the same.
func TestTransferOwnerInOneFolder(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	for _, path := range []string{"wiki", "wiki/a", "wiki/sub/b", "wiki-old/c", "wikis/d", "notes/wiki/e"} {
		s.mustOwn(t, "alice", path, "")
	}
	s.mustOwn(t, "bob", "notes/bobs", "alice")
	done, err := s.TransferOwner("alice", "bob", "wiki")
	if err != nil || transferred(done) != "wiki/a done, wiki/sub/b done; backup only 0" {
		t.Errorf("wiki: %s %v", transferred(done), err)
	}
	for _, path := range []string{"wiki", "wiki-old/c", "wikis/d", "notes/wiki/e"} {
		if got := s.owners(t, path); got != "alice/ r1" {
			t.Errorf("%s: %s", path, got)
		}
	}
	for folder, want := range map[string]error{"wik": ErrNoFolder, "wiki/a": ErrNoFolder, "Wiki": store.ErrInvalidPath, "../wiki": store.ErrInvalidPath} {
		if _, err := s.TransferOwner("alice", "bob", folder); !errors.Is(err, want) {
			t.Errorf("folder %q: %v, want %v", folder, err, want)
		}
	}
}

// The new owner must be able to look after the pages: an agent with a key that
// works. The old one may be revoked: that is what the command is mostly for.
func TestTransferOwnerChecksBothNames(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob", "gone")
	s.mustOwn(t, "alice", "p", "")
	if _, _, err := Invite(s.store.Access, store.Person, "invited", time.Hour, false, AllRights); err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.Revoke("gone"); err != nil {
		t.Fatal(err)
	}
	refused := func(to string, want error) {
		t.Helper()
		if _, err := s.TransferOwner("alice", to, ""); !errors.Is(err, want) {
			t.Errorf("to %q: %v, want %v", to, err, want)
		}
		if got := s.owners(t, "p"); got != "alice/ r1" {
			t.Fatalf("to %q: the page is now %s", to, got)
		}
	}
	refused("alice", ErrTransferSame)
	for _, to := range []string{"nobody", "invited", "gone", "", store.Person} {
		refused(to, ErrTransferTo)
	}
	if _, err := s.store.Revoke("alice"); err != nil {
		t.Fatal(err)
	}
	if done, err := s.TransferOwner("alice", "bob", ""); err != nil || transferred(done) != "p done; backup only 0" {
		t.Errorf("from a revoked agent: %s %v", transferred(done), err)
	}
	// After a restore every key is cancelled: nobody can be given pages then.
	if err := s.store.RevokeAllKeys(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TransferOwner("alice", "bob", ""); !errors.Is(err, ErrTransferTo) {
		t.Errorf("to an agent without a key: %v", err)
	}
}

// A page that cannot be saved is listed with the reason and left as it is; the
// others go on, and doing it again does the rest.
func TestTransferOwnerGoesOnPastAPageItCannotSave(t *testing.T) {
	s, dir, _ := tidyInstall(t)
	for _, path := range []string{"a", "copy", "edited", "outside", "replaced", "z"} {
		s.mustOwn(t, "alice", path, "")
	}
	file := filepath.Join(dir, "pages", "outside.md")
	saved, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(slices.Clone(saved), " by hand"...), 0o600); err != nil {
		t.Fatal(err)
	}
	damaged, _ := s.store.Get("copy")
	if err := os.WriteFile(filepath.Join(dir, "revisions", damaged.ID, "1.md"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Two requests come in between the plan and the saving.
	s.beforeSave = func() {
		s.beforeSave = nil
		if _, err := s.store.Update("edited", 1, store.Change{Content: str("alice's later text"), By: "alice"}); err != nil {
			t.Error(err)
		}
		if _, err := s.store.Move("replaced", 1, "elsewhere", store.Author{Name: "alice"}); err != nil {
			t.Error(err)
		}
		if _, err := s.store.Create("replaced", "T", "another page", nil, store.Author{Name: "alice"}); err != nil {
			t.Error(err)
		}
	}
	done, err := s.TransferOwner("alice", "bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := transferred(done), "a done, copy failed, edited failed, outside failed, replaced failed, z done; backup only 0"; got != want {
		t.Errorf("done:\n got %s\nwant %s", got, want)
	}
	for i, want := range map[int]error{1: store.ErrOutsideChange, 2: store.ErrRevision, 3: store.ErrOutsideChange, 4: store.ErrOtherPage} {
		if !errors.Is(done.Steps[i].Err, want) {
			t.Errorf("%s: %v, want %v", done.Steps[i].Path, done.Steps[i].Err, want)
		}
	}
	if p, _ := s.store.Get("edited"); p.Content != "alice's later text" || p.Owner != "alice" {
		t.Errorf("edited: %+v", p)
	}
	if p, _ := s.store.Get("replaced"); p.Content != "another page" || p.Owner != "alice" {
		t.Errorf("the page that took the path: %+v", p)
	}
	if now, _ := os.ReadFile(file); string(now) != string(saved)+" by hand" {
		t.Errorf("the file changed by hand was changed: %q", now)
	}

	if _, _, err := s.store.Revert("outside"); err != nil {
		t.Fatal(err)
	}
	done, err = s.TransferOwner("alice", "bob", "")
	if want := "copy failed, edited done, elsewhere done, outside done, replaced done; backup only 0"; err != nil || transferred(done) != want {
		t.Errorf("again: %s %v, want %s", transferred(done), err, want)
	}
}

// Every kind of dismissed warning that keeps a page's fingerprint stays
// dismissed when both its pages change owner, also in two goes; so do a fact
// written twice and an old source. A real edit afterwards still brings each one
// back: for the fact, one of its words, and for the source, the day it was
// checked.
func TestTransferOwnerKeepsWarningsDismissed(t *testing.T) {
	s, dir, settings := tidyInstall(t)
	old := []store.Source{{From: "the manual", Checked: "2020-01-01"}}
	if _, err := s.Create("alice", NewPage{Path: "lonely", Title: "T", Content: "Nothing links here.", Sources: old}); err != nil {
		t.Fatal(err)
	}
	s.mustCreate(t, "alice", "one/a", tidyBase)
	s.mustCreate(t, "alice", "two/b", tidyNearLineAdded())
	s.mustCreate(t, "alice", "one/c", tidyFactHost)
	s.mustCreate(t, "alice", "two/d", fmt.Sprintf(tidyChecklist, tidyFact))
	s.mustCreate(t, "alice", "hub", "[a](/one/a) [b](/two/b) [c](/one/c) [d](/two/d)")
	now := time.Now()
	report := func() TidyReport {
		t.Helper()
		r, err := PersonTidyOf(s.store.Access, dir, settings, now)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := report()
	if len(r.NearCopies) != 1 || len(r.OldSources) != 1 || len(r.FactsTwice) != 1 || len(r.Orphans) == 0 {
		t.Fatalf("not one of each kind: %+v", r)
	}
	codes := tidyCodes(r)
	for _, code := range codes {
		if _, err := dismissOne(s.store.Access, dir, settings, code, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, folder := range []string{"one", ""} {
		if _, err := s.TransferOwner("alice", "bob", folder); err != nil {
			t.Fatal(err)
		}
		if r := report(); tidyTotal(r) != 0 || r.Dismissed != len(codes) {
			t.Errorf("after the folder %q: %v show again, %d of %d dismissed", folder, tidyCodes(r), r.Dismissed, len(codes))
		}
	}
	if got := s.owners(t, "two/b"); got != "bob/ r2" {
		t.Fatalf("two/b: %s", got)
	}
	for path, code := range map[string]string{"lonely": r.OldSources[0].Code(), "two/b": r.NearCopies[0].Code(), "one/c": r.FactsTwice[0].Code()} {
		switch path {
		case "one/c":
			s.reword(t, path, "fourteen", "twenty")
		case "lonely":
			s.setSources(t, path, store.Source{From: "the manual", Checked: "2020-01-02"})
		default:
			s.edit(t, path)
		}
		if got := tidyCodes(report()); !slices.Contains(got, code) {
			t.Errorf("after a real edit of %s, %s does not show again: %v", path, code, got)
		}
	}
}

// Undo after a transfer. The old owner's work from before it is left alone, as
// changed afterwards by the person: undoing it would give the page back. The
// new owner's later work is undone, and the page stays the new owner's.
func TestUndoAfterATransfer(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	s.mustOwn(t, "alice", "p", "")
	time.Sleep(time.Millisecond)
	since := time.Now()
	s.edit(t, "p")
	if _, err := s.TransferOwner("alice", "bob", ""); err != nil {
		t.Fatal(err)
	}
	steps, err := s.Undo("alice", since)
	if err != nil || plan(steps) != "p:skip others person" {
		t.Errorf("undo of the old owner: %q %v", plan(steps), err)
	}
	if got := s.owners(t, "p"); got != "bob/ r3" {
		t.Errorf("after undoing the old owner: %s", got)
	}
	if _, err := s.Update("bob", "p", 3, store.Change{Content: str("bob's text")}); err != nil {
		t.Fatal(err)
	}
	steps, err = s.Undo("bob", since)
	if err != nil || plan(steps) != "p:revert 3" {
		t.Errorf("undo of the new owner: %q %v", plan(steps), err)
	}
	if p, _ := s.store.Get("p"); p.Owner != "bob" || strings.Contains(p.Content, "bob's text") {
		t.Errorf("after undoing the new owner: %+v", p)
	}
}

// A transfer is the person's: more pages than the brake allows an agent go in
// one go, with approvals needed for everything and the kill switch on. A
// request an agent made for a page before it can no longer be applied.
func TestTransferOwnerAndTheLocks(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeChanges = 3 })
	s.joinAll(t, "alice", "bob")
	for i := range 6 {
		path := fmt.Sprintf("p%d", i)
		if _, err := s.store.Create(path, "T", "x", nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.Update("bob", "p0", 1, store.Change{Content: str("bob's text")})
	request := waiting(t, err)
	if _, err := s.store.Decide(request.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.store.Stop("", store.Person); err != nil {
		t.Fatal(err)
	}
	done, err := s.TransferOwner("alice", "bob", "")
	if err != nil || strings.Count(transferred(done), " done") != 6 {
		t.Errorf("transfer: %s %v", transferred(done), err)
	}
	if err := s.store.Resume(""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyApproval("bob", request.ID); !errors.Is(err, store.ErrRevision) {
		t.Errorf("a request from before the transfer: %v", err)
	}
	if stops, err := s.store.Stops(); err != nil || len(stops) != 0 {
		t.Errorf("the brake stopped someone: %+v %v", stops, err)
	}
}
