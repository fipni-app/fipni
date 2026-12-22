package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/store"
)

func (s *Service) todo(t *testing.T, id int64) TodoView {
	t.Helper()
	stored, err := s.store.Todo(id)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.todoView(stored)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (s *Service) mustUpdateTodo(t *testing.T, who string, id int64, action, note string) TodoView {
	t.Helper()
	v, err := s.UpdateTodo(who, id, action, note)
	if err != nil {
		t.Fatalf("%s %s %d: %v", who, action, id, err)
	}
	return v
}

// lastLog is the newest line of the activity log, as "agent action detail".
func (s *Service) lastLog(t *testing.T) string {
	t.Helper()
	entries, err := s.store.Activity("", 1)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	e := entries[0]
	return strings.Join(strings.Fields(fmt.Sprint(e.Agent, " ", e.Action, " ", e.Path, " ", e.Detail)), " ")
}

// The milestone's story: one agent leaves work, another picks it up and
// finishes it, and the first sees what came of it.
func TestHandoffStory(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	if _, err := s.Create("alice", NewPage{Path: "guides/backups", Title: "Backups", Content: "draft"}); err != nil {
		t.Fatal(err)
	}
	h, err := s.HandOff("alice", NewTodo{Title: "Write the restore section", For: "bob",
		Note: "The draft is in guides/backups; restore is missing.", Pages: []string{"guides/backups"}})
	if err != nil {
		t.Fatal(err)
	}
	if h.State != store.TodoOpen || h.CreatedBy != "alice" || h.For != "bob" ||
		len(h.PageList) != 1 || h.PageList[0].Path != "guides/backups" || h.PageList[0].InTrash {
		t.Errorf("handoff: %+v", h)
	}
	if got := s.lastLog(t); got != fmt.Sprintf("alice todo_add todo %d for bob", h.ID) {
		t.Errorf("log: %s", got)
	}

	// bob finds it in his inbox; carol may read it but not work on it.
	inbox, total, err := s.Todos("bob", store.TodoQuery{For: "bob", State: store.TodoOpen})
	if err != nil || total != 1 || inbox[0].ID != h.ID {
		t.Fatalf("bob's inbox: %v %d %v", inbox, total, err)
	}
	if _, err := s.Todo("carol", h.ID); err != nil {
		t.Errorf("carol cannot read it: %v", err)
	}
	for _, action := range []string{TodoTake, TodoDone} {
		_, err := s.UpdateTodo("carol", h.ID, action, "")
		want(t, err, ErrForbidden)
	}
	if got := s.lastLog(t); got != fmt.Sprintf("carol refused todo_done todo %d forbidden: not allowed: to-do %d is for bob", h.ID, h.ID) {
		t.Errorf("refusal log: %s", got)
	}

	// bob takes it. Nobody else may finish it, give it back or take it.
	taken := s.mustUpdateTodo(t, "bob", h.ID, TodoTake, "starting now")
	if taken.State != store.TodoTaken || taken.TakenBy != "bob" || taken.Reply != "starting now" {
		t.Errorf("taken: %+v", taken)
	}
	for _, who := range []string{"alice", "carol"} {
		for _, action := range []string{TodoTake, TodoDone, TodoGiveBack} {
			_, err := s.UpdateTodo(who, h.ID, action, "")
			want(t, err, ErrForbidden)
		}
	}
	_, err = s.UpdateTodo("bob", h.ID, TodoTake, "")
	want(t, err, ErrInvalid)

	// bob gives it back, takes it again, and finishes it.
	back := s.mustUpdateTodo(t, "bob", h.ID, TodoGiveBack, "blocked on a question")
	if back.State != store.TodoOpen || back.TakenBy != "" || back.Reply != "blocked on a question" {
		t.Errorf("given back: %+v", back)
	}
	s.mustUpdateTodo(t, "bob", h.ID, TodoTake, "")
	done := s.mustUpdateTodo(t, "bob", h.ID, TodoDone, "Restore section added, revision 2.")
	if done.State != store.TodoDone || done.TakenBy != "bob" || done.UpdatedBy != "bob" {
		t.Errorf("done: %+v", done)
	}

	// alice sees what came of it.
	mine, _, err := s.Todos("alice", store.TodoQuery{CreatedBy: "alice"})
	if err != nil || len(mine) != 1 || mine[0].State != store.TodoDone || mine[0].Reply != "Restore section added, revision 2." {
		t.Errorf("alice's view: %+v %v", mine, err)
	}
	// Nothing more can happen to a finished to-do, even by its maker.
	for _, who := range []string{"alice", "bob"} {
		for _, action := range TodoActions {
			_, err := s.UpdateTodo(who, h.ID, action, "")
			want(t, err, ErrInvalid)
		}
	}
}

// A to-do for anyone can be taken by the first agent to ask, and is then theirs.
func TestTodoForAnyone(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	todo, err := s.AddTodo("alice", NewTodo{Title: "Check the links"})
	if err != nil {
		t.Fatal(err)
	}
	s.mustUpdateTodo(t, "carol", todo.ID, TodoTake, "")
	_, err = s.UpdateTodo("bob", todo.ID, TodoTake, "")
	want(t, err, ErrForbidden)
	_, err = s.UpdateTodo("bob", todo.ID, TodoDone, "")
	want(t, err, ErrForbidden)

	// One that is open may be finished without taking it first.
	other, err := s.AddTodo("alice", NewTodo{Title: "Another"})
	if err != nil {
		t.Fatal(err)
	}
	if v := s.mustUpdateTodo(t, "bob", other.ID, TodoDone, "already fine"); v.TakenBy != "bob" || v.State != store.TodoDone {
		t.Errorf("done at once: %+v", v)
	}
	// An agent may leave a to-do for itself.
	if _, err := s.AddTodo("alice", NewTodo{Title: "Later", For: "alice"}); err != nil {
		t.Errorf("a to-do for yourself: %v", err)
	}
}

// As with pages: what an agent without a key was meant to do, or had taken,
// anyone may take.
func TestTodosOfAgentsWithoutAKey(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	forBob, _ := s.HandOff("alice", NewTodo{Title: "For bob", For: "bob"})
	takenByCarol, _ := s.AddTodo("alice", NewTodo{Title: "Taken by carol"})
	s.mustUpdateTodo(t, "carol", takenByCarol.ID, TodoTake, "")

	_, err := s.UpdateTodo("alice", forBob.ID, TodoTake, "")
	want(t, err, ErrForbidden)
	_, err = s.UpdateTodo("alice", takenByCarol.ID, TodoTake, "")
	want(t, err, ErrForbidden)

	for _, name := range []string{"bob", "carol"} {
		if _, err := s.store.Revoke(name); err != nil {
			t.Fatal(err)
		}
	}
	if v := s.mustUpdateTodo(t, "alice", forBob.ID, TodoTake, ""); v.TakenBy != "alice" {
		t.Errorf("after bob lost his key: %+v", v)
	}
	if v := s.mustUpdateTodo(t, "alice", takenByCarol.ID, TodoDone, ""); v.TakenBy != "alice" || v.State != store.TodoDone {
		t.Errorf("after carol lost her key: %+v", v)
	}
	// Nobody can hand work to an agent without a key.
	_, err = s.HandOff("alice", NewTodo{Title: "x", For: "bob"})
	want(t, err, ErrInvalid)
}

func TestOnlyTheMakerCancels(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	todo, _ := s.HandOff("alice", NewTodo{Title: "x", For: "bob"})
	_, err := s.UpdateTodo("bob", todo.ID, TodoCancel, "")
	want(t, err, ErrForbidden)
	s.mustUpdateTodo(t, "bob", todo.ID, TodoTake, "")
	_, err = s.UpdateTodo("bob", todo.ID, TodoCancel, "")
	want(t, err, ErrForbidden)

	// The maker may cancel it even while it is taken; who took it is kept.
	v := s.mustUpdateTodo(t, "alice", todo.ID, TodoCancel, "not needed after all")
	if v.State != store.TodoCancelled || v.TakenBy != "bob" || v.Reply != "not needed after all" {
		t.Errorf("cancelled: %+v", v)
	}
	if got := s.lastLog(t); got != fmt.Sprintf("alice todo_cancel todo %d for bob", todo.ID) {
		t.Errorf("log: %s", got)
	}
	_, err = s.UpdateTodo("bob", todo.ID, TodoDone, "")
	want(t, err, ErrInvalid)
}

func TestBadTodosAreRefused(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := s.Create("alice", NewPage{Path: "p", Title: "P"}); err != nil {
		t.Fatal(err)
	}
	tooMany := make([]string, MaxTodoPages+1)
	for i := range tooMany {
		tooMany[i] = "p"
	}
	for name, n := range map[string]NewTodo{
		"no title":        {},
		"blank title":     {Title: "  "},
		"two-line title":  {Title: "one\ntwo"},
		"long title":      {Title: strings.Repeat("x", 201)},
		"long note":       {Title: "x", Note: strings.Repeat("n", MaxTodoNoteBytes+1)},
		"bad note":        {Title: "x", Note: "a\x00b"},
		"unknown agent":   {Title: "x", For: "nobody"},
		"invalid path":    {Title: "x", Pages: []string{"../etc"}},
		"too many pages":  {Title: "x", Pages: tooMany},
		"not a page name": {Title: "x", Pages: []string{"Not/Valid"}},
	} {
		if _, err := s.AddTodo("alice", n); !errors.Is(err, ErrInvalid) && !errors.Is(err, store.ErrInvalidPath) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := s.AddTodo("alice", NewTodo{Title: "x", Pages: []string{"missing"}})
	want(t, err, store.ErrNotFound)
	if !strings.Contains(err.Error(), `"missing"`) {
		t.Errorf("does not say which page: %v", err)
	}
	_, err = s.HandOff("alice", NewTodo{Title: "x"})
	want(t, err, ErrInvalid)
	_, err = s.HandOff("alice", NewTodo{Title: "x", For: "alice"})
	want(t, err, ErrInvalid)
	if _, total, _ := s.Todos("alice", store.TodoQuery{}); total != 0 {
		t.Errorf("%d to-dos were saved", total)
	}

	todo, _ := s.AddTodo("alice", NewTodo{Title: "x", Pages: []string{"p", "p"}})
	if len(todo.Pages) != 1 {
		t.Errorf("a page named twice is kept twice: %v", todo.Pages)
	}
	for _, bad := range []struct{ action, note string }{
		{"finish", ""}, {"", ""}, {TodoDone, strings.Repeat("n", MaxTodoNoteBytes+1)}, {TodoDone, "\xff"},
	} {
		_, err := s.UpdateTodo("bob", todo.ID, bad.action, bad.note)
		want(t, err, ErrInvalid)
	}
	_, err = s.UpdateTodo("bob", todo.ID+100, TodoTake, "")
	want(t, err, store.ErrNoSuchTodo)
	if ErrorCode(err) != "not_found" {
		t.Errorf("code %q", ErrorCode(err))
	}
	_, _, err = s.Todos("alice", store.TodoQuery{State: "weird"})
	want(t, err, ErrInvalid)
}

// Pages are kept by their permanent ID: the path shown is always the current
// one, and a page in the trash says so.
func TestTodoPagesFollowThePage(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	p, err := s.Create("alice", NewPage{Path: "old/place", Title: "P"})
	if err != nil {
		t.Fatal(err)
	}
	todo, _ := s.AddTodo("alice", NewTodo{Title: "x", Pages: []string{"old/place"}})
	if _, err := s.Delete("alice", "old/place", 1); err != nil {
		t.Fatal(err)
	}
	if got := s.todo(t, todo.ID).PageList; len(got) != 1 || !got[0].InTrash || got[0].ID != p.ID {
		t.Errorf("in the trash: %+v", got)
	}
	if _, err := s.Restore("alice", p.ID, "new/place"); err != nil {
		t.Fatal(err)
	}
	if got := s.todo(t, todo.ID).PageList; len(got) != 1 || got[0].InTrash || got[0].Path != "new/place" {
		t.Errorf("after moving back: %+v", got)
	}
}

// A handoff is exactly where an agent might paste a token, so to-do text is
// scanned as page text is. The refusal says where, never what.
func TestSecretsInTodosAreRefused(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	value := fake("gh", "p_", strings.Repeat("T7", 18))
	for name, n := range map[string]NewTodo{
		"title": {Title: "Use " + value},
		"note":  {Title: "Deploy", Note: "The key is\n" + value},
	} {
		_, err := s.HandOff("alice", NewTodo{Title: n.Title, Note: n.Note, For: "bob"})
		want(t, err, ErrSecretLike)
		if strings.Contains(err.Error(), value) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
		// It is a to-do, not a page: the refusal once said "the page text"
		// (found by using it at M7 step 7).
		if strings.Contains(err.Error(), "page") {
			t.Errorf("%s: a to-do refusal speaks of a page: %v", name, err)
		}
		// A refused addition is logged, like any refusal, with its code and
		// why, which names the field and line, never the value.
		if got := s.lastLog(t); !strings.HasPrefix(got, "alice refused todo_add secret_like: ") || !strings.Contains(got, "in the "+name+", line") {
			t.Errorf("%s: log: %s", name, got)
		}
	}
	todo, _ := s.HandOff("alice", NewTodo{Title: "Deploy", Note: "The key is <in Fipni secrets: DEPLOY_TOKEN>", For: "bob"})
	for _, action := range []string{TodoTake, TodoDone, TodoGiveBack} {
		_, err := s.UpdateTodo("bob", todo.ID, action, "here: "+value)
		want(t, err, ErrSecretLike)
	}
	if v := s.todo(t, todo.ID); v.State != store.TodoOpen || v.Reply != "" {
		t.Errorf("changed anyway: %+v", v)
	}
	entries, _ := s.store.Activity("", 100)
	for _, e := range entries {
		if strings.Contains(fmt.Sprint(e), value) {
			t.Errorf("the value is in the log: %+v", e)
		}
	}
	if got := s.lastLog(t); !strings.HasPrefix(got, fmt.Sprintf("bob refused todo_give_back todo %d secret_like: ", todo.ID)) {
		t.Errorf("log: %s", got)
	}
}

// Reading the list needs pages-read; changing it needs pages-write.
func TestTodoRights(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.joinWith(t, "reader", RightPagesRead)
	s.joinWith(t, "names", RightSecretNames)
	todo, _ := s.AddTodo("alice", NewTodo{Title: "x"})

	if _, _, err := s.Todos("reader", store.TodoQuery{}); err != nil {
		t.Errorf("reader cannot list: %v", err)
	}
	if _, err := s.Todo("reader", todo.ID); err != nil {
		t.Errorf("reader cannot read: %v", err)
	}
	_, err := s.AddTodo("reader", NewTodo{Title: "y"})
	want(t, err, ErrNoRight)
	_, err = s.HandOff("reader", NewTodo{Title: "y", For: "alice"})
	want(t, err, ErrNoRight)
	for _, action := range TodoActions {
		_, err := s.UpdateTodo("reader", todo.ID, action, "")
		want(t, err, ErrNoRight)
	}
	_, _, err = s.Todos("names", store.TodoQuery{})
	want(t, err, ErrNoRight)
	_, err = s.Todo("names", todo.ID)
	want(t, err, ErrNoRight)

	// A caller that was never identified, or has no key, gets nothing.
	for _, who := range []string{"", "nokey"} {
		_, _, err := s.Todos(who, store.TodoQuery{})
		want(t, err, ErrForbidden)
		_, err = s.AddTodo(who, NewTodo{Title: "y"})
		want(t, err, ErrForbidden)
	}
}

// Adding to-dos and every kind of change to one count toward the runaway
// brake, so a loop cannot flood the list.
func TestBrakeCountsTodoChanges(t *testing.T) {
	for _, action := range append([]string{"add"}, TodoActions...) {
		t.Run(action, func(t *testing.T) {
			s := newService(t, brakeAt(100))
			s.joinAll(t, "alice", "bob")
			todo, err := s.AddTodo("alice", NewTodo{Title: "x"})
			if err != nil {
				t.Fatal(err)
			}
			if action == TodoGiveBack {
				s.mustUpdateTodo(t, "alice", todo.ID, TodoTake, "")
			}
			// Now set the limit to what alice has done so far: her next change
			// is refused.
			n, _ := s.store.RecentChanges("alice", 10*60e9)
			settings := s.Settings()
			settings.BrakeChanges = n
			s.UseSettings(settings)
			if action == "add" {
				_, err = s.AddTodo("alice", NewTodo{Title: "y"})
			} else {
				_, err = s.UpdateTodo("alice", todo.ID, action, "")
			}
			want(t, err, ErrPaused)
			if action != "add" {
				if v := s.todo(t, todo.ID); v.Version != todo.Version+map[bool]int{true: 1, false: 0}[action == TodoGiveBack] {
					t.Errorf("changed anyway: %+v", v)
				}
			} else if _, total, _ := s.Todos("bob", store.TodoQuery{}); total != 1 {
				t.Errorf("added anyway: %d to-dos", total)
			}
		})
	}
}

// One agent can have at most MaxOpenTodos unfinished to-dos.
func TestOpenTodoLimitInCore(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeWindow = "off" })
	s.joinAll(t, "alice", "bob")
	var first TodoView
	for i := range MaxOpenTodos {
		v, err := s.AddTodo("alice", NewTodo{Title: fmt.Sprint("t", i)})
		if err != nil {
			t.Fatal(i, err)
		}
		if i == 0 {
			first = v
		}
	}
	_, err := s.AddTodo("alice", NewTodo{Title: "one more"})
	want(t, err, store.ErrTooManyTodos)
	if ErrorCode(err) != "too_many_todos" {
		t.Errorf("code %q", ErrorCode(err))
	}
	if _, err := s.AddTodo("bob", NewTodo{Title: "bob's"}); err != nil {
		t.Errorf("bob was limited by alice's to-dos: %v", err)
	}
	s.mustUpdateTodo(t, "bob", first.ID, TodoDone, "")
	if _, err := s.AddTodo("alice", NewTodo{Title: "one more"}); err != nil {
		t.Errorf("after one was done: %v", err)
	}
}

// Every agent sees every to-do, as it sees every page.
func TestEveryAgentSeesEveryTodo(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob", "carol")
	s.HandOff("alice", NewTodo{Title: "a", For: "bob"})
	s.AddTodo("bob", NewTodo{Title: "b"})
	for _, who := range []string{"alice", "bob", "carol"} {
		list, total, err := s.Todos(who, store.TodoQuery{})
		if err != nil || total != 2 || len(list) != 2 {
			t.Errorf("%s sees %d: %v", who, total, err)
		}
	}
	list, _, _ := s.Todos("carol", store.TodoQuery{For: "bob"})
	if len(list) != 1 || !slices.Equal([]string{list[0].Title}, []string{"a"}) {
		t.Errorf("for bob: %+v", list)
	}
}

// Each to-do refusal reaches agents with its own code, never as "internal".
func TestTodoErrorCodes(t *testing.T) {
	for err, code := range map[error]string{
		store.ErrNoSuchTodo:   "not_found",
		store.ErrTodoChanged:  "todo_changed",
		store.ErrTooManyTodos: "too_many_todos",
	} {
		if got := ErrorCode(fmt.Errorf("wrapped: %w", err)); got != code {
			t.Errorf("%v: code %q, want %q", err, got, code)
		}
	}
}

// Lists give 50 unless asked for more, and at most 200.
func TestTodoListLimits(t *testing.T) {
	s := newService(t, func(c *config.Config) { c.BrakeWindow = "off" })
	s.joinAll(t, "alice")
	for i := range DefaultTodoList + 5 {
		if _, err := s.AddTodo("alice", NewTodo{Title: fmt.Sprint("t", i)}); err != nil {
			t.Fatal(err)
		}
	}
	for limit, wantLen := range map[int]int{0: DefaultTodoList, 3: 3, MaxTodoList: DefaultTodoList + 5} {
		list, total, err := s.Todos("alice", store.TodoQuery{Limit: limit})
		if err != nil || len(list) != wantLen || total != DefaultTodoList+5 {
			t.Errorf("limit %d: %d of %d, %v", limit, len(list), total, err)
		}
	}
	for _, bad := range []int{-1, MaxTodoList + 1} {
		_, _, err := s.Todos("alice", store.TodoQuery{Limit: bad})
		want(t, err, ErrInvalid)
	}
}

// A refusal is logged with why, not only its code (a test agent
// saw "invalid" alone for a handoff without "for"). A reason that looks like
// it holds a secret keeps only the code, since agents read the log too; a
// long one is cut.
func TestRefusalsAreLoggedWithWhy(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	_, err := s.HandOff("alice", NewTodo{Title: "Deploy"})
	want(t, err, ErrInvalid)
	if got := s.lastLog(t); got != "alice refused todo_add invalid: invalid request: a handoff needs the agent it is for" {
		t.Errorf("log: %s", got)
	}

	value := fake("gh", "p_", strings.Repeat("T7", 18))
	if got := refusalDetail("invalid", fmt.Errorf("%w: no agent called %q", ErrInvalid, value)); got != "invalid" {
		t.Errorf("a reason holding a secret-like value: %q", got)
	}
	long := refusalDetail("invalid", errors.New(strings.Repeat("é", 400)))
	if want := "invalid: " + strings.Repeat("é", 300) + "…"; long != want {
		t.Errorf("a long reason: %d characters", len([]rune(long)))
	}
}

// A change to a to-do is one of four actions. Anything else is refused, and
// the activity log records the refusal under Fipni's own word: the text that
// was sent as the action is never the log's action, whatever it holds and
// however long it is, and whatever the key may do.
func TestRefusedTodoActionIsLoggedUnderFipnisOwnWord(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.joinWith(t, "reader", RightPagesRead)
	todo, err := s.AddTodo("alice", NewTodo{Title: "Water the plants"})
	if err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"alice", "reader"} {
		for name, sent := range map[string]string{
			"another word":  "finish",
			"no word":       "",
			"two lines":     "take\r\n2026-12-10 09:00  person       approve",
			"a screen code": "take\x1b[2J",
			"a long one":    strings.Repeat("a", 1<<20),
		} {
			_, err := s.UpdateTodo(who, todo.ID, sent, "")
			if err == nil {
				t.Fatalf("%s, %s: accepted", who, name)
			}
			if len(err.Error()) > 500 {
				t.Errorf("%s, %s: the refusal is %d bytes long", who, name, len(err.Error()))
			}
			entries, logErr := s.store.Activity("", 1)
			if logErr != nil || len(entries) != 1 {
				t.Fatal(entries, logErr)
			}
			e := entries[0]
			if e.Agent != who || e.Action != "refused todo_update" || e.Path != fmt.Sprintf("todo %d", todo.ID) {
				t.Errorf("%s, %s: logged as %q %q %q", who, name, e.Agent, e.Action, e.Path)
			}
			if size := len(e.Action) + len(e.Path) + len(e.Detail); size > 1000 {
				t.Errorf("%s, %s: the log's line is %d bytes", who, name, size)
			}
		}
	}
	// One of the four keeps its own word when it is refused.
	_, err = s.UpdateTodo("reader", todo.ID, TodoTake, "")
	want(t, err, ErrNoRight)
	if got := s.lastLog(t); !strings.HasPrefix(got, fmt.Sprintf("reader refused todo_take todo %d no_right: ", todo.ID)) {
		t.Errorf("log: %s", got)
	}
}

// The one function that logs a refusal writes only Fipni's own action words:
// small letters and "_", at most 40. Handed anything else, it logs
// "unknown_action" in its place.
func TestRefusalsAreLoggedOnlyUnderPlainWords(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	refusal := invalid("err_base_revision")
	for sent, want := range map[string]string{
		"update":                "refused update",
		"todo_give_back":        "refused todo_give_back",
		ActionProposeRules:      "refused " + ActionProposeRules,
		"":                      "refused unknown_action",
		"Update":                "refused unknown_action",
		"todo take":             "refused unknown_action",
		"todo_take\n":           "refused unknown_action",
		"todo_\x1b[2J":          "refused unknown_action",
		"todo_é":                "refused unknown_action",
		strings.Repeat("a", 40): "refused " + strings.Repeat("a", 40),
		strings.Repeat("a", 41): "refused unknown_action",
	} {
		if err := s.refused("alice", sent, "notes/x", refusal); err != refusal {
			t.Errorf("%q: the error came back as %v", sent, err)
		}
		entries, err := s.store.Activity("", 1)
		if err != nil || len(entries) != 1 || entries[0].Action != want {
			t.Errorf("%q: logged as %q, want %q (%v)", sent, entries[0].Action, want, err)
		}
	}
}
