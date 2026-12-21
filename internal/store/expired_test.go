package store

import (
	"testing"
	"time"
)

// What an expired request asked for is dropped when Fipni starts and when the
// person asks for the list, not only when some agent next asks for an
// approval: on a quiet install it would stay in the database, and in every
// backup. A request that has not expired keeps it.
func TestExpiredRequestsDropWhatTheyAskedFor(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	now := clock(s)
	*now = time.Date(2020, 1, 1, 12, 0, 0, 0, time.UTC)
	old, err := s.RequestApproval(Approval{Agent: "alice", Action: "update", PageID: "p1", Path: "notes/a", Revision: 1,
		Change: `{"content":"made-up text one"}`, Reason: "not_owner"}, time.Hour, 5)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := s.RequestApproval(Approval{Agent: "alice", Action: "update", PageID: "p1", Path: "notes/a", Revision: 1,
		Change: `{"content":"made-up text two"}`, Reason: "not_owner"}, 10*time.Hour, 5)
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(2 * time.Hour)
	if err := s.DropExpiredChanges(); err != nil {
		t.Fatal(err)
	}
	if got := must[Approval](t)(s.Approval(old.ID)); got.Change != "" {
		t.Errorf("an expired request still holds what it asked for: %q", got.Change)
	}
	if got := must[Approval](t)(s.Approval(fresh.ID)); got.Change == "" {
		t.Error("a request that has not expired lost what it asked for")
	}

	// Started again much later: the other one has expired too, and goes at start.
	s.Close()
	s = open(t, dir)
	if got := must[Approval](t)(s.Approval(fresh.ID)); got.Change != "" {
		t.Errorf("after a start, an expired request still holds what it asked for: %q", got.Change)
	}
}
