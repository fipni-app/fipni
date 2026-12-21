package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// Limits for the to-do list, so that a runaway agent cannot flood it.
const (
	MaxTodoNoteBytes = 16 << 10 // a note, or the note left with a change
	MaxTodoPages     = 20       // pages one to-do may name
	MaxOpenTodos     = 100      // unfinished to-dos one agent may have made
	DefaultTodoList  = 50       // to-dos listed when no limit is asked for
	MaxTodoList      = 200      // the most listed at once
)

// What an agent can do to a to-do with UpdateTodo.
const (
	TodoTake     = "take"      // say you are doing it, so nobody else starts
	TodoGiveBack = "give_back" // stop doing it, so someone else can
	TodoDone     = "done"      // say it is finished
	TodoCancel   = "cancel"    // the agent that made it says it is not needed
)

// TodoActions lists them, in the order they are usually used.
var TodoActions = []string{TodoTake, TodoGiveBack, TodoDone, TodoCancel}

// todoUpdate is what the activity log calls a refused change to a to-do whose
// action is none of the four.
const todoUpdate = "todo_update"

// NewTodo is what an agent sends to add a to-do. For a handoff, For names the
// agent it is for, and Note says what is done, what is left and where to look.
type NewTodo struct {
	Title string
	Note  string
	For   string   // optional for a to-do, required for a handoff
	Pages []string // paths of pages in use
}

// TodoPage is a page a to-do names, as it is now: pages are kept by their
// permanent ID, so the path shown is always the current one.
type TodoPage struct {
	ID      string
	Path    string
	InTrash bool
}

// TodoView is a to-do as agents and people see it.
type TodoView struct {
	store.Todo
	PageList []TodoPage
}

func checkNote(note string) error {
	if len(note) > MaxTodoNoteBytes {
		return invalid("err_note_size")
	}
	if !utf8.ValidString(note) || strings.ContainsRune(note, 0) {
		return invalid("err_note_text")
	}
	return nil
}

// scanTodo refuses to-do text that looks like it holds a secret, as page text
// is refused. A handoff is exactly where an agent might paste a token.
func scanTodo(title, note string) error {
	found := append(FindSecrets("title", title), FindSecrets("note", note)...)
	if len(found) > 0 {
		return &SecretFound{found}
	}
	return nil
}

// AddTodo puts a to-do on the shared list. Anyone with a key that may change
// pages may add one; nobody's approval is needed, because it changes no
// knowledge and deletes nothing.
func (s *Service) AddTodo(who string, n NewTodo) (TodoView, error) {
	v, err := s.addTodo(who, n)
	if err != nil {
		return v, s.refused(who, "todo_add", "", err)
	}
	return v, nil
}

// HandOff is AddTodo for one other agent: the way to leave it work.
func (s *Service) HandOff(who string, n NewTodo) (TodoView, error) {
	if n.For == "" {
		return TodoView{}, s.refused(who, "todo_add", "", invalid("err_handoff_for"))
	}
	if n.For == who {
		return TodoView{}, s.refused(who, "todo_add", "", invalid("err_handoff_self"))
	}
	return s.AddTodo(who, n)
}

func (s *Service) addTodo(who string, n NewTodo) (TodoView, error) {
	if err := s.allow(who, RightPagesWrite); err != nil {
		return TodoView{}, err
	}
	if err := errors.Join(checkTitle(n.Title), checkNote(n.Note)); err != nil {
		return TodoView{}, err
	}
	if n.For != "" {
		if err := s.mustBeAgent(n.For); err != nil {
			return TodoView{}, err
		}
	}
	ids, err := s.pageIDs(n.Pages)
	if err != nil {
		return TodoView{}, err
	}
	if err := scanTodo(n.Title, n.Note); err != nil {
		return TodoView{}, err
	}
	if err := s.brake(who); err != nil {
		return TodoView{}, err
	}
	t, err := s.store.AddTodo(store.Todo{Title: n.Title, Note: n.Note, For: n.For, Pages: ids, CreatedBy: who}, MaxOpenTodos)
	if err != nil {
		return TodoView{}, err
	}
	return s.todoView(t)
}

// pageIDs turns the paths of pages in use into their permanent IDs.
func (s *Service) pageIDs(paths []string) ([]string, error) {
	if len(paths) > MaxTodoPages {
		return nil, invalid("err_todo_too_many_pages", MaxTodoPages)
	}
	ids := []string{}
	for _, p := range paths {
		if err := store.ValidPath(p); err != nil {
			return nil, err
		}
		id, err := s.store.LivePageID(p)
		if errors.Is(err, store.ErrNotFound) {
			return nil, i18n.Err("err_no_page_at", store.ErrNotFound, p)
		}
		if err != nil {
			return nil, err
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s *Service) todoView(t store.Todo) (TodoView, error) {
	v := TodoView{Todo: t, PageList: []TodoPage{}}
	for _, id := range t.Pages {
		r, err := s.store.PageRecord(id)
		if errors.Is(err, store.ErrNotFound) {
			continue // the record is gone, which Fipni never does by itself
		}
		if err != nil {
			return v, err
		}
		v.PageList = append(v.PageList, TodoPage{ID: id, Path: r.Path, InTrash: r.Deleted()})
	}
	return v, nil
}

// Todo returns one to-do. Every agent that may read pages sees every to-do,
// as it sees every page.
func (s *Service) Todo(who string, id int64) (TodoView, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return TodoView{}, err
	}
	t, err := s.store.Todo(id)
	if err != nil {
		return TodoView{}, err
	}
	return s.todoView(t)
}

// Todos lists to-dos, newest first, and says how many match in all.
func (s *Service) Todos(who string, q store.TodoQuery) ([]TodoView, int, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return nil, 0, err
	}
	if q.State != "" && q.State != store.TodoOpen && q.State != store.TodosClosed {
		return nil, 0, invalid("err_todo_state", store.TodoOpen, store.TodosClosed)
	}
	if q.Limit < 0 || q.Limit > MaxTodoList {
		return nil, 0, invalid("err_todo_limit", MaxTodoList)
	}
	if q.Limit == 0 {
		q.Limit = DefaultTodoList
	}
	list, total, err := s.store.Todos(q)
	if err != nil {
		return nil, 0, err
	}
	out := make([]TodoView, 0, len(list))
	for _, t := range list {
		v, err := s.todoView(t)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, total, nil
}

// UpdateTodo takes, gives back, finishes or cancels a to-do, with an optional
// note (for "done", what came of it). The rules, refused outright rather than
// sent for approval, because each agent only ever changes its own part:
//   - take: one that is open and is for you, or for anyone;
//   - give back, or finish: one you took. Finishing one you may take, without
//     taking it first, is allowed too;
//   - cancel: only one you made.
//
// As with pages, a to-do whose agent no longer has a key (it is for them, or
// they took it) may be taken by anyone.
func (s *Service) UpdateTodo(who string, id int64, action, note string) (TodoView, error) {
	v, err := s.updateTodo(who, id, action, note)
	if err != nil {
		// The log names one of the four actions, or says todoUpdate: the text
		// that was sent as the action is never the log's action.
		logged := todoUpdate
		if slices.Contains(TodoActions, action) {
			logged = "todo_" + action
		}
		return v, s.refused(who, logged, fmt.Sprintf("todo %d", id), err)
	}
	return v, nil
}

func (s *Service) updateTodo(who string, id int64, action, note string) (TodoView, error) {
	if err := s.allow(who, RightPagesWrite); err != nil {
		return TodoView{}, err
	}
	if !slices.Contains(TodoActions, action) {
		return TodoView{}, invalid("err_todo_action", cut(action, 40), strings.Join(TodoActions, ", "))
	}
	if err := checkNote(note); err != nil {
		return TodoView{}, err
	}
	if err := scanTodo("", note); err != nil {
		return TodoView{}, err
	}
	t, err := s.store.Todo(id)
	if err != nil {
		return TodoView{}, err
	}
	if t.Closed() {
		return TodoView{}, invalid("err_todo_already", t.ID, t.State)
	}
	change := store.TodoChange{ID: t.ID, Version: t.Version, Reply: note, By: who, Action: "todo_" + action}
	switch action {
	case TodoTake, TodoDone:
		if t.State == store.TodoTaken && t.TakenBy == who {
			if action == TodoTake {
				return TodoView{}, invalid("err_todo_taken_already", t.ID)
			}
			break // finishing what you took
		}
		if err := s.mayTake(who, t); err != nil {
			return TodoView{}, err
		}
	case TodoGiveBack:
		if t.State != store.TodoTaken || t.TakenBy != who {
			return TodoView{}, i18n.Err("err_todo_give_back", ErrForbidden, t.ID)
		}
	case TodoCancel:
		if t.CreatedBy != who {
			return TodoView{}, i18n.Err("err_todo_cancel", ErrForbidden, t.CreatedBy, t.ID)
		}
		change.TakenBy = t.TakenBy
	}
	switch action {
	case TodoTake:
		change.State, change.TakenBy = store.TodoTaken, who
	case TodoDone:
		change.State, change.TakenBy = store.TodoDone, who
	case TodoGiveBack:
		change.State = store.TodoOpen
	case TodoCancel:
		change.State = store.TodoCancelled
	}
	if err := s.brake(who); err != nil {
		return TodoView{}, err
	}
	t, err = s.store.ChangeTodo(change)
	if err != nil {
		return TodoView{}, err
	}
	return s.todoView(t)
}

// mayTake says whether `who` may take a to-do that it has not taken already.
func (s *Service) mayTake(who string, t store.Todo) error {
	if t.State == store.TodoTaken {
		active, err := s.store.ActiveAgent(t.TakenBy)
		if err != nil {
			return err
		}
		if active {
			return i18n.Err("err_todo_taken", ErrForbidden, t.TakenBy, t.ID)
		}
	}
	if t.For == "" || t.For == who {
		return nil
	}
	active, err := s.store.ActiveAgent(t.For)
	if err != nil {
		return err
	}
	if active {
		return i18n.Err("err_todo_for", ErrForbidden, t.ID, t.For)
	}
	return nil // nobody with access is there to do it, so anyone may
}
