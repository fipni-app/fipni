package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

func (s *Service) start(t *testing.T, who string) Session {
	t.Helper()
	got, err := s.StartSession(who, "en")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func todoTitles(l TodoList) string {
	var titles []string
	for _, v := range l.Todos {
		titles = append(titles, v.Title)
	}
	return fmt.Sprintf("%d:%s", l.Total, strings.Join(titles, ","))
}

func entryLines(entries []store.Entry) string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Agent+" "+e.Action)
	}
	return strings.Join(out, ",")
}

// The milestone, as two sessions see it: alice leaves work, bob's start shows
// it, he finishes it, and alice's next start shows what came of it.
func TestSessionStory(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	if _, err := UseRules(s.store.Access, "handoffs", ""); err != nil {
		t.Fatal(err)
	}
	first := s.start(t, "alice")
	if !first.LastSession.IsZero() || first.You != "alice" || !first.CanReadPages || len(first.Rules) != 1 ||
		first.Rules[0].Name != "handoffs" || strings.Join(first.Rights, ",") != strings.Join(AllRights, ",") {
		t.Errorf("alice's first start: %+v", first)
	}
	if want := s.store.Now().Add(-FirstSessionLookback); first.Since.After(want) || first.Since.Before(want.Add(-time.Minute)) {
		t.Errorf("the first start looks back from %v, want about %v", first.Since, want)
	}

	if _, err := s.Create("alice", NewPage{Path: "guides/backups", Title: "Backups", Content: "draft"}); err != nil {
		t.Fatal(err)
	}
	h, err := s.HandOff("alice", NewTodo{Title: "Write the restore section", For: "bob", Pages: []string{"guides/backups"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTodo("carol", NewTodo{Title: "Check the links"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HandOff("carol", NewTodo{Title: "For alice", For: "alice"}); err != nil {
		t.Fatal(err)
	}

	bob := s.start(t, "bob")
	if got := todoTitles(bob.Inbox); got != "1:Write the restore section" {
		t.Errorf("bob's inbox: %s", got)
	}
	if bob.Inbox.Todos[0].PageList[0].Path != "guides/backups" {
		t.Errorf("bob's inbox pages: %+v", bob.Inbox.Todos[0].PageList)
	}
	if got := todoTitles(bob.ForAnyone); got != "1:Check the links" {
		t.Errorf("for anyone: %s", got)
	}
	if got := entryLines(bob.Changes); got != "carol todo_add,carol todo_add,alice todo_add,alice create" {
		t.Errorf("bob sees changes: %s", got)
	}

	// bob takes it: it stays in his inbox, and leaves "for anyone" alone.
	if _, err := s.UpdateTodo("bob", h.ID, TodoTake, ""); err != nil {
		t.Fatal(err)
	}
	other, _ := s.AddTodo("alice", NewTodo{Title: "Anyone's"})
	if _, err := s.UpdateTodo("bob", other.ID, TodoTake, ""); err != nil {
		t.Fatal(err)
	}
	bob = s.start(t, "bob")
	if got := todoTitles(bob.Inbox); got != "2:Anyone's,Write the restore section" {
		t.Errorf("bob's inbox with what he took: %s", got)
	}
	if got := todoTitles(bob.ForAnyone); got != "1:Check the links" {
		t.Errorf("a taken one is still offered to anyone: %s", got)
	}
	// What changed since his last start: only alice's new to-do; his own
	// changes are not news to him.
	if got := entryLines(bob.Changes); got != "alice todo_add" {
		t.Errorf("bob's changes since last time: %s", got)
	}
	if _, err := s.UpdateTodo("bob", h.ID, TodoDone, "Added, revision 2."); err != nil {
		t.Fatal(err)
	}

	// What alice changed herself is not news to her.
	if _, err := s.AddTodo("alice", NewTodo{Title: "Mine only"}); err != nil {
		t.Fatal(err)
	}
	alice := s.start(t, "alice")
	if alice.LastSession.IsZero() || !alice.Since.Equal(alice.LastSession) {
		t.Errorf("alice's last session: %v, since %v", alice.LastSession, alice.Since)
	}
	// Newest first, like every list: "Anyone's" was made after the handoff.
	if got := todoTitles(alice.News); got != "2:Anyone's,Write the restore section" {
		t.Errorf("alice's news: %s", got)
	}
	if done := alice.News.Todos[1]; done.State != store.TodoDone || done.Reply != "Added, revision 2." {
		t.Errorf("what came of it: %+v", done)
	}
	if got := todoTitles(alice.Inbox); got != "1:For alice" {
		t.Errorf("alice's inbox: %s", got)
	}
	// A done one leaves bob's inbox.
	if got := todoTitles(s.start(t, "bob").Inbox); got != "1:Anyone's" {
		t.Errorf("bob's inbox after done: %s", got)
	}
	// Starting again at once: nothing is news any more.
	if again := s.start(t, "alice"); again.News.Total != 0 || again.ChangesTotal != 0 {
		t.Errorf("nothing new, yet: %s %s", todoTitles(again.News), entryLines(again.Changes))
	}
}

// Each list holds at most SessionListMax, and says how many there are.
func TestSessionListsAreCut(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeWindow = "off" })
	s.joinAll(t, "alice", "bob")
	for i := range SessionListMax + 5 {
		if _, err := s.HandOff("alice", NewTodo{Title: fmt.Sprint("t", i), For: "bob"}); err != nil {
			t.Fatal(err)
		}
	}
	bob := s.start(t, "bob")
	if len(bob.Inbox.Todos) != SessionListMax || bob.Inbox.Total != SessionListMax+5 || bob.Inbox.Todos[0].Title != fmt.Sprint("t", SessionListMax+4) {
		t.Errorf("inbox: %d of %d, first %q", len(bob.Inbox.Todos), bob.Inbox.Total, bob.Inbox.Todos[0].Title)
	}
	if len(bob.Changes) != SessionListMax || bob.ChangesTotal != SessionListMax+5 {
		t.Errorf("changes: %d of %d", len(bob.Changes), bob.ChangesTotal)
	}
}

// A long note or reply comes cut in each of the three lists, and says so; the
// to-do itself, read or changed, stays whole. Rule packs are never cut.
func TestSessionTodoTextIsShort(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	line := func(v SessionTodo) string {
		return fmt.Sprintf("%s note %d, reply %d, cut %v", v.Title, utf8.RuneCountInString(v.Note), utf8.RuneCountInString(v.Reply), v.Cut)
	}
	check := func(name string, l TodoList, want ...string) {
		t.Helper()
		got := []string{}
		for _, v := range l.Todos {
			got = append(got, line(v))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	// 60 words of 4 letters and a space are 300 characters, the last a space.
	long, fits := strings.Repeat("éééé ", 100), letters(TodoTextMax)
	rules := strings.Repeat("Be kind. ", 200)
	if _, err := SetRulePack(s.store.Access, "mine", rules); err != nil {
		t.Fatal(err)
	}
	if _, err := UseRules(s.store.Access, "mine", ""); err != nil {
		t.Fatal(err)
	}
	add := func(title, who, note string) int64 {
		t.Helper()
		v, err := s.AddTodo("alice", NewTodo{Title: title, For: who, Note: note})
		if err != nil || v.Note != note {
			t.Fatalf("adding gives back another note: %v", err)
		}
		return v.ID
	}
	inbox := add("inbox", "bob", long)
	add("fits", "bob", fits)
	add("anyone", "", long)

	bob := s.start(t, "bob")
	check("inbox", bob.Inbox, "fits note 300, reply 0, cut false", "inbox note 299, reply 0, cut true")
	check("for anyone", bob.ForAnyone, "anyone note 299, reply 0, cut true")
	if len(bob.Rules) != 1 || strings.TrimSpace(bob.Rules[0].Text) != strings.TrimSpace(rules) {
		t.Errorf("the rules were cut: %+v", bob.Rules)
	}

	// The reply is cut by itself, and either of the two is enough to say so.
	both := s.mustUpdateTodo(t, "bob", inbox, TodoDone, long)
	if both.Note != long || both.Reply != long {
		t.Error("the answer to a change is cut")
	}
	s.mustUpdateTodo(t, "bob", add("reply", "bob", "short"), TodoDone, long)
	s.mustUpdateTodo(t, "bob", add("neither", "bob", "short"), TodoDone, fits)
	check("news", s.start(t, "alice").News, "neither note 5, reply 300, cut false", "reply note 5, reply 299, cut true",
		"inbox note 299, reply 299, cut true")
	if v, err := s.Todo("alice", inbox); err != nil || v.Note != long || v.Reply != long {
		t.Errorf("read by itself it is not whole: %v", err)
	}
}

// A key without pages-read still gets its rules and its requests, but not
// the to-do list or the log, which it may not read.
func TestSessionWithoutPageRights(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.joinWith(t, "names", RightSecretNames)
	if _, err := UseRules(s.store.Access, "careful", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HandOff("alice", NewTodo{Title: "x", For: "names"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("alice", NewPage{Path: "d", Title: "T", Tags: []string{TagDecision, TagMistake}}); err != nil {
		t.Fatal(err)
	}
	got := s.start(t, "names")
	if got.CanReadPages || got.Inbox.Total != 0 || got.Inbox.Todos != nil || got.ChangesTotal != 0 || len(got.Rules) != 1 ||
		got.Decisions.Pages != nil || got.Mistakes.Total != 0 {
		t.Errorf("names: %+v", got)
	}
	for _, who := range []string{"", "nokey", store.Person} {
		_, err := s.StartSession(who, "en")
		want(t, err, ErrForbidden)
	}
	if _, err := s.store.Revoke("alice"); err != nil {
		t.Fatal(err)
	}
	_, err := s.StartSession("alice", "en")
	want(t, err, ErrForbidden)
}

// An agent sees its own approval requests that are still open, never others'.
func TestSessionShowsWaitingRequests(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Update("bob", "p", 1, store.Change{Content: str("y")})
	asked := waiting(t, err)
	bob := s.start(t, "bob")
	if len(bob.Approvals) != 1 || bob.Approvals[0].ID != asked.ID || bob.Approvals[0].Change != "" {
		t.Errorf("bob's requests: %+v", bob.Approvals)
	}
	if alice := s.start(t, "alice"); len(alice.Approvals) != 0 {
		t.Errorf("alice sees bob's request: %+v", alice.Approvals)
	}
	s.decide(t, asked.ID, false)
	if bob := s.start(t, "bob"); len(bob.Approvals) != 0 {
		t.Errorf("a denied request is still shown: %+v", bob.Approvals)
	}
}

// Starting a session counts toward nothing and changes nothing but its own
// time: it is not logged and the brake does not count it.
func TestStartingASessionChangesNothingElse(t *testing.T) {
	s := newService(t, brakeAt(1))
	s.joinAll(t, "alice")
	before, _ := s.store.Activity("", 100)
	for range 5 {
		s.start(t, "alice")
	}
	after, _ := s.store.Activity("", 100)
	if len(after) != len(before) {
		t.Errorf("starting was logged: %d lines, then %d", len(before), len(after))
	}
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "T"}); err != nil {
		t.Errorf("the brake counted session starts: %v", err)
	}
	agents, _ := s.store.Agents()
	if agents[0].LastSession.IsZero() {
		t.Error("the start was not recorded")
	}
}

func titles(l PageList) []string {
	out := []string{}
	for _, r := range l.Pages {
		out = append(out, r.Path)
	}
	return out
}

// Decisions and mistakes made or changed since an agent's last start reach it,
// by tag, whoever wrote them.
func TestSessionShowsDecisionsAndMistakes(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	page := func(who, path string, tags ...string) {
		t.Helper()
		if _, err := s.Create(who, NewPage{Path: path, Title: "T", Tags: tags}); err != nil {
			t.Fatal(err)
		}
	}
	page("alice", "decisions/old", TagDecision)
	first := s.start(t, "bob")
	if !slices.Equal(titles(first.Decisions), []string{"decisions/old"}) || first.Decisions.Total != 1 {
		t.Errorf("first start: %v", titles(first.Decisions))
	}
	if again := s.start(t, "bob"); len(again.Decisions.Pages) != 0 || again.Decisions.Total != 0 || again.Decisions.Pages == nil {
		t.Errorf("nothing new: %#v", again.Decisions)
	}

	page("alice", "decisions/port", TagDecision, "network")
	page("bob", "decisions/mine", "Decision")
	page("alice", "mistakes/undo-order", TagMistake)
	page("alice", "other", "decision-log", "decisions")
	page("alice", "binned", TagMistake)
	if _, err := s.Delete("alice", "binned", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("alice", "decisions/old", 1, store.Change{Content: str("revisited")}); err != nil {
		t.Fatal(err)
	}
	got := s.start(t, "bob")
	if want := []string{"decisions/old", "decisions/mine", "decisions/port"}; !slices.Equal(titles(got.Decisions), want) || got.Decisions.Total != 3 {
		t.Errorf("decisions: %v", titles(got.Decisions))
	}
	if want := []string{"mistakes/undo-order"}; !slices.Equal(titles(got.Mistakes), want) || got.Mistakes.Total != 1 {
		t.Errorf("mistakes: %v", titles(got.Mistakes))
	}
	if got.Decisions.Pages[0].UpdatedBy != "alice" || got.Decisions.Pages[0].Revision != 2 {
		t.Errorf("record: %+v", got.Decisions.Pages[0])
	}
}

func TestSessionDecisionsAreCut(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeWindow = "off" })
	s.joinAll(t, "alice", "bob")
	for i := range SessionListMax + 3 {
		if _, err := s.Create("alice", NewPage{Path: fmt.Sprintf("d/%02d", i), Title: "T", Tags: []string{TagDecision}}); err != nil {
			t.Fatal(err)
		}
	}
	got := s.start(t, "bob")
	if len(got.Decisions.Pages) != SessionListMax || got.Decisions.Total != SessionListMax+3 ||
		got.Decisions.Pages[0].Path != fmt.Sprintf("d/%02d", SessionListMax+2) {
		t.Errorf("%d of %d, first %v", len(got.Decisions.Pages), got.Decisions.Total, titles(got.Decisions)[:1])
	}
}

// Both times in the summary are in UTC, as every other time Fipni gives: on a
// first start "since" was on the computer's own clock (found by a test agent,
// 2026-12-02).
func TestSessionTimesAreUTC(t *testing.T) {
	s := newService(t)
	s.mustJoin(t, "alice")
	for _, start := range []string{"first", "second"} {
		got, err := s.StartSession("alice", "en")
		if err != nil {
			t.Fatal(err)
		}
		if got.Since.Location() != time.UTC || (!got.LastSession.IsZero() && got.LastSession.Location() != time.UTC) {
			t.Errorf("%s start: since %v, last session %v", start, got.Since, got.LastSession)
		}
	}
}
