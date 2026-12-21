package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// To-do states. A to-do starts open; an agent takes it, then finishes it or
// gives it back. Only the agent that made it cancels it. Done and cancelled
// to-dos are kept: nothing here is ever deleted.
const (
	TodoOpen      = "open"
	TodoTaken     = "taken"
	TodoDone      = "done"
	TodoCancelled = "cancelled"
)

// Errors about to-dos.
var (
	ErrNoSuchTodo   = i18n.Err("err_no_todo")
	ErrTodoChanged  = i18n.Err("err_todo_changed")
	ErrTooManyTodos = i18n.Err("err_too_many_todos")
)

// Todo is one item of the shared to-do list. A handoff is a to-do with For set.
type Todo struct {
	ID        int64
	Title     string
	Note      string
	Pages     []string // permanent IDs of the pages it is about
	CreatedBy string
	For       string // who should do it; empty means any agent
	State     string
	TakenBy   string
	Reply     string // the note left with the latest change
	Created   time.Time
	Updated   time.Time
	UpdatedBy string
	Version   int
}

// Closed says whether nothing more can happen to it.
func (t Todo) Closed() bool { return t.State == TodoDone || t.State == TodoCancelled }

const todoColumns = "id, title, note, pages, created_by, for_agent, state, taken_by, reply, created, updated, updated_by, version"

func scanTodo(row interface{ Scan(...any) error }) (Todo, error) {
	var t Todo
	var pages string
	var created, updated int64
	err := row.Scan(&t.ID, &t.Title, &t.Note, &pages, &t.CreatedBy, &t.For, &t.State, &t.TakenBy, &t.Reply,
		&created, &updated, &t.UpdatedBy, &t.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNoSuchTodo
	}
	if err != nil {
		return t, err
	}
	t.Created, t.Updated = fromNanos(created), fromNanos(updated)
	if err := json.Unmarshal([]byte(pages), &t.Pages); err != nil {
		return t, i18n.Err("err_todo_pages", t.ID, err)
	}
	if t.Pages == nil {
		t.Pages = []string{}
	}
	return t, nil
}

// todoDetail is what the activity log says about a to-do.
func todoDetail(t Todo) string {
	if t.For != "" {
		return fmt.Sprintf("todo %d for %s", t.ID, t.For)
	}
	return fmt.Sprintf("todo %d", t.ID)
}

// openTodos is the SQL for a to-do that is not finished yet.
const openTodos = "state IN ('" + TodoOpen + "', '" + TodoTaken + "')"

// AddTodo saves a new open to-do, unless its creator already has maxOpen
// to-dos that are not finished. internal/core has checked everything else.
func (a *Access) AddTodo(t Todo, maxOpen int) (Todo, error) {
	pages, err := json.Marshal(t.Pages)
	if err != nil {
		return Todo{}, err
	}
	if t.Pages == nil {
		pages = []byte("[]")
	}
	var id int64
	err = a.change(func(tx *sql.Tx) error {
		var open int
		if err := tx.QueryRow("SELECT COUNT(*) FROM todos WHERE created_by = ? AND "+openTodos, t.CreatedBy).Scan(&open); err != nil {
			return err
		}
		if open >= maxOpen {
			return ErrTooManyTodos
		}
		now := a.now()
		err := tx.QueryRow(`INSERT INTO todos (title, note, pages, created_by, for_agent, state, created, updated, updated_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			t.Title, t.Note, string(pages), t.CreatedBy, t.For, TodoOpen, now.UnixNano(), now.UnixNano(), t.CreatedBy).Scan(&id)
		if err != nil {
			return err
		}
		t.ID = id
		return logEntry(tx, now, Entry{Agent: t.CreatedBy, Action: "todo_add", Detail: todoDetail(t)})
	})
	if err != nil {
		return Todo{}, err
	}
	return a.Todo(id)
}

// Todo returns one to-do.
func (a *Access) Todo(id int64) (Todo, error) {
	return scanTodo(a.db.QueryRow("SELECT "+todoColumns+" FROM todos WHERE id = ?", id))
}

// TodoQuery chooses which to-dos to list. Empty fields mean "any".
type TodoQuery struct {
	// State is TodoOpen for those not finished (open or taken), "closed" for
	// done or cancelled, "untaken" for open ones nobody has taken, or empty
	// for all.
	State     string
	For       string // addressed to this agent
	CreatedBy string
	TakenBy   string
	Limit     int // at most this many, newest first; 0 means 200

	// For the session start summary.
	ForAnyone    bool      // addressed to no agent in particular
	ForOrTakenBy string    // addressed to this agent, or taken by it
	ChangedSince time.Time // changed at or after this moment
	NotChangedBy string    // last changed by someone else

	// For the tidy-up check (M12).
	ChangedBefore     time.Time // last changed before this moment
	OldestChangeFirst bool      // ordered by when each was last changed, oldest first
}

// More values of TodoQuery.State.
const (
	TodosClosed  = "closed"  // done or cancelled
	TodosUntaken = "untaken" // open, and nobody has taken it
)

// Todos lists to-dos, newest first (or oldest change first), and says how many
// match in all.
func (a *Access) Todos(q TodoQuery) ([]Todo, int, error) {
	var where []string
	var args []any
	switch q.State {
	case "":
	case TodoOpen:
		where = append(where, openTodos)
	case TodosClosed:
		where = append(where, "NOT "+openTodos)
	case TodosUntaken:
		where = append(where, "state = '"+TodoOpen+"'")
	default:
		return nil, 0, fmt.Errorf("unknown to-do state %q", q.State)
	}
	for column, value := range map[string]string{"for_agent": q.For, "created_by": q.CreatedBy, "taken_by": q.TakenBy} {
		if value != "" {
			where = append(where, column+" = ?")
			args = append(args, value)
		}
	}
	if q.ForAnyone {
		where = append(where, "for_agent = ''")
	}
	if q.ForOrTakenBy != "" {
		where = append(where, "(for_agent = ? OR taken_by = ?)")
		args = append(args, q.ForOrTakenBy, q.ForOrTakenBy)
	}
	if !q.ChangedSince.IsZero() {
		where = append(where, "updated >= ?")
		args = append(args, q.ChangedSince.UnixNano())
	}
	if !q.ChangedBefore.IsZero() {
		where = append(where, "updated < ?")
		args = append(args, q.ChangedBefore.UnixNano())
	}
	if q.NotChangedBy != "" {
		where = append(where, "updated_by <> ?")
		args = append(args, q.NotChangedBy)
	}
	filter := ""
	if len(where) > 0 {
		filter = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := a.db.QueryRow("SELECT COUNT(*) FROM todos"+filter, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 200
	}
	order := " ORDER BY id DESC"
	if q.OldestChangeFirst {
		order = " ORDER BY updated, id"
	}
	rows, err := a.db.Query("SELECT "+todoColumns+" FROM todos"+filter+order+" LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Todo{}
	for rows.Next() {
		t, err := scanTodo(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

// TodoChange is a change of a to-do's state, worked out by internal/core from
// the to-do at Version. If it has changed since, nothing is saved.
type TodoChange struct {
	ID      int64
	Version int
	State   string
	TakenBy string
	Reply   string
	By      string // the agent making the change
	Action  string // for the log, such as "todo_take"
}

// ChangeTodo saves a change, and its log line, in one step. The transaction
// takes its turn before it reads (_txlock=immediate), so nothing can change
// the to-do between the version check and the save.
func (a *Access) ChangeTodo(c TodoChange) (Todo, error) {
	err := a.change(func(tx *sql.Tx) error {
		t, err := scanTodo(tx.QueryRow("SELECT "+todoColumns+" FROM todos WHERE id = ?", c.ID))
		if err != nil {
			return err
		}
		if t.Version != c.Version {
			return ErrTodoChanged
		}
		now := a.now()
		if _, err := tx.Exec(`UPDATE todos SET state = ?, taken_by = ?, reply = ?, updated = ?, updated_by = ?, version = version + 1
			WHERE id = ?`, c.State, c.TakenBy, c.Reply, now.UnixNano(), c.By, c.ID); err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: c.By, Action: c.Action, Detail: todoDetail(t)})
	})
	if err != nil {
		return Todo{}, err
	}
	return a.Todo(c.ID)
}

// LivePageID returns the permanent ID of the page in use at a path, from the
// database alone.
func (a *Access) LivePageID(pagePath string) (string, error) {
	var id string
	err := a.db.QueryRow("SELECT id FROM pages WHERE path = ? AND deleted_at = ''", pagePath).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}
