package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func addTodo(t *testing.T, s *Store, by, title, forAgent string, max int) (Todo, error) {
	t.Helper()
	return s.AddTodo(Todo{Title: title, Note: "note for " + title, For: forAgent, CreatedBy: by, Pages: []string{"p1", "p2"}}, max)
}

func TestTodoIsSavedAndLogged(t *testing.T) {
	s := open(t, t.TempDir())
	clock(s)
	got := must[Todo](t)(addTodo(t, s, "alice", "Write the restore section", "bob", 10))
	if got.ID == 0 || got.State != TodoOpen || got.CreatedBy != "alice" || got.For != "bob" || got.TakenBy != "" ||
		got.Note != "note for Write the restore section" || !slices.Equal(got.Pages, []string{"p1", "p2"}) ||
		got.Version != 1 || got.UpdatedBy != "alice" || got.Created.IsZero() {
		t.Errorf("saved: %+v", got)
	}
	if again := must[Todo](t)(s.Todo(got.ID)); fmt.Sprint(again) != fmt.Sprint(got) {
		t.Errorf("read back: %+v", again)
	}
	_, err := s.Todo(got.ID + 1)
	wantErr(t, err, ErrNoSuchTodo)
	if log := actions(t, s, ""); !slices.Equal(log, []string{fmt.Sprintf("alice todo_add todo %d for bob", got.ID)}) {
		t.Errorf("log: %v", log)
	}
	// A to-do with no pages reads back as an empty list, not as nothing.
	none := must[Todo](t)(s.AddTodo(Todo{Title: "x", CreatedBy: "alice"}, 10))
	if none.Pages == nil || len(none.Pages) != 0 {
		t.Errorf("no pages: %#v", none.Pages)
	}
}

// The limit counts only the creator's unfinished to-dos.
func TestOpenTodoLimit(t *testing.T) {
	s := open(t, t.TempDir())
	first := must[Todo](t)(addTodo(t, s, "alice", "one", "", 2))
	second := must[Todo](t)(addTodo(t, s, "alice", "two", "", 2))
	must[Todo](t)(addTodo(t, s, "bob", "bob's", "", 2))
	_, err := addTodo(t, s, "alice", "three", "", 2)
	wantErr(t, err, ErrTooManyTodos)

	// Taken still counts; done and cancelled do not.
	must[Todo](t)(s.ChangeTodo(TodoChange{ID: first.ID, Version: 1, State: TodoTaken, TakenBy: "bob", By: "bob", Action: "todo_take"}))
	_, err = addTodo(t, s, "alice", "three", "", 2)
	wantErr(t, err, ErrTooManyTodos)
	must[Todo](t)(s.ChangeTodo(TodoChange{ID: first.ID, Version: 2, State: TodoDone, TakenBy: "bob", By: "bob", Action: "todo_done"}))
	must[Todo](t)(addTodo(t, s, "alice", "three", "", 2))
	must[Todo](t)(s.ChangeTodo(TodoChange{ID: second.ID, Version: 1, State: TodoCancelled, By: "alice", Action: "todo_cancel"}))
	must[Todo](t)(addTodo(t, s, "alice", "four", "", 2))
	if _, total := must2(t)(s.Todos(TodoQuery{CreatedBy: "alice", State: TodoOpen})); total != 2 {
		t.Errorf("alice has %d open", total)
	}
}

func must2(t *testing.T) func([]Todo, int, error) ([]Todo, int) {
	return func(list []Todo, total int, err error) ([]Todo, int) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return list, total
	}
}

// The store refuses a change worked out from an older version of the to-do,
// even if the caller checked nothing: two agents taking it at once cannot both
// win.
func TestTodoChangeFromAnOlderVersionIsRefused(t *testing.T) {
	s := open(t, t.TempDir())
	todo := must[Todo](t)(addTodo(t, s, "alice", "one", "", 10))
	taken := must[Todo](t)(s.ChangeTodo(TodoChange{ID: todo.ID, Version: 1, State: TodoTaken, TakenBy: "bob", Reply: "mine", By: "bob", Action: "todo_take"}))
	if taken.State != TodoTaken || taken.TakenBy != "bob" || taken.Reply != "mine" || taken.Version != 2 || taken.UpdatedBy != "bob" {
		t.Errorf("taken: %+v", taken)
	}
	_, err := s.ChangeTodo(TodoChange{ID: todo.ID, Version: 1, State: TodoTaken, TakenBy: "carol", By: "carol", Action: "todo_take"})
	wantErr(t, err, ErrTodoChanged)
	if now := must[Todo](t)(s.Todo(todo.ID)); now.TakenBy != "bob" || now.Version != 2 {
		t.Errorf("after the refused change: %+v", now)
	}
	_, err = s.ChangeTodo(TodoChange{ID: todo.ID + 7, Version: 1, State: TodoTaken, By: "carol", Action: "todo_take"})
	wantErr(t, err, ErrNoSuchTodo)
	want := []string{
		fmt.Sprintf("alice todo_add todo %d", todo.ID),
		fmt.Sprintf("bob todo_take todo %d", todo.ID),
	}
	if log := actions(t, s, ""); !slices.Equal(log, want) {
		t.Errorf("log: %v", log)
	}
}

func TestTodoQueries(t *testing.T) {
	s := open(t, t.TempDir())
	a := must[Todo](t)(addTodo(t, s, "alice", "a", "bob", 10))
	b := must[Todo](t)(addTodo(t, s, "alice", "b", "", 10))
	c := must[Todo](t)(addTodo(t, s, "carol", "c", "bob", 10))
	must[Todo](t)(s.ChangeTodo(TodoChange{ID: b.ID, Version: 1, State: TodoTaken, TakenBy: "bob", By: "bob", Action: "todo_take"}))
	must[Todo](t)(s.ChangeTodo(TodoChange{ID: c.ID, Version: 1, State: TodoDone, TakenBy: "bob", By: "bob", Action: "todo_done"}))
	ids := func(q TodoQuery, wantTotal int) []int64 {
		t.Helper()
		list, total := must2(t)(s.Todos(q))
		if total != wantTotal {
			t.Errorf("%+v: total %d, want %d", q, total, wantTotal)
		}
		out := []int64{}
		for _, todo := range list {
			out = append(out, todo.ID)
		}
		return out
	}
	for _, tc := range []struct {
		q     TodoQuery
		want  []int64
		total int
	}{
		{TodoQuery{}, []int64{c.ID, b.ID, a.ID}, 3},
		{TodoQuery{State: TodoOpen}, []int64{b.ID, a.ID}, 2},
		{TodoQuery{State: TodosClosed}, []int64{c.ID}, 1},
		{TodoQuery{For: "bob"}, []int64{c.ID, a.ID}, 2},
		{TodoQuery{For: "bob", State: TodoOpen}, []int64{a.ID}, 1},
		{TodoQuery{CreatedBy: "alice"}, []int64{b.ID, a.ID}, 2},
		{TodoQuery{TakenBy: "bob"}, []int64{c.ID, b.ID}, 2},
		{TodoQuery{Limit: 1}, []int64{c.ID}, 3},
		{TodoQuery{For: "nobody"}, []int64{}, 0},
	} {
		if got := ids(tc.q, tc.total); !slices.Equal(got, tc.want) {
			t.Errorf("%+v: %v, want %v", tc.q, got, tc.want)
		}
	}
	_, _, err := s.Todos(TodoQuery{State: "weird"})
	if err == nil {
		t.Error("an unknown state was accepted")
	}
}

// The tidy-up check (M12) asks for unfinished to-dos last changed before a
// moment, the oldest change first, and how many there are in all.
func TestTodosChangedBeforeOldestFirst(t *testing.T) {
	s := open(t, t.TempDir())
	now := clock(s)
	start := *now
	a := must[Todo](t)(addTodo(t, s, "alice", "a", "", 10))
	*now = start.Add(24 * time.Hour)
	b := must[Todo](t)(addTodo(t, s, "alice", "b", "", 10))
	*now = start.Add(48 * time.Hour)
	c := must[Todo](t)(addTodo(t, s, "alice", "c", "", 10))
	d := must[Todo](t)(addTodo(t, s, "alice", "d", "", 10))
	// a is changed last, so it is the newest change though it was made first.
	*now = start.Add(72 * time.Hour)
	must[Todo](t)(s.ChangeTodo(TodoChange{ID: a.ID, Version: 1, State: TodoTaken, TakenBy: "bob", By: "bob", Action: "todo_take"}))
	must[Todo](t)(s.ChangeTodo(TodoChange{ID: d.ID, Version: 1, State: TodoDone, TakenBy: "bob", By: "bob", Action: "todo_done"}))
	ids := func(q TodoQuery) ([]int64, int) {
		t.Helper()
		list, total := must2(t)(s.Todos(q))
		out := []int64{}
		for _, todo := range list {
			out = append(out, todo.ID)
		}
		return out, total
	}
	before := start.Add(60 * time.Hour)
	if got, total := ids(TodoQuery{State: TodoOpen, ChangedBefore: before, OldestChangeFirst: true}); !slices.Equal(got, []int64{b.ID, c.ID}) || total != 2 {
		t.Errorf("changed before: %v of %d, want b and c", got, total)
	}
	if got, total := ids(TodoQuery{State: TodoOpen, OldestChangeFirst: true}); !slices.Equal(got, []int64{b.ID, c.ID, a.ID}) || total != 3 {
		t.Errorf("oldest change first: %v of %d, want b, c, a", got, total)
	}
	// Exactly at the moment is not before it.
	if got, _ := ids(TodoQuery{State: TodoOpen, ChangedBefore: start.Add(24 * time.Hour)}); !slices.Equal(got, []int64{}) {
		t.Errorf("a to-do changed at the moment counts as before it: %v", got)
	}
	if got, total := ids(TodoQuery{State: TodoOpen, ChangedBefore: before, OldestChangeFirst: true, Limit: 1}); !slices.Equal(got, []int64{b.ID}) || total != 2 {
		t.Errorf("limit: %v of %d", got, total)
	}
}

func TestLivePageID(t *testing.T) {
	s := open(t, t.TempDir())
	p := must[Page](t)(s.Create("notes/a", "A", "text", nil, Author{}))
	if id := must[string](t)(s.LivePageID("notes/a")); id != p.ID {
		t.Errorf("id %q, want %q", id, p.ID)
	}
	must[Record](t)(s.Delete("notes/a", 1, Author{}))
	_, err := s.LivePageID("notes/a")
	wantErr(t, err, ErrNotFound)
}

// A data folder from M6 gets the to-do list, and keeps everything else.
func TestUpgradeFromM6AddsTheTodoList(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	kept := must[Page](t)(s.Create("old/page", "Old page", "from before", nil, Author{}))
	if err := s.SaveInvite("old", "code-hash", time.Now().Add(time.Hour), false, "pages-read", "person"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; DROP TABLE token_meter; DROP TABLE templates; DROP TABLE redirects; ALTER TABLE agents DROP COLUMN last_session; DROP TABLE rule_packs; DROP TABLE rule_uses; DROP TABLE todos; PRAGMA user_version = 7")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}

	s = open(t, dir)
	if got := must[Page](t)(s.Get("old/page")); got.ID != kept.ID {
		t.Errorf("page after upgrade: %+v", got)
	}
	if agent, err := s.Redeem("code-hash", "key-hash"); err != nil || agent != "old" {
		t.Errorf("invite after upgrade: %q %v", agent, err)
	}
	if list, total := must2(t)(s.Todos(TodoQuery{})); total != 0 || len(list) != 0 {
		t.Errorf("to-dos after upgrade: %v", list)
	}
	must[Todo](t)(addTodo(t, s, "old", "first", "", 10))
	if _, err := os.Stat(filepath.Join(dir, "fipni.db.before-upgrade-from-7")); err != nil {
		t.Errorf("no copy from before the upgrade: %v", err)
	}
}
