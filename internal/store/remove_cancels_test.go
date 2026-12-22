package store

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// Removing a secret, or a rule pack, cancels in the same step only the
// requests about it that could still lead to a change: pending or approved,
// not expired, of a kind that is about a secret (or a pack), under its name.
// A request about a page whose path is the same name, one about another
// name, and one that already expired are left as they were.
func TestRemovingCancelsOnlyTheWaitingRequestsAboutIt(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	request := func(action, pageID, path string, life time.Duration) int64 {
		t.Helper()
		asked++
		p := must[Approval](t)(s.RequestApproval(Approval{Agent: "bob", Action: action, PageID: pageID, Path: path,
			Revision: 1, Change: fmt.Sprintf(`{"why":"made up %d"}`, asked), Reason: "made_up"}, life, 20))
		return p.ID
	}
	if err := s.SetUpSecrets("fake-unlock", "fake-recovery"); err != nil {
		t.Fatal(err)
	}
	must[Secret](t)(s.AddSecret("FAKE", "alice", []byte("fake-locked"), nil, nil))
	must[RulePack](t)(s.SetRulePack("FAKE", "Made-up rules.\n"))

	expired := request(ActionGrantSecret, "", "FAKE", time.Minute)
	*now = now.Add(2 * time.Minute)
	grant := request(ActionGrantSecret, "", "FAKE", time.Hour)
	change := request(ActionChangeSecret, "", "FAKE", time.Hour)
	approved := request(ActionGrantSecret, "", "FAKE", time.Hour)
	must[Approval](t)(s.Decide(approved, true))
	page := request("update", "p1", "FAKE", time.Hour)
	otherSecret := request(ActionGrantSecret, "", "OTHER", time.Hour)
	proposal := request(ActionProposeRules, "", "FAKE", time.Hour)

	cancelled := must[[]int64](t)(s.RemoveSecret("FAKE"))
	if len(cancelled) != 3 || cancelled[0] != grant || cancelled[1] != change || cancelled[2] != approved {
		t.Errorf("cancelled %v, want [%d %d %d]", cancelled, grant, change, approved)
	}
	wantState(t, s, grant, ApprovalCancelled, false)
	wantState(t, s, change, ApprovalCancelled, false)
	wantState(t, s, approved, ApprovalCancelled, false)
	wantState(t, s, expired, ApprovalExpired, false)
	wantState(t, s, page, ApprovalPending, true)
	wantState(t, s, otherSecret, ApprovalPending, true)
	wantState(t, s, proposal, ApprovalPending, true) // a pack of the same name is not the secret

	cancelled = must[[]int64](t)(s.RemoveRulePack("FAKE"))
	if len(cancelled) != 1 || cancelled[0] != proposal {
		t.Errorf("cancelled %v, want [%d]", cancelled, proposal)
	}
	wantState(t, s, proposal, ApprovalCancelled, false)
	wantState(t, s, page, ApprovalPending, true)
	wantState(t, s, otherSecret, ApprovalPending, true)

	// A removal that is refused cancels nothing.
	if _, err := s.RemoveSecret("OTHER"); err == nil {
		t.Fatal("removed a secret that does not exist")
	}
	wantState(t, s, otherSecret, ApprovalPending, true)
}

// Redacting a page cancels only the requests to change that page that could
// still lead to a change, and drops what they hold. Those that hold no text of
// the page (trash, move, bring back), those about another page, and one that
// already ran out stay as they were. The log names the numbers.
func TestCancelPageEditsCancelsOnlyThatPagesWaitingEdits(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	asked := 0
	request := func(action, pageID string, life time.Duration) int64 {
		t.Helper()
		asked++
		return must[Approval](t)(s.RequestApproval(Approval{Agent: "bob", Action: action, PageID: pageID, Path: "notes/a",
			Revision: 1, Change: fmt.Sprintf(`{"content":"made up %d"}`, asked), Reason: "made_up"}, life, 20)).ID
	}
	expired := request(ActionUpdate, "p1", time.Minute)
	*now = now.Add(2 * time.Minute)
	waiting := request(ActionUpdate, "p1", time.Hour)
	approved := request(ActionUpdate, "p1", time.Hour)
	must[Approval](t)(s.Decide(approved, true))
	others := []int64{request("delete", "p1", time.Hour), request("move", "p1", time.Hour), request("restore_page", "p1", time.Hour),
		request(ActionUpdate, "p2", time.Hour), request("create", "", time.Hour)}

	page := Record{ID: "p1", Path: "notes/a", Revision: 3}
	if ids := must[[]int64](t)(s.CancelPageEdits(page)); len(ids) != 2 || ids[0] != waiting || ids[1] != approved {
		t.Errorf("cancelled %v, want [%d %d]", ids, waiting, approved)
	}
	wantState(t, s, waiting, ApprovalCancelled, false)
	wantState(t, s, approved, ApprovalCancelled, false)
	wantState(t, s, expired, ApprovalExpired, false)
	for _, id := range others {
		wantState(t, s, id, ApprovalPending, true)
	}
	e := must[[]Entry](t)(s.Activity("", 1))[0]
	if e.Agent != Person || e.Action != "cancel_requests" || e.PageID != "p1" || e.Path != "notes/a" || e.Revision != 3 ||
		e.Detail != fmt.Sprintf("cancelled waiting requests %d, %d", waiting, approved) {
		t.Errorf("the log: %+v", e)
	}

	// With none left, nothing is cancelled and nothing is logged.
	if ids := must[[]int64](t)(s.CancelPageEdits(page)); len(ids) != 0 {
		t.Errorf("a second time: %v", ids)
	}
	if again := must[[]Entry](t)(s.Activity("", 1))[0]; again.ID != e.ID {
		t.Errorf("logged with nothing cancelled: %+v", again)
	}
}

// Revoking an agent cancels every kind of request it made that could still lead
// to a change, and drops what they hold. One that already ran out stays as it was,
// and so do other agents' requests, also those about the same things. The log
// names the numbers.
func TestRevokingCancelsOnlyThatAgentsWaitingRequests(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	for _, name := range []string{"bot", "bob"} {
		must[int](t)(0, s.SaveInvite(name, "hash of "+name, now.Add(time.Hour), false, "pages-read", Person))
	}
	request := func(agent, action, pageID, path string, life time.Duration) int64 {
		t.Helper()
		return must[Approval](t)(s.RequestApproval(Approval{Agent: agent, Action: action, PageID: pageID, Path: path,
			Revision: 1, Change: `{"why":"made up"}`, Reason: "made_up"}, life, 20)).ID
	}
	expired := request("bot", ActionProposeRules, "", "first", time.Minute)
	*now = now.Add(2 * time.Minute)
	var mine, others []int64
	for _, r := range [][3]string{{ActionUpdate, "p1", "notes"}, {"delete", "p1", "notes"}, {ActionChangeSecret, "", "FAKE"},
		{ActionGrantSecret, "", "FAKE"}, {ActionProposeRules, "", "pack"}} {
		mine = append(mine, request("bot", r[0], r[1], r[2], time.Hour))
		others = append(others, request("bob", r[0], r[1], r[2], time.Hour))
	}
	must[Approval](t)(s.Decide(mine[0], true)) // approved, and not applied yet

	cancelled := must[[]int64](t)(s.Revoke("bot"))
	if !slices.Equal(cancelled, mine) {
		t.Errorf("cancelled %v, want %v", cancelled, mine)
	}
	for _, id := range mine {
		wantState(t, s, id, ApprovalCancelled, false)
	}
	for _, id := range others {
		wantState(t, s, id, ApprovalPending, true)
	}
	wantState(t, s, expired, ApprovalExpired, false)
	if log := must[[]Entry](t)(s.Activity(Person, 1)); log[0].Action != "revoke" || log[0].Detail != "bot, cancelled waiting requests 2, 4, 6, 8, 10" {
		t.Errorf("log: %+v", log)
	}

	// A revoke that is refused cancels nothing.
	left := request("nobody", ActionProposeRules, "", "pack", time.Hour)
	if _, err := s.Revoke("nobody"); err == nil {
		t.Fatal("revoked an agent that does not exist")
	}
	wantState(t, s, left, ApprovalPending, true)
}
