package core

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// joinAll gives each name a key.
func (s *Service) joinAll(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		s.mustJoin(t, name)
	}
}

// waiting checks that err asks for approval, and returns the request.
func waiting(t *testing.T, err error) store.Approval {
	t.Helper()
	var needed *ApprovalNeeded
	if !errors.As(err, &needed) || ErrorCode(err) != "approval_needed" {
		t.Fatalf("error = %v, want approval needed", err)
	}
	return needed.Request
}

// unchanged checks that a page is still exactly as it was.
func (s *Service) unchanged(t *testing.T, path string, revision int, content string) {
	t.Helper()
	got, err := s.read(path)
	if err != nil || got.Revision != revision || got.Content != content {
		t.Errorf("%s changed: %+v %v", path, got.Page, err)
	}
}

func (s *Service) decide(t *testing.T, id int64, approve bool) {
	t.Helper()
	if _, err := s.store.Decide(id, approve); err != nil {
		t.Fatal(err)
	}
}

// The default rule: your own pages, go ahead.
func TestOwnPagesNeedNoApproval(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	page, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "1", BackupOwner: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "p", 1, store.Change{Content: str("a completely different page")}); err != nil {
		t.Error(err)
	}
	// The backup owner counts as an owner.
	if _, err := s.Update("bob", "p", 2, store.Change{Content: str("3")}); err != nil {
		t.Error(err)
	}
	if _, err := s.Delete("alice", "p", 3); err != nil {
		t.Error(err)
	}
	if _, err := s.Restore("alice", page.ID, ""); err != nil {
		t.Error(err)
	}
	if open, _ := s.store.Approvals(false, 10); len(open) != 0 {
		t.Errorf("requests were made: %+v", open)
	}
}

// The default rule: another agent's page, ask first. Nothing changes until a
// person approves.
func TestOthersPagesWaitForApproval(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "alice's text"}); err != nil {
		t.Fatal(err)
	}

	_, err := s.Update("bob", "p", 1, store.Change{Content: str("bob's text")})
	edit := waiting(t, err)
	if edit.Agent != "bob" || edit.Action != "update" || edit.Path != "p" || edit.Revision != 1 ||
		edit.Reason != ReasonNotOwner || edit.State != store.ApprovalPending {
		t.Errorf("request: %+v", edit)
	}
	s.unchanged(t, "p", 1, "alice's text")

	_, err = s.Delete("bob", "p", 1)
	trash := waiting(t, err)
	s.unchanged(t, "p", 1, "alice's text")
	if trash.ID == edit.ID {
		t.Error("two different changes got one request")
	}

	// Asking again for the same change gives the same request.
	_, err = s.Update("bob", "p", 1, store.Change{Content: str("bob's text")})
	if again := waiting(t, err); again.ID != edit.ID {
		t.Errorf("asking again made request %d, want %d", again.ID, edit.ID)
	}

	// The log shows the asking, and nothing was refused or changed.
	entries, _ := s.store.Activity("bob", 10)
	var got []string
	for _, e := range entries {
		got = append(got, e.Action)
	}
	if strings.Join(got, " ") != "ask_approval ask_approval join" {
		t.Errorf("bob's log: %q", got)
	}
}

func TestApplyingAnApprovedChange(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "alice's text", Tags: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Update("bob", "p", 1, store.Change{Content: str("bob's text"), Tags: &[]string{}})
	request := waiting(t, err)

	// Not before a person approves it.
	_, err = s.ApplyApproval("bob", request.ID)
	want(t, err, store.ErrNotApproved)
	s.unchanged(t, "p", 1, "alice's text")

	s.decide(t, request.ID, true)

	// Never by another agent.
	_, err = s.ApplyApproval("carol", request.ID)
	want(t, err, ErrForbidden)
	_, err = s.ApplyApproval("alice", request.ID)
	want(t, err, ErrForbidden)
	s.unchanged(t, "p", 1, "alice's text")

	// The agent that asked gets exactly what it asked for, which "sets the
	// tags to none" shows: the stored request kept that apart from "leave
	// the tags alone".
	got, err := s.ApplyApproval("bob", request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != "bob's text" || got.Revision != 2 || got.UpdatedBy != "bob" || got.Owner != "alice" || len(got.Tags) != 0 {
		t.Errorf("applied: %+v", got.Page)
	}
	if p, _ := s.Approval("bob", request.ID); p.State != store.ApprovalApplied {
		t.Errorf("request is %s", p.State)
	}

	// Only once.
	_, err = s.ApplyApproval("bob", request.ID)
	want(t, err, store.ErrNotApproved)
	s.unchanged(t, "p", 2, "bob's text")

	// The log tells the story, newest first: every refused try is in it.
	entries, _ := s.store.Activity("", 5)
	var story []string
	for _, e := range entries {
		code, _, _ := strings.Cut(e.Detail, ":") // a refusal's reason follows its code
		story = append(story, strings.TrimSpace(e.Agent+" "+e.Action+" "+code))
	}
	wanted := "bob refused apply_approval not_approved|bob update approval 1|alice refused apply_approval forbidden|" +
		"carol refused apply_approval forbidden|person approve 1"
	if strings.Join(story, "|") != wanted {
		t.Errorf("log:\n got %q\nwant %q", strings.Join(story, "|"), wanted)
	}
}

func TestApprovalCannotBeMisused(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "one"}); err != nil {
		t.Fatal(err)
	}

	t.Run("denied", func(t *testing.T) {
		_, err := s.Update("bob", "p", 1, store.Change{Content: str("denied")})
		request := waiting(t, err)
		s.decide(t, request.ID, false)
		_, err = s.ApplyApproval("bob", request.ID)
		want(t, err, store.ErrNotApproved)
		s.unchanged(t, "p", 1, "one")
	})

	t.Run("unknown number", func(t *testing.T) {
		_, err := s.ApplyApproval("bob", 999)
		want(t, err, store.ErrNoSuchApproval)
		if ErrorCode(err) != "not_found" {
			t.Errorf("code %q", ErrorCode(err))
		}
	})

	t.Run("not identified", func(t *testing.T) {
		_, err := s.ApplyApproval("", 1)
		want(t, err, ErrForbidden)
	})

	t.Run("page changed since", func(t *testing.T) {
		_, err := s.Update("bob", "p", 1, store.Change{Content: str("late")})
		request := waiting(t, err)
		if _, err := s.Update("alice", "p", 1, store.Change{Content: str("two")}); err != nil {
			t.Fatal(err)
		}
		s.decide(t, request.ID, true)
		_, err = s.ApplyApproval("bob", request.ID)
		want(t, err, store.ErrRevision)
		s.unchanged(t, "p", 2, "two")
	})

	// A different page now at the same path and revision is not the page the
	// person approved a change to.
	t.Run("another page at the same place", func(t *testing.T) {
		if _, err := s.Create("alice", NewPage{Path: "swap", Title: "T", Content: "first"}); err != nil {
			t.Fatal(err)
		}
		_, err := s.Update("bob", "swap", 1, store.Change{Content: str("bob's")})
		request := waiting(t, err)
		if _, err := s.Delete("alice", "swap", 1); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Create("alice", NewPage{Path: "swap", Title: "T", Content: "second"}); err != nil {
			t.Fatal(err)
		}
		s.decide(t, request.ID, true)
		_, err = s.ApplyApproval("bob", request.ID)
		want(t, err, store.ErrNotApproved)
		s.unchanged(t, "swap", 1, "second")
	})

	// A change that is not allowed at all is refused outright: no person is
	// asked to approve something that could not happen.
	t.Run("forbidden is not asked", func(t *testing.T) {
		before, _ := s.store.Approvals(false, 100)
		_, err := s.Update("bob", "p", 2, store.Change{Owner: str("bob")})
		want(t, err, ErrForbidden)
		_, err = s.Update("bob", "p", 1, store.Change{Content: str("stale")})
		want(t, err, store.ErrRevision)
		_, err = s.Update("bob", "nothing-here", 1, store.Change{Content: str("x")})
		want(t, err, store.ErrNotFound)
		_, err = s.Update("bob", "p", 2, store.Change{Content: str(strings.Repeat("x", MaxContentBytes+1))})
		want(t, err, ErrInvalid)
		_, err = s.Update("bob", "p", 2, store.Change{Tags: &[]string{"Not A Tag"}})
		want(t, err, store.ErrInvalidTag)
		after, _ := s.store.Approvals(false, 100)
		if len(after) != len(before) {
			t.Errorf("requests were stored for refused changes: %d, then %d", len(before), len(after))
		}
	})

	t.Run("an agent cannot set the approval itself", func(t *testing.T) {
		_, err := s.Update("bob", "p", 2, store.Change{Content: str("x")})
		request := waiting(t, err)
		s.decide(t, request.ID, true)
		// Going around ApplyApproval, with the number in the change.
		_, err = s.Update("bob", "p", 2, store.Change{Content: str("sneaky"), Approval: request.ID})
		waiting(t, err)
		s.unchanged(t, "p", 2, "two")
	})

	t.Run("waiting limit", func(t *testing.T) {
		open, _ := s.store.Approvals(true, 100)
		for i := len(open); i < MaxWaiting; i++ {
			_, err := s.Update("bob", "p", 2, store.Change{Title: str("t" + strings.Repeat("x", i))})
			waiting(t, err)
		}
		_, err := s.Update("bob", "p", 2, store.Change{Title: str("one too many")})
		want(t, err, store.ErrTooManyWaiting)
		if ErrorCode(err) != "too_many_waiting" {
			t.Errorf("code %q", ErrorCode(err))
		}
	})
}

// Two tries at once still apply an approved change only once.
func TestApprovedChangeAppliesOnceUnderRace(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "one"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("bob", "p", 1); err == nil {
		t.Fatal("not asked")
	}
	s.decide(t, 1, true)
	var wg sync.WaitGroup
	results := make(chan error, 20)
	for range 20 {
		wg.Go(func() {
			_, err := s.ApplyApproval("bob", 1)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	applied := 0
	for err := range results {
		if err == nil {
			applied++
		} else if !errors.Is(err, store.ErrNotApproved) && !errors.Is(err, store.ErrNotFound) {
			t.Errorf("unexpected: %v", err)
		}
	}
	if applied != 1 {
		t.Errorf("applied %d times", applied)
	}
	if trash, _ := s.store.Trash(); len(trash) != 1 {
		t.Errorf("trash: %+v", trash)
	}
}

// When nobody with access looks after a page, anyone may change it.
func TestPagesNobodyLooksAfterNeedNoApproval(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "one"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.Revoke("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("bob", "p", 1, store.Change{Content: str("two")}); err != nil {
		t.Error(err)
	}
	if _, err := s.store.Create("old", "T", "from before agents", nil, store.Author{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete("bob", "old", 1); err != nil {
		t.Error(err)
	}
}

func TestApprovalForAllChanges(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalAllChanges })
	s.joinAll(t, "alice", "bob")

	// Even making a new page waits, and so does everything after it.
	_, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "one", Tags: []string{"x"}, BackupOwner: "bob"})
	create := waiting(t, err)
	if create.Reason != ReasonAllChanges || create.Action != "create" || create.Path != "p" {
		t.Errorf("request: %+v", create)
	}
	if _, err := s.read("p"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the page was made: %v", err)
	}
	s.decide(t, create.ID, true)
	made, err := s.ApplyApproval("alice", create.ID)
	if err != nil || made.Owner != "alice" || made.BackupOwner != "bob" || made.Content != "one" || len(made.Tags) != 1 {
		t.Fatalf("made: %+v %v", made.Page, err)
	}

	_, err = s.Update("alice", "p", 1, store.Change{Content: str("two")})
	update := waiting(t, err)
	s.decide(t, update.ID, true)
	if _, err := s.ApplyApproval("alice", update.ID); err != nil {
		t.Fatal(err)
	}

	_, err = s.Delete("alice", "p", 2)
	trash := waiting(t, err)
	s.decide(t, trash.ID, true)
	if _, err := s.ApplyApproval("alice", trash.ID); err != nil {
		t.Fatal(err)
	}

	_, err = s.Restore("alice", made.ID, "q")
	restore := waiting(t, err)
	if restore.Path != "p" || restore.PageID != made.ID {
		t.Errorf("restore request: %+v", restore)
	}
	s.decide(t, restore.ID, true)
	back, err := s.ApplyApproval("alice", restore.ID)
	if err != nil || back.Path != "q" || back.Content != "two" {
		t.Errorf("restored: %+v %v", back.Page, err)
	}
}

func TestApprovalForNothing(t *testing.T) {
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "one"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("bob", "p", 1, store.Change{Content: str("two")}); err != nil {
		t.Error(err)
	}
	if _, err := s.Delete("bob", "p", 2); err != nil {
		t.Error(err)
	}
	// Taking someone's page is still refused: that is an ownership rule, not an approval.
	if open, _ := s.store.Approvals(false, 10); len(open) != 0 {
		t.Errorf("requests were made: %+v", open)
	}
}

// A setting core does not know gets the strictest rule, never none.
func TestUnknownRuleIsStrictest(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.ApprovalFor = "" })
	s.joinAll(t, "alice")
	_, err := s.Create("alice", NewPage{Path: "p", Title: "T"})
	if waiting(t, err).Reason != ReasonAllChanges {
		t.Error("wrong reason")
	}
}

func TestAgentsSeeOnlyTheirOwnRequests(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Update("bob", "p", 1, store.Change{Content: str("private plan")})
	request := waiting(t, err)
	mine, err := s.Approval("bob", request.ID)
	if err != nil || mine.State != store.ApprovalPending || mine.Change != "" {
		t.Errorf("bob's view: %+v %v", mine, err)
	}
	_, err = s.Approval("carol", request.ID)
	want(t, err, ErrForbidden)
}
