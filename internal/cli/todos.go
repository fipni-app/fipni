package cli

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/fipni-app/fipni/internal/store"
)

// todos is "fipni todos [--all] [NUMBER]": the shared to-do list, for a person
// to read. It only reads, and opens only the database, so it works while the
// server runs. Everything in a to-do was written by an agent, so titles are
// quoted with %q and notes go through visible, as in "fipni show".
func (e env) todos(args []string) int {
	var all bool
	dir, rest, ok := e.parse("todos", args, -1, func(f *flag.FlagSet) {
		f.BoolVar(&all, "all", false, "")
	})
	if !ok {
		return exitUsage
	}
	if len(rest) > 1 {
		fmt.Fprintln(e.stderr, e.text.T("unexpected_argument", rest[1]))
		return exitUsage
	}
	var id int64
	if len(rest) == 1 {
		n, err := strconv.ParseInt(strings.TrimPrefix(rest[0], "#"), 10, 64)
		if err != nil || n < 1 {
			fmt.Fprintln(e.stderr, e.text.T("bad_number", rest[0]))
			return exitUsage
		}
		id = n
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	if id != 0 {
		return e.showTodo(a, id)
	}

	q := store.TodoQuery{State: store.TodoOpen, Limit: 200}
	if all {
		q.State = ""
	}
	list, total, err := a.Todos(q)
	if err != nil {
		return e.failed(err)
	}
	if len(list) == 0 {
		// Nothing unfinished: say whether finished ones exist, so finished
		// work never looks as if it vanished.
		if !all {
			_, closed, err := a.Todos(store.TodoQuery{State: store.TodosClosed, Limit: 1})
			if err != nil {
				return e.failed(err)
			}
			if closed > 0 {
				e.say("todos_none_open", closed)
				return exitOK
			}
		}
		e.say("todos_none")
		return exitOK
	}
	slices.Reverse(list) // oldest first, like a queue
	for _, t := range list {
		e.say("todo_line", t.ID, e.text.T("todo_state_"+t.State), e.todoFor(t), t.CreatedBy, t.Title)
		if t.TakenBy != "" {
			e.say("todo_line_taken", t.TakenBy, e.when(t.Updated))
		}
	}
	if total > len(list) {
		e.say("todos_more", total-len(list))
	}
	e.say("todos_next")
	return exitOK
}

func (e env) todoFor(t store.Todo) string {
	if t.For == "" {
		return e.text.T("todo_for_anyone")
	}
	return t.For
}

// showTodo prints one to-do in full.
func (e env) showTodo(a *store.Access, id int64) int {
	t, err := a.Todo(id)
	if err != nil {
		return e.failed(err)
	}
	e.say("todo_header", t.ID, t.Title, e.text.T("todo_state_"+t.State))
	e.say("todo_made", t.CreatedBy, e.when(t.Created), e.todoFor(t))
	switch {
	case t.State == store.TodoDone:
		e.say("todo_finished", t.TakenBy)
	case t.TakenBy != "":
		e.say("todo_taken", t.TakenBy)
	}
	e.say("todo_updated", e.when(t.Updated), t.UpdatedBy)
	for _, pageID := range t.Pages {
		r, err := a.PageRecord(pageID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			e.say("todo_page_gone", pageID)
		case err != nil:
			return e.failed(err)
		case r.Deleted():
			e.say("todo_page_trash", r.Path, pageID)
		default:
			e.say("todo_page", r.Path)
		}
	}
	e.printNote("todo_note", t.Note)
	e.printNote("todo_reply", t.Reply)
	return exitOK
}

// printNote prints an agent's note under a heading, one line at a time, with
// anything invisible or able to move the cursor shown as a code.
func (e env) printNote(heading, note string) {
	if note == "" {
		return
	}
	fmt.Fprintln(e.stdout)
	e.say(heading)
	for _, line := range strings.Split(note, "\n") {
		fmt.Fprintln(e.stdout, "  | "+visible(line))
	}
}
