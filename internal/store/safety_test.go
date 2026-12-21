package store

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// clock lets a test move time forward.
func clock(s *Store) *time.Time {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return &now
}

// asked makes each request ask for a different change: asking for the very
// same change again gives back the same request.
var asked int

func ask(t *testing.T, s *Store, agent string, max int) (Approval, error) {
	t.Helper()
	asked++
	return s.RequestApproval(Approval{Agent: agent, Action: "update", PageID: "p1", Path: "notes/a",
		Revision: 3, Change: fmt.Sprintf(`{"content":"text %d"}`, asked), Reason: "not_owner"}, time.Hour, max)
}

func actions(t *testing.T, s *Store, agent string) []string {
	t.Helper()
	entries := must[[]Entry](t)(s.Activity(agent, 100))
	out := []string{}
	for i := len(entries) - 1; i >= 0; i-- {
		out = append(out, entries[i].Agent+" "+entries[i].Action+" "+entries[i].Detail)
	}
	return out
}

func wantState(t *testing.T, s *Store, id int64, state string, keepsChange bool) {
	t.Helper()
	p := must[Approval](t)(s.Approval(id))
	if p.State != state || (p.Change != "") != keepsChange {
		t.Errorf("request %d: state %q, change %q; want %q, change kept: %v", id, p.State, p.Change, state, keepsChange)
	}
}

func TestApprovalIsKeptAndDecidedOnce(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	*now = now.In(time.FixedZone("five hours behind", -5*3600)) // a clock that is not in UTC
	p := must[Approval](t)(ask(t, s, "bot-a", 20))
	if p.ID != 1 || p.State != ApprovalPending {
		t.Fatalf("new request = %+v", p)
	}
	// The times given back are the ones the database will give back later.
	if again := must[Approval](t)(s.Approval(1)); !p.Created.Equal(again.Created) || p.Created.Location() != time.UTC ||
		p.Expires.Location() != time.UTC {
		t.Errorf("times: %v %v, stored %v", p.Created, p.Expires, again.Created)
	}
	wantState(t, s, 1, ApprovalPending, true)

	// The list leaves out the change, which can be large.
	list := must[[]Approval](t)(s.Approvals(true, 50))
	if len(list) != 1 || list[0].Change != "" || list[0].Path != "notes/a" {
		t.Errorf("open list = %+v", list)
	}

	if d := must[Approval](t)(s.Decide(1, true)); d.Decided.Location() != time.UTC {
		t.Errorf("decided: %v", d.Decided)
	}
	wantState(t, s, 1, ApprovalApproved, true)

	// A decision is final: it cannot be made again, either way.
	_, err := s.Decide(1, false)
	wantErr(t, err, ErrNotWaiting)
	_, err = s.Decide(1, true)
	wantErr(t, err, ErrNotWaiting)
	_, err = s.Decide(99, true)
	wantErr(t, err, ErrNoSuchApproval)

	got := actions(t, s, "")
	want := []string{"bot-a ask_approval 1", "person approve 1"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("log = %q, want %q", got, want)
	}
}

func TestDeniedRequestForgetsTheChange(t *testing.T) {
	s := open(t, t.TempDir())
	must[Approval](t)(ask(t, s, "bot-a", 20))
	must[Approval](t)(s.Decide(1, false))
	wantState(t, s, 1, ApprovalDenied, false)
	if open := must[[]Approval](t)(s.Approvals(true, 50)); len(open) != 0 {
		t.Errorf("a denied request is still listed as open: %+v", open)
	}
	if all := must[[]Approval](t)(s.Approvals(false, 50)); len(all) != 1 {
		t.Errorf("the full list should still show it: %+v", all)
	}
}

func TestExpiredRequestCannotBeDecided(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	must[Approval](t)(ask(t, s, "bot-a", 20))
	must[Approval](t)(ask(t, s, "bot-a", 20))
	must[Approval](t)(s.Decide(2, true))

	*now = now.Add(time.Hour) // exactly the end of its life counts as expired
	for _, id := range []int64{1, 2} {
		wantState(t, s, id, ApprovalExpired, true)
		_, err := s.Decide(id, true)
		wantErr(t, err, ErrNotWaiting)
	}
	if open := must[[]Approval](t)(s.Approvals(true, 50)); len(open) != 0 {
		t.Errorf("expired requests are listed as open: %+v", open)
	}

	// The next request drops what the expired ones asked for.
	must[Approval](t)(ask(t, s, "bot-b", 20))
	wantState(t, s, 1, ApprovalExpired, false)
	wantState(t, s, 2, ApprovalExpired, false)
	wantState(t, s, 3, ApprovalPending, true)
}

func TestWaitingLimitIsPerAgent(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	must[Approval](t)(ask(t, s, "bot-a", 2))
	must[Approval](t)(ask(t, s, "bot-a", 2))
	_, err := ask(t, s, "bot-a", 2)
	wantErr(t, err, ErrTooManyWaiting)

	// Another agent is not held back by it.
	must[Approval](t)(ask(t, s, "bot-b", 2))

	// An approved request still counts: it can still lead to a change.
	must[Approval](t)(s.Decide(1, true))
	_, err = ask(t, s, "bot-a", 2)
	wantErr(t, err, ErrTooManyWaiting)

	// A denied one does not.
	must[Approval](t)(s.Decide(2, false))
	must[Approval](t)(ask(t, s, "bot-a", 2))

	// Nor do expired ones.
	*now = now.Add(2 * time.Hour)
	must[Approval](t)(ask(t, s, "bot-a", 2))
	must[Approval](t)(ask(t, s, "bot-a", 2))

	// The refused request was not stored or logged.
	for _, p := range must[[]Approval](t)(s.Approvals(false, 50)) {
		if p.ID > 7 {
			t.Errorf("unexpected request %+v", p)
		}
	}
}

func TestRestoreCancelsOpenApprovals(t *testing.T) {
	s := open(t, t.TempDir())
	for range 3 {
		must[Approval](t)(ask(t, s, "bot-a", 20))
	}
	must[Approval](t)(s.Decide(2, true))
	must[Approval](t)(s.Decide(3, false))

	if err := s.RevokeAllKeys(); err != nil {
		t.Fatal(err)
	}
	wantState(t, s, 1, ApprovalCancelled, false)
	wantState(t, s, 2, ApprovalCancelled, false)
	wantState(t, s, 3, ApprovalDenied, false)
	_, err := s.Decide(1, true)
	wantErr(t, err, ErrNotWaiting)
}

func TestAskingAgainGivesTheSameRequest(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	same := Approval{Agent: "bot-a", Action: "update", PageID: "p1", Path: "notes/a", Revision: 3, Change: `{"content":"x"}`}
	first := must[Approval](t)(s.RequestApproval(same, time.Hour, 1))
	// Even at its limit, the agent gets its open request back rather than a refusal.
	again := must[Approval](t)(s.RequestApproval(same, time.Hour, 1))
	if again.ID != first.ID || again.State != ApprovalPending {
		t.Errorf("asked again: %+v, first %+v", again, first)
	}
	// Still the same once approved: the agent is told to apply it.
	must[Approval](t)(s.Decide(first.ID, true))
	if again := must[Approval](t)(s.RequestApproval(same, time.Hour, 1)); again.ID != first.ID || again.State != ApprovalApproved {
		t.Errorf("asked after approval: %+v", again)
	}
	if got := actions(t, s, "bot-a"); len(got) != 1 {
		t.Errorf("asking again was logged again: %q", got)
	}

	// Any difference makes it another request: another agent, page revision or change.
	for _, other := range []Approval{
		{Agent: "bot-b", Action: "update", PageID: "p1", Path: "notes/a", Revision: 3, Change: `{"content":"x"}`},
		{Agent: "bot-a", Action: "update", PageID: "p1", Path: "notes/a", Revision: 4, Change: `{"content":"x"}`},
		{Agent: "bot-a", Action: "delete", PageID: "p1", Path: "notes/a", Revision: 3, Change: `{"content":"x"}`},
	} {
		if p := must[Approval](t)(s.RequestApproval(other, time.Hour, 5)); p.ID == first.ID {
			t.Errorf("%+v was taken for the first request", other)
		}
	}

	// A closed request is never handed back.
	*now = now.Add(2 * time.Hour)
	if p := must[Approval](t)(s.RequestApproval(same, time.Hour, 5)); p.ID == first.ID || p.State != ApprovalPending {
		t.Errorf("an expired request was handed back: %+v", p)
	}
}

func TestNumbersAreNeverReused(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Approval](t)(ask(t, s, "bot-a", 20))
	must[Approval](t)(ask(t, s, "bot-a", 20))
	if _, err := s.db.Exec("DELETE FROM approvals WHERE id = 2"); err != nil {
		t.Fatal(err)
	}
	if p := must[Approval](t)(ask(t, s, "bot-a", 20)); p.ID != 3 {
		t.Errorf("new request got number %d, want 3", p.ID)
	}
}

// pull pulls a switch and checks whether that call was the one that pulled it.
func pull(t *testing.T, s *Store, agent, by string, wantPulled bool) Stop {
	t.Helper()
	got, pulled, err := s.Stop(agent, by)
	if err != nil || pulled != wantPulled {
		t.Fatalf("Stop(%q, %q): pulled %v, want %v; %v", agent, by, pulled, wantPulled, err)
	}
	return got
}

func TestSwitches(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if _, on, err := s.StoppedFor("bot-a"); on || err != nil {
		t.Fatalf("stopped before anything was pulled: %v %v", on, err)
	}

	// The brake stops one agent only.
	pull(t, s, "bot-a", Brake, true)
	if got, on, _ := s.StoppedFor("bot-a"); !on || got.By != Brake {
		t.Errorf("bot-a: %+v %v", got, on)
	}
	if _, on, _ := s.StoppedFor("bot-b"); on {
		t.Error("the brake on bot-a stopped bot-b too")
	}

	// The kill switch stops everyone, and wins when both are on.
	pull(t, s, "", "bot-b", true)
	for _, agent := range []string{"bot-a", "bot-b", "bot-c"} {
		if got, on, _ := s.StoppedFor(agent); !on || got.Agent != "" || got.By != "bot-b" {
			t.Errorf("%s: %+v %v", agent, got, on)
		}
	}

	// Pulling it again keeps who pulled it first, and is not logged again.
	if got := pull(t, s, "", "bot-c", false); got.By != "bot-b" {
		t.Errorf("pulled again: %+v", got)
	}

	// It survives a restart.
	s.Close()
	s = open(t, dir)
	if _, on, _ := s.StoppedFor("bot-c"); !on {
		t.Error("the kill switch was lost on restart")
	}
	if got := must[[]Stop](t)(s.Stops()); len(got) != 2 || got[0].Agent != "" || got[1].Agent != "bot-a" {
		t.Errorf("stops = %+v", got)
	}

	// Releasing the kill switch leaves the brake on bot-a.
	if err := s.Resume(""); err != nil {
		t.Fatal(err)
	}
	wantErr(t, s.Resume(""), ErrNotStopped)
	if _, on, _ := s.StoppedFor("bot-c"); on {
		t.Error("bot-c is still stopped")
	}
	if _, on, _ := s.StoppedFor("bot-a"); !on {
		t.Error("releasing the kill switch released the brake too")
	}
	if err := s.Resume("bot-a"); err != nil {
		t.Fatal(err)
	}

	got := actions(t, s, "")
	want := []string{"bot-a brake ", "bot-b stop ", "person resume ", "person resume bot-a"}
	if len(got) != len(want) {
		t.Fatalf("log = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("log = %q, want %q", got, want)
			break
		}
	}

	_, _, err := s.Stop("Not A Name", Person)
	wantErr(t, err, ErrNoSuchAgent)
}

// approve stores a request matching a change and approves it, the way a
// person would.
func approve(t *testing.T, s *Store, agent, action string, page Record) int64 {
	t.Helper()
	asked++
	p := must[Approval](t)(s.RequestApproval(Approval{Agent: agent, Action: action, PageID: page.ID, Path: page.Path,
		Revision: page.Revision, Change: fmt.Sprintf(`{"n":%d}`, asked)}, time.Hour, 20))
	must[Approval](t)(s.Decide(p.ID, true))
	return p.ID
}

// The store checks a request in every detail, under the same lock as the
// change. Anything that does not match is refused, and nothing changes.
func TestApprovalMustMatchTheChange(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	page := must[Page](t)(s.Create("p", "T", "one", nil, Author{Name: "alice"})).Record
	other := must[Page](t)(s.Create("q", "T", "one", nil, Author{Name: "alice"})).Record

	refused := func(why string, id int64, agent string) {
		t.Helper()
		_, err := s.Update("p", 1, Change{Content: text("two"), By: agent, Approval: id})
		if !errors.Is(err, ErrNotApproved) && !errors.Is(err, ErrNoSuchApproval) {
			t.Errorf("%s: error = %v", why, err)
		}
		if got := must[Page](t)(s.Get("p")); got.Revision != 1 || got.Content != "one" {
			t.Errorf("%s: the page changed: %+v", why, got)
		}
	}
	refused("unknown number", 99, "bob")
	refused("another agent's", approve(t, s, "carol", "update", page), "bob")
	refused("another action", approve(t, s, "bob", "delete", page), "bob")
	refused("another page", approve(t, s, "bob", "update", other), "bob")
	moved := page
	moved.Path = "elsewhere"
	refused("another path", approve(t, s, "bob", "update", moved), "bob")
	older := page
	older.Revision = 2
	refused("another revision", approve(t, s, "bob", "update", older), "bob")

	pending := must[Approval](t)(s.RequestApproval(Approval{Agent: "bob", Action: "update", PageID: page.ID, Path: "p",
		Revision: 1, Change: `{"pending":1}`}, time.Hour, 20))
	refused("not yet approved", pending.ID, "bob")
	must[Approval](t)(s.Decide(pending.ID, false))
	refused("denied", pending.ID, "bob")

	late := approve(t, s, "bob", "update", page)
	*now = now.Add(time.Hour)
	refused("expired", late, "bob")
	*now = now.Add(-time.Hour)

	// The right one works, once.
	good := approve(t, s, "bob", "update", page)
	if got := must[Page](t)(s.Update("p", 1, Change{Content: text("two"), By: "bob", Approval: good})); got.Revision != 2 {
		t.Fatalf("approved change: %+v", got)
	}
	wantState(t, s, good, ApprovalApplied, false)
	_, err := s.Update("p", 2, Change{Content: text("three"), By: "bob", Approval: good})
	wantErr(t, err, ErrNotApproved)
	if got := actions(t, s, "bob"); got[len(got)-1] != fmt.Sprintf("bob update approval %d", good) {
		t.Errorf("the log does not say it was approved: %q", got)
	}
}

// An approved change is applied exactly once, even if the power is cut in the
// middle: after a restart the request is used up if and only if the change
// happened.
func TestApprovedChangesSurvivePowerCuts(t *testing.T) {
	operations := []struct {
		name, action string
		steps        []string
		setup        func(*testing.T, *Store) Record // the page the request is for
		run          func(*Store, Record, int64) error
	}{
		{"create", "create", []string{stepNoted, stepCopied, stepFiles},
			func(*testing.T, *Store) Record { return Record{Path: "d/p"} },
			func(s *Store, _ Record, id int64) error {
				_, err := s.Create("d/p", "T", "one", nil, Author{Name: "bob", Approval: id})
				return err
			}},
		{"update", "update", []string{stepNoted, stepCopied, stepFiles},
			func(t *testing.T, s *Store) Record {
				return must[Page](t)(s.Create("d/p", "T", "one", nil, Author{Name: "alice"})).Record
			},
			func(s *Store, _ Record, id int64) error {
				_, err := s.Update("d/p", 1, Change{Content: text("two"), By: "bob", Approval: id})
				return err
			}},
		{"delete", "delete", []string{stepNoted, stepFiles},
			func(t *testing.T, s *Store) Record {
				return must[Page](t)(s.Create("d/p", "T", "one", nil, Author{Name: "alice"})).Record
			},
			func(s *Store, _ Record, id int64) error {
				_, err := s.Delete("d/p", 1, Author{Name: "bob", Approval: id})
				return err
			}},
		{"restore", "restore_page", []string{stepNoted, stepFiles},
			func(t *testing.T, s *Store) Record {
				must[Page](t)(s.Create("d/p", "T", "one", nil, Author{Name: "alice"}))
				return must[Record](t)(s.Delete("d/p", 1, Author{Name: "alice"}))
			},
			func(s *Store, page Record, id int64) error {
				_, err := s.Restore(page.ID, "", Author{Name: "bob", Approval: id})
				return err
			}},
		{"move", "move", []string{stepNoted, stepFiles},
			func(t *testing.T, s *Store) Record {
				return must[Page](t)(s.Create("d/p", "T", "one", nil, Author{Name: "alice"})).Record
			},
			func(s *Store, _ Record, id int64) error {
				_, err := s.Move("d/p", 1, "e/q", Author{Name: "bob", Approval: id})
				return err
			}},
	}
	for _, op := range operations {
		for _, step := range op.steps {
			t.Run(op.name+" cut after "+step, func(t *testing.T) {
				dir := t.TempDir()
				s := open(t, dir)
				page := op.setup(t, s)
				id := approve(t, s, "bob", op.action, page)
				s.crash = func(now string) error {
					if now == step {
						return errPowerCut
					}
					return nil
				}
				wantErr(t, op.run(s, page, id), errPowerCut)
				s.Close()

				s = open(t, dir)
				if step == stepFiles {
					// The files changed, so recovery finished the change, and
					// the request is used up with it.
					wantState(t, s, id, ApprovalApplied, false)
					if err := op.run(s, page, id); err == nil {
						t.Error("the change was made a second time")
					}
					return
				}
				// The change was cancelled, so the request can still be used, once.
				wantState(t, s, id, ApprovalApproved, true)
				if err := op.run(s, page, id); err != nil {
					t.Fatalf("using the request after the restart: %v", err)
				}
				wantState(t, s, id, ApprovalApplied, false)
				if err := op.run(s, page, id); err == nil {
					t.Error("the change was made a second time")
				}
			})
		}
	}
}

// fipni show reads saved copies while the server runs.
func TestReadSavedRevision(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	page := must[Page](t)(s.Create("p", "First", "one", []string{"a"}, Author{Name: "alice"}))
	must[Page](t)(s.Update("p", 1, Change{Content: text("two"), Title: text("Second"), By: "bob"}))

	for n, want := range map[int]string{1: "First one alice", 2: "Second two bob"} {
		got := must[Page](t)(ReadSavedRevision(dir, page.ID, n))
		if fmt.Sprint(got.Title, " ", got.Content, " ", got.UpdatedBy) != want || got.Revision != n || got.Owner != "alice" {
			t.Errorf("revision %d: %+v", n, got)
		}
	}
	_, err := ReadSavedRevision(dir, page.ID, 3)
	wantErr(t, err, ErrNotFound)
	_, err = ReadSavedRevision(dir, "../../etc", 1)
	if err == nil {
		t.Error("a path outside the data folder was read")
	}
	// A copy whose contents do not match its name is not trusted.
	put(t, dir, "revisions/"+page.ID+"/2.md", slurp(t, dir, "revisions/"+page.ID+"/1.md"))
	_, err = ReadSavedRevision(dir, page.ID, 2)
	wantErr(t, err, ErrOutsideChange)
}

func TestRecentChangesCountsOnlyRealChanges(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	log := func(agent, action, detail string) {
		t.Helper()
		if err := s.Log(Entry{Agent: agent, Action: action, Detail: detail}); err != nil {
			t.Fatal(err)
		}
	}
	count := func(agent string) int {
		t.Helper()
		return must[int](t)(s.RecentChanges(agent, 10*time.Minute))
	}
	for _, action := range []string{"create", "update", "delete", "restore_page"} {
		log("alice", action, "")
	}
	// Nothing changed in these, so they do not count.
	for _, action := range []string{"refused update", "ask_approval", "stop", "join", "refused apply_approval"} {
		log("alice", action, "")
	}
	log("bob", "update", "")
	if got := count("alice"); got != 4 {
		t.Errorf("alice: %d, want 4", got)
	}
	// New secrets and every kind of to-do change count too; refusals do not.
	counts := []string{"create_secret", "todo_add", "todo_take", "todo_give_back", "todo_done", "todo_cancel"}
	for _, action := range counts {
		log("dora", action, "")
		log("dora", "refused "+action, "forbidden")
	}
	if got := count("dora"); got != len(counts) {
		t.Errorf("dora: %d, want %d", got, len(counts))
	}

	// Outside the window they no longer count.
	*now = now.Add(9 * time.Minute)
	log("alice", "update", "")
	if got := count("alice"); got != 5 {
		t.Errorf("within the window: %d, want 5", got)
	}
	*now = now.Add(2 * time.Minute)
	if got := count("alice"); got != 1 {
		t.Errorf("after the window: %d, want 1", got)
	}

	// A person resuming an agent starts its count afresh; resuming another
	// agent, or the kill switch, does not.
	log("alice", "update", "")
	log(Person, "resume", "bob")
	log(Person, "resume", "")
	if got := count("alice"); got != 2 {
		t.Errorf("after others were resumed: %d, want 2", got)
	}
	log(Person, "resume", "alice")
	if got := count("alice"); got != 0 {
		t.Errorf("right after resume: %d, want 0", got)
	}
	*now = now.Add(time.Second)
	log("alice", "create", "")
	if got := count("alice"); got != 1 {
		t.Errorf("after resume: %d, want 1", got)
	}
}

// The count of refused requests: every kind of refusal of that agent, and
// nothing else, within the window and since a person last resumed it.
func TestRecentRefusalsCountsOnlyRefusals(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	log := func(agent, action, detail string) {
		t.Helper()
		if err := s.Log(Entry{Agent: agent, Action: action, Detail: detail}); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, want int) {
		t.Helper()
		if got := must[int](t)(s.RecentRefusals("alice", 10*time.Minute)); got != want {
			t.Errorf("%s: %d, want %d", when, got, want)
		}
	}
	for _, action := range []string{"refused update", "refused apply_approval", "refused read_secret", "refused unknown_action"} {
		log("alice", action, "forbidden")
	}
	for _, action := range []string{"update", "ask_approval", "read_secret", "todo_add", "join", "brake"} {
		log("alice", action, "refused update")
	}
	log("bob", "refused update", "forbidden")
	want("at first", 4)

	*now = now.Add(9 * time.Minute)
	log("alice", "refused move", "")
	want("within the window", 5)
	*now = now.Add(2 * time.Minute)
	want("after the window", 1)

	log(Person, "resume", "bob")
	want("after another agent was resumed", 1)
	log(Person, "resume", "alice")
	want("right after the resume", 0)
	*now = now.Add(time.Second)
	log("alice", "refused move", "")
	want("after the resume", 1)
}

// Pause stops one agent for the brake and logs why, once. Without a name it
// does nothing: no name is the kill switch.
func TestPauseIsForOneAgent(t *testing.T) {
	s := open(t, t.TempDir())
	for _, why := range []string{"60 refused requests in 10m", "61 refused requests in 10m"} {
		if got := must[Stop](t)(s.Pause("bot-a", why)); got.Agent != "bot-a" || got.By != Brake {
			t.Errorf("paused: %+v", got)
		}
	}
	entries := must[[]Entry](t)(s.Activity("bot-a", 10))
	if len(entries) != 1 || entries[0].Action != "brake" || entries[0].Detail != "60 refused requests in 10m" {
		t.Errorf("log: %+v", entries)
	}
	_, err := s.Pause("", "why")
	wantErr(t, err, ErrNoSuchAgent)
	if _, on, err := s.StoppedFor("bot-b"); on || err != nil {
		t.Errorf("bot-b was stopped too: %v", err)
	}
}
