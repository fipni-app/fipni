package core

import (
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

// trashedPage makes a page of alice's, with carol as its backup owner, and has
// alice move it to the trash.
func (s *Service) trashedPage(t *testing.T) store.Record {
	t.Helper()
	page, err := s.Create("alice", NewPage{Path: "notes/p", Title: "T", Content: "alice's text", BackupOwner: "carol"})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := s.Delete("alice", "notes/p", 1)
	if err != nil {
		t.Fatal(err)
	}
	if gone.ID != page.ID {
		t.Fatalf("trashed %s, made %s", gone.ID, page.ID)
	}
	return gone.Record
}

// Bringing a page back from the trash follows the rule for every other change
// to a page: another agent's page waits for the person. Nothing comes back
// until the person approves and the agent applies the request.
func TestBringingBackAnotherAgentsPageWaitsForApproval(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	page := s.trashedPage(t)

	_, err := s.Restore("bob", page.ID, "")
	request := waiting(t, err)
	if request.Agent != "bob" || request.Action != "restore_page" || request.Reason != ReasonNotOwner ||
		request.PageID != page.ID || request.Path != "notes/p" || request.Revision != 1 {
		t.Errorf("the request: %+v", request)
	}
	if got := s.lastLog(t); got != "bob ask_approval notes/p 1" {
		t.Errorf("log: %s", got)
	}
	// To another path it waits as well, as a request of its own.
	_, err = s.Restore("bob", page.ID, "notes/elsewhere")
	if other := waiting(t, err); other.ID == request.ID {
		t.Errorf("one request for two different changes: %+v", other)
	}
	for _, at := range []string{"notes/p", "notes/elsewhere"} {
		if _, err := s.store.Get(at); err == nil {
			t.Errorf("a page is in use at %s", at)
		}
	}
	if trashed, err := s.store.Trashed(page.ID); err != nil || trashed.Revision != 1 || trashed.Owner != "alice" {
		t.Errorf("in the trash: %+v %v", trashed, err)
	}

	// Asking again changes nothing, and neither does applying before the
	// person has answered.
	_, err = s.ApplyApproval("bob", request.ID)
	want(t, err, store.ErrNotApproved)
	if _, err := s.store.Get("notes/p"); err == nil {
		t.Error("the page came back without the person")
	}

	s.decide(t, request.ID, true)
	back, err := s.ApplyApproval("bob", request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if back.ID != page.ID || back.Path != "notes/p" || back.Content != "alice's text" || back.Owner != "alice" || back.BackupOwner != "carol" {
		t.Errorf("the page that came back: %+v", back.Page)
	}
	if got := s.lastLog(t); !strings.HasPrefix(got, "bob restore_page notes/p approval ") {
		t.Errorf("log: %s", got)
	}
}

// A page's owner and its backup owner bring it back at once, as they may
// change it at once. So does any agent when neither of the two still has
// access, or when the person turned approvals off.
func TestBringingBackWithoutApproval(t *testing.T) {
	for name, c := range map[string]struct {
		who     string
		setting func(*config.Config)
		before  func(s *Service) error
	}{
		"its owner":                         {who: "alice"},
		"its backup owner":                  {who: "carol"},
		"anyone, with approvals turned off": {who: "bob", setting: approvalsOff},
		"anyone, once neither owner has access": {who: "bob", before: func(s *Service) error {
			if _, err := s.store.Revoke("alice"); err != nil {
				return err
			}
			_, err := s.store.Revoke("carol")
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			settings := []func(*config.Config){}
			if c.setting != nil {
				settings = append(settings, c.setting)
			}
			s := newService(t, settings...)
			s.joinAll(t, "alice", "bob", "carol")
			page := s.trashedPage(t)
			if c.before != nil {
				if err := c.before(s); err != nil {
					t.Fatal(err)
				}
			}
			back, err := s.Restore(c.who, page.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			if back.ID != page.ID || back.Path != "notes/p" || back.Owner != "alice" {
				t.Errorf("the page that came back: %+v", back.Page)
			}
			if open, err := s.store.Approvals(false, 10); err != nil || len(open) != 0 {
				t.Errorf("requests were made: %+v %v", open, err)
			}
		})
	}
}

// With one owner gone and the other still there, the page still has someone
// who looks after it: another agent waits.
func TestBringingBackWaitsWhileOneOwnerHasAccess(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	page := s.trashedPage(t)
	if _, err := s.store.Revoke("alice"); err != nil {
		t.Fatal(err)
	}
	_, err := s.Restore("bob", page.ID, "")
	if request := waiting(t, err); request.Reason != ReasonNotOwner {
		t.Errorf("the request: %+v", request)
	}
}
