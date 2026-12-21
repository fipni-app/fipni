package cli

import (
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// fipni approvals drops what expired requests asked for, with no new request.
func TestApprovalsDropsWhatExpiredRequestsAskedFor(t *testing.T) {
	in := newInstall(t)
	p, err := in.store.RequestApproval(store.Approval{Agent: "alice", Action: "update", PageID: "p1", Path: "notes/a",
		Revision: 1, Change: `{"content":"made-up text"}`, Reason: "not_owner"}, time.Nanosecond, 5)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	if code, _, errs := in.fipni("en", "approvals"); code != exitOK {
		t.Fatalf("approvals: exit %d: %s", code, errs)
	}
	got, err := in.store.Approval(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Change != "" {
		t.Errorf("after fipni approvals, an expired request still holds what it asked for: %q", got.Change)
	}
}
