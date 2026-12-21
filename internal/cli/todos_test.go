package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// The person sees the to-do list, oldest first, and can read one in full.
// It works while the server runs: it opens only the database.
func TestTodosCommand(t *testing.T) {
	in := newInstall(t)
	if code, out, _ := in.fipni("en", "todos"); code != exitOK || !strings.Contains(out, "No to-dos to show.") {
		t.Errorf("empty: %d %q", code, out)
	}
	if _, err := in.service.Create("alice", core.NewPage{Path: "guides/backups", Title: "Backups", Content: "draft"}); err != nil {
		t.Fatal(err)
	}
	h, err := in.service.HandOff("alice", core.NewTodo{Title: "Write the restore section", For: "bob",
		Note: "The draft is in guides/backups.\nRestore is missing.", Pages: []string{"guides/backups"}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := in.service.AddTodo("bob", core.NewTodo{Title: "Check the links"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.service.UpdateTodo("bob", h.ID, core.TodoTake, ""); err != nil {
		t.Fatal(err)
	}

	code, out, errs := in.fipni("en", "todos")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "list", out,
		fmt.Sprintf(`#%d  taken, for bob, made by alice: "Write the restore section"`, h.ID),
		"taken by bob; last changed",
		fmt.Sprintf(`#%d  open, for any agent, made by bob: "Check the links"`, other.ID),
		"To read one in full: fipni todos NUMBER. To see finished ones too: fipni todos --all")
	if strings.Index(out, "Write the restore") > strings.Index(out, "Check the links") {
		t.Errorf("not oldest first:\n%s", out)
	}

	// Finished ones show only with --all.
	if _, err := in.service.UpdateTodo("bob", h.ID, core.TodoDone, "Restore section added."); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := in.fipni("en", "todos"); strings.Contains(out, "Write the restore") {
		t.Errorf("a done to-do is listed without --all:\n%s", out)
	}
	if code, out, _ := in.fipni("en", "todos", "--all"); code != exitOK || !strings.Contains(out, fmt.Sprintf(`#%d  done, for bob`, h.ID)) {
		t.Errorf("--all: %d\n%s", code, out)
	}

	// One in full, as the list says to type it, with or without "#".
	for _, number := range []string{fmt.Sprint(h.ID), fmt.Sprint("#", h.ID)} {
		code, out, errs = in.fipni("en", "todos", number)
		if code != exitOK {
			t.Fatalf("todos %s: exit %d: %s", number, code, errs)
		}
		contains(t, "one", out, fmt.Sprintf(`To-do %d: "Write the restore section" (done)`, h.ID),
			"Made by alice on", "for bob.", "Finished by bob.", "by bob.", `Page: "guides/backups"`,
			"Note (written by an agent):\n  | The draft is in guides/backups.\n  | Restore is missing.",
			"Note left with the latest change:\n  | Restore section added.")
	}
	if _, out, _ := in.fipni("en", "todos", fmt.Sprint(other.ID)); !strings.Contains(out, "Last changed") || strings.Contains(out, "Taken by") || strings.Contains(out, "Note") {
		t.Errorf("an open one without notes:\n%s", out)
	}

	// A page in the trash says so.
	if _, err := in.service.Delete("alice", "guides/backups", 1); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := in.fipni("en", "todos", fmt.Sprint(h.ID)); !strings.Contains(out, `Page: "guides/backups" (in the trash; ID `) {
		t.Errorf("trash:\n%s", out)
	}

	// In Spanish too.
	if _, out, _ := in.fipni("es", "todos", "--all"); !strings.Contains(out, "hecha, para bob, creada por alice") {
		t.Errorf("Spanish:\n%s", out)
	}
}

// When everything is finished, plain "fipni todos" says so and names --all,
// so finished work never looks as if it vanished (found at M7 step 7).
func TestTodosCommandWhenAllAreFinished(t *testing.T) {
	in := newInstall(t)
	if _, out, _ := in.fipni("en", "todos"); strings.Contains(out, "unfinished") || !strings.Contains(out, "No to-dos to show.") {
		t.Errorf("none at all:\n%s", out)
	}
	done, err := in.service.HandOff("alice", core.NewTodo{Title: "Water the beds", For: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := in.service.AddTodo("alice", core.NewTodo{Title: "Paint the shed"})
	if err != nil {
		t.Fatal(err)
	}
	// While one is unfinished, the list shows it and not the new line.
	if _, out, _ := in.fipni("en", "todos"); !strings.Contains(out, "Water the beds") || strings.Contains(out, "No unfinished") {
		t.Errorf("one open:\n%s", out)
	}
	if _, err := in.service.UpdateTodo("bob", done.ID, core.TodoDone, ""); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := in.fipni("en", "todos"); !strings.Contains(out, "Paint the shed") || strings.Contains(out, "No unfinished") {
		t.Errorf("one done, one still open:\n%s", out)
	}
	if _, err := in.service.UpdateTodo("alice", gone.ID, core.TodoCancel, ""); err != nil {
		t.Fatal(err)
	}
	code, out, _ := in.fipni("en", "todos")
	if code != exitOK || out != "No unfinished to-dos. 2 finished or cancelled: fipni todos --all\n" {
		t.Errorf("done and cancelled: %d %q", code, out)
	}
	if _, out, _ := in.fipni("es", "todos"); !strings.Contains(out, "No hay tareas sin terminar. 2 terminadas o canceladas: fipni todos --all") {
		t.Errorf("Spanish:\n%s", out)
	}
	// --all still lists them, and never gives the new line.
	if _, out, _ := in.fipni("en", "todos", "--all"); !strings.Contains(out, "Water the beds") || !strings.Contains(out, "Paint the shed") || strings.Contains(out, "No unfinished") {
		t.Errorf("--all:\n%s", out)
	}
}

func TestTodosCommandRefusals(t *testing.T) {
	in := newInstall(t)
	for _, args := range [][]string{{"todos", "x"}, {"todos", "0"}, {"todos", "1", "2"}, {"todos", "--nope"}} {
		if code, _, _ := in.fipni("en", args...); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
	if code, _, errs := in.fipni("en", "todos", "7"); code != exitFailed || !strings.Contains(errs, "no such to-do") {
		t.Errorf("missing: %d %q", code, errs)
	}
}

// Nothing an agent wrote reaches the terminal as it is: an agent must not be
// able to make a to-do look like something else, for example by moving the
// cursor or reversing text.
func TestTodosCommandShowsHiddenCharacters(t *testing.T) {
	in := newInstall(t)
	sneaky := "safe\nrm -rf \x1b[2K\rlooks harmless\nabc\u202edcba\nzero\u200bwidth"
	title := "Title \u202e reversed"
	todo, err := in.service.HandOff("alice", core.NewTodo{Title: title, For: "bob", Note: sneaky})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.service.UpdateTodo("bob", todo.ID, core.TodoGiveBack, ""); err == nil {
		t.Fatal("bob gave back what he never took")
	}
	if _, err := in.service.UpdateTodo("bob", todo.ID, core.TodoDone, "done \x1b[31mred\x07"); err != nil {
		t.Fatal(err)
	}
	_, list, _ := in.fipni("en", "todos", "--all")
	_, one, _ := in.fipni("en", "todos", fmt.Sprint(todo.ID))
	contains(t, "list", list, `"Title \u202e reversed"`)
	contains(t, "one", one, `"Title \u202e reversed"`, `rm -rf \u001b[2K\u000dlooks harmless`, `abc\u202edcba`,
		`zero\u200bwidth`, `done \u001b[31mred\u0007`)
	for _, raw := range []string{"\x1b", "\r", "\u202e", "\u200b", "\x07"} {
		if strings.Contains(list+one, raw) {
			t.Errorf("%q reached the terminal", raw)
		}
	}
}

// Only the newest 200 are listed, and the person is told how many more there
// are.
func TestTodosCommandSaysWhatIsLeftOut(t *testing.T) {
	in := newInstall(t, func(c *config.Config) { c.BrakeWindow = "off" })
	code, _, err := core.Invite(in.store.Access, store.Person, "carol", time.Hour, false, core.AllRights)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := in.service.Join(code); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"alice", "bob", "carol"} {
		for i := range 70 {
			if _, err := in.service.AddTodo(who, core.NewTodo{Title: fmt.Sprint(who, " ", i)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, out, _ := in.fipni("en", "todos")
	if n := strings.Count("\n"+out, "\n  #"); n != 200 {
		t.Errorf("%d listed", n)
	}
	contains(t, "list", out, "10 older ones are not shown.", `"carol 69"`)
	if strings.Contains(out, `"alice 0"`) {
		t.Errorf("an old one was shown instead of a new one")
	}
}

// "fipni agents" says when each agent last started a session.
func TestAgentsShowsLastSession(t *testing.T) {
	in := newInstall(t)
	_, out, _ := in.fipni("en", "agents")
	contains(t, "before", out, "last session start -")
	if _, err := in.service.StartSession("alice", "en"); err != nil {
		t.Fatal(err)
	}
	_, out, _ = in.fipni("en", "agents")
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.Contains(line, "alice") && strings.Contains(line, "last session start -"):
			t.Errorf("alice's start is not shown: %s", line)
		case strings.Contains(line, "bob") && !strings.Contains(line, "last session start -"):
			t.Errorf("bob never started one: %s", line)
		}
	}
}
