package core

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

func TestKillSwitchStopsEveryAgentAndEveryJoin(t *testing.T) {
	s := newService(t)
	alice, bob := s.mustJoin(t, "alice"), s.mustJoin(t, "bob")
	if _, _, err := s.store.Stop("", store.Person); err != nil {
		t.Fatal(err)
	}
	for name, key := range map[string]string{"alice": alice, "bob": bob} {
		who, err := s.Authenticate(key)
		want(t, err, ErrStopped)
		if who != "" || ErrorCode(err) != "stopped" {
			t.Errorf("%s: let in as %q, code %q", name, who, ErrorCode(err))
		}
	}
	code, _, err := Invite(s.store.Access, store.Person, "carol", time.Hour, false, AllRights)
	if err != nil {
		t.Fatal(err) // a person can still invite
	}
	_, _, err = s.Join(code)
	want(t, err, ErrStopped)

	// A wrong key is still just a wrong key: being stopped tells it nothing.
	_, err = s.Authenticate("not a key")
	want(t, err, store.ErrNoSuchAgent)

	if err := s.store.Resume(""); err != nil {
		t.Fatal(err)
	}
	if who, err := s.Authenticate(alice); err != nil || who != "alice" {
		t.Errorf("after resume: %q %v", who, err)
	}
	if agent, _, err := s.Join(code); err != nil || agent != "carol" {
		t.Errorf("join after resume: %q %v", agent, err)
	}
}

func TestAgentPullsTheKillSwitch(t *testing.T) {
	s := newService(t)
	alice, bob := s.mustJoin(t, "alice"), s.mustJoin(t, "bob")
	stop, err := s.Stop("alice")
	if err != nil || stop.By != "alice" || stop.Agent != "" {
		t.Fatalf("stop: %+v %v", stop, err)
	}
	for _, key := range []string{alice, bob} {
		_, err := s.Authenticate(key)
		want(t, err, ErrStopped)
		if !strings.Contains(err.Error(), "by alice") {
			t.Errorf("does not say who: %v", err)
		}
	}
	entries, _ := s.store.Activity("alice", 1)
	if entries[0].Action != "stop" {
		t.Errorf("log: %+v", entries[0])
	}
}

func TestAgentsMayBeForbiddenToStop(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.AgentsMayStop = false })
	alice := s.mustJoin(t, "alice")
	_, err := s.Stop("alice")
	want(t, err, ErrForbidden)
	if !strings.Contains(err.Error(), "agents_may_stop") {
		t.Errorf("does not say which setting: %v", err)
	}
	if _, err := s.Authenticate(alice); err != nil {
		t.Errorf("Fipni was stopped anyway: %v", err)
	}
	entries, _ := s.store.Activity("alice", 1)
	if entries[0].Action != "refused stop" {
		t.Errorf("log: %+v", entries[0])
	}
	_, err = s.Stop("")
	want(t, err, ErrForbidden)
}

func TestPausedAgentIsStoppedAlone(t *testing.T) {
	s := newService(t)
	alice, bob := s.mustJoin(t, "alice"), s.mustJoin(t, "bob")
	if _, _, err := s.store.Stop("bob", store.Brake); err != nil {
		t.Fatal(err)
	}
	_, err := s.Authenticate(bob)
	want(t, err, ErrPaused)
	if ErrorCode(err) != "paused" || errors.Is(err, ErrStopped) {
		t.Errorf("code %q", ErrorCode(err))
	}
	if _, err := s.Authenticate(alice); err != nil {
		t.Errorf("alice was stopped too: %v", err)
	}
	code, _, _ := Invite(s.store.Access, store.Person, "carol", time.Hour, false, AllRights)
	if _, _, err := s.Join(code); err != nil {
		t.Errorf("a paused agent stopped a join: %v", err)
	}
}

func brakeAt(n int) func(*config.Config) {
	return func(c *config.Config) { c.BrakeChanges, c.BrakeWindow = n, "10m" }
}

func TestRunawayBrake(t *testing.T) {
	s := newService(t, brakeAt(3))
	alice, bob := s.mustJoin(t, "alice"), s.mustJoin(t, "bob")
	page := func(who, path string) error {
		_, err := s.Create(who, NewPage{Path: path, Title: "T"})
		return err
	}
	for i := range 3 {
		if err := page("alice", fmt.Sprint("a", i)); err != nil {
			t.Fatal(err)
		}
	}
	// The fourth change is refused, and alice is paused, alone.
	err := page("alice", "a3")
	want(t, err, ErrPaused)
	if _, err := s.read("a3"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the refused page was made: %v", err)
	}
	_, err = s.Authenticate(alice)
	want(t, err, ErrPaused)
	if who, err := s.Authenticate(bob); err != nil || who != "bob" {
		t.Errorf("bob was stopped too: %v", err)
	}
	if err := page("bob", "b0"); err != nil {
		t.Errorf("bob: %v", err)
	}
	entries, _ := s.store.Activity("alice", 2)
	if entries[0].Action != "refused create" || !strings.HasPrefix(entries[0].Detail, "paused: this agent is paused") ||
		entries[1].Action != "brake" || entries[1].Detail != "3 changes in 10m" {
		t.Errorf("log: %+v", entries)
	}

	// A person resumes alice: she starts afresh, and the brake still works.
	if err := s.store.Resume("alice"); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := page("alice", fmt.Sprint("again", i)); err != nil {
			t.Fatalf("after resume, change %d: %v", i+1, err)
		}
	}
	want(t, page("alice", "again3"), ErrPaused)
}

// Only changes that happened count as changes: refused tries (counted apart)
// and waiting requests do not, and an applied approval does.
func TestBrakeCountsOnlyRealChanges(t *testing.T) {
	s := newService(t, brakeAt(2))
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		_, err := s.Update("bob", "p", 7, store.Change{Content: str("stale")})
		want(t, err, store.ErrRevision)
		_, err = s.Update("bob", "p", 1, store.Change{Content: str(fmt.Sprint("ask ", i))})
		waiting(t, err)
	}
	s.decide(t, 1, true)
	if _, err := s.ApplyApproval("bob", 1); err != nil {
		t.Fatalf("bob was braked for changes that never happened: %v", err)
	}
	if _, err := s.Create("bob", NewPage{Path: "q", Title: "T"}); err != nil {
		t.Fatal(err)
	}
	// The applied approval and the new page are two changes: the next is refused.
	_, err := s.Create("bob", NewPage{Path: "r", Title: "T"})
	want(t, err, ErrPaused)
}

func TestBrakeOff(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeChanges, c.BrakeWindow = 1, "off" })
	s.joinAll(t, "alice")
	for i := range 20 {
		if _, err := s.Create("alice", NewPage{Path: fmt.Sprint("p", i), Title: "T"}); err != nil {
			t.Fatal(err)
		}
	}
}

// Every kind of change is braked, and a braked change does not happen.
func TestBrakeCoversEveryKindOfChange(t *testing.T) {
	s := newService(t, brakeAt(1))
	s.joinAll(t, "alice")
	// The pages are set up with the brake off, through the same data.
	off := config.Default()
	off.BrakeWindow = "off"
	free := New(s.store, off)
	if _, err := free.Create("alice", NewPage{Path: "p", Title: "T", Content: "kept"}); err != nil {
		t.Fatal(err)
	}
	binned, err := free.Create("alice", NewPage{Path: "binned", Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := free.Delete("alice", "binned", 1); err != nil {
		t.Fatal(err)
	}
	// afresh starts alice's count again, as a person resuming her does, then
	// makes the one change she is allowed: the next is one too many.
	afresh := func(path string) {
		t.Helper()
		if _, _, err := s.store.Stop("alice", store.Brake); err != nil {
			t.Fatal(err)
		}
		if err := s.store.Resume("alice"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond) // the next change comes after the resume
		if _, err := s.Create("alice", NewPage{Path: path, Title: "T"}); err != nil {
			t.Fatal(err)
		}
	}

	afresh("x")
	_, err = s.Restore("alice", binned.ID, "")
	want(t, err, ErrPaused)
	if trash, _ := s.store.Trash(); len(trash) != 1 {
		t.Errorf("the braked restore happened: %+v", trash)
	}

	afresh("y")
	_, err = s.Update("alice", "p", 1, store.Change{Content: str("changed")})
	want(t, err, ErrPaused)

	afresh("z")
	_, err = s.Delete("alice", "p", 1)
	want(t, err, ErrPaused)
	if got, err := s.read("p"); err != nil || got.Revision != 1 || got.Content != "kept" {
		t.Errorf("the braked changes happened: %+v %v", got.Page, err)
	}
}

// refuse sends one request that is always refused: a path that is not valid.
func refuse(t *testing.T, s *Service, who string) {
	t.Helper()
	if _, err := s.Create(who, NewPage{Path: "Bad Path", Title: "T"}); ErrorCode(err) != "invalid_path" {
		t.Fatalf("not refused for its path: %v", err)
	}
}

// Refused requests have a count of their own, with the brake's numbers: the
// 60th in 10 minutes pauses that agent, alone, and the log says which count it
// was. After a person resumes it, it starts afresh.
func TestManyRefusedRequestsPauseAnAgent(t *testing.T) {
	s := newService(t) // the settings a new install has: 60 in 10 minutes
	alice, bob := s.mustJoin(t, "alice"), s.mustJoin(t, "bob")
	for round := range 2 {
		for range 59 {
			refuse(t, s, "alice")
		}
		if _, err := s.Authenticate(alice); err != nil {
			t.Fatalf("round %d: paused after 59: %v", round, err)
		}
		refuse(t, s, "alice") // the 60th is still answered with its own reason
		_, err := s.Authenticate(alice)
		want(t, err, ErrPaused)
		entries, _ := s.store.Activity("alice", 2)
		if entries[0].Action != "brake" || entries[0].Detail != "60 refused requests in 10m" || entries[1].Action != "refused create" {
			t.Errorf("round %d: log: %+v", round, entries)
		}
		if _, err := s.Authenticate(bob); err != nil {
			t.Errorf("bob was stopped too: %v", err)
		}
		if err := s.store.Resume("alice"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond) // the next refusal comes after the resume
	}
}

// The two counts are apart: neither uses up the other's room, and one agent's
// refusals are not another's.
func TestRefusalsAndChangesAreCountedApart(t *testing.T) {
	s := newService(t, brakeAt(3))
	alice, bob := s.mustJoin(t, "alice"), s.mustJoin(t, "bob")
	for i := range 2 {
		refuse(t, s, "alice")
		refuse(t, s, "bob")
		if _, err := s.Create("alice", NewPage{Path: fmt.Sprint("a", i), Title: "T"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create("alice", NewPage{Path: "a2", Title: "T"}); err != nil {
		t.Errorf("the third change, after two refusals: %v", err)
	}
	for who, key := range map[string]string{"alice": alice, "bob": bob} {
		if _, err := s.Authenticate(key); err != nil {
			t.Errorf("%s was paused: %v", who, err)
		}
	}
}

// A request that waits for a person's approval is not a refusal, and neither
// is looking at how it stands. Applying it before the person decided is one
// (the maintainer's answer, 2026-12-14).
func TestWhatCountsAsRefused(t *testing.T) {
	s := newService(t, brakeAt(3))
	bob := s.mustJoin(t, "bob")
	s.joinAll(t, "alice")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		_, err := s.Update("bob", "p", 1, store.Change{Content: str(fmt.Sprint("ask ", i))})
		waiting(t, err)
		if _, err := s.Approval("bob", 1); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		_, err := s.ApplyApproval("bob", 1)
		want(t, err, store.ErrNotApproved)
	}
	if _, err := s.Authenticate(bob); err != nil {
		t.Fatalf("paused before the third refusal: %v", err)
	}
	_, err := s.ApplyApproval("bob", 1)
	want(t, err, store.ErrNotApproved)
	_, err = s.Authenticate(bob)
	want(t, err, ErrPaused)
}

// "off" turns both counts off.
func TestBrakeOffLetsRefusalsPass(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeChanges, c.BrakeWindow = 1, "off" })
	alice := s.mustJoin(t, "alice")
	for range 20 {
		refuse(t, s, "alice")
	}
	if _, err := s.Authenticate(alice); err != nil {
		t.Errorf("paused with the brake off: %v", err)
	}
}

// A refusal without an agent's name pauses nobody: in the list of switches no
// name means every agent.
func TestRefusalsWithoutANameStopNobody(t *testing.T) {
	s := newService(t, brakeAt(2))
	alice := s.mustJoin(t, "alice")
	for range 5 {
		if err := s.refused("", "update", "p", ErrForbidden); err != ErrForbidden {
			t.Fatalf("the refusal changed: %v", err)
		}
	}
	if _, err := s.Authenticate(alice); err != nil {
		t.Errorf("alice was stopped: %v", err)
	}
	if stop, on, err := s.store.StoppedFor(""); on || err != nil {
		t.Errorf("the kill switch was pulled: %+v %v", stop, err)
	}
}
