package web_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// The To-dos page lists agent to-dos, handoffs and messages in the browser,
// and opening an item only reads it: it never takes it, marks it done, or
// writes anything to the activity log.
func TestTodosAndHandoffsReadOnly(t *testing.T) {
	s := newSite(t)
	session := s.login()

	// Unauthenticated and agent keys are refused, and POST is never allowed.
	want(t, s.get("GET", "/web/todos", ""), http.StatusUnauthorized, "Log in first")
	want(t, s.get("GET", "/web/todos", s.key), http.StatusUnauthorized, "Log in first")
	want(t, s.get("POST", "/web/todos", session), http.StatusMethodNotAllowed, "This page only shows: it changes nothing.")
	want(t, s.get("POST", "/web/todos/1", session), http.StatusMethodNotAllowed, "This page only shows: it changes nothing.")

	// Empty state and sidebar navigation link.
	body(t, s.get("GET", "/web/todos", session), http.StatusOK, []string{
		`<a href="/web/todos">To-dos</a>`,
		"<h1>To-dos and handoffs</h1>",
		"No to-dos or handoffs match this view.",
	})

	// Seed pages (one live, one moved to trash) and to-dos / handoffs.
	s.create("alice", core.NewPage{Path: "ops/runbook", Title: "Runbook", Content: "Steps."})
	s.create("alice", core.NewPage{Path: "ops/old", Title: "Old", Content: "Soon deleted."})

	openTodo, err := s.service.AddTodo("alice", core.NewTodo{
		Title: "Check <b>logs</b>",
		Note:  "Look at <script>alert(1)</script> lines 10-20.",
		Pages: []string{"ops/runbook", "ops/old"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.Delete("alice", "ops/old", 1); err != nil {
		t.Fatal(err)
	}

	handoff, err := s.service.HandOff("alice", core.NewTodo{
		Title: "Finish release notes",
		Note:  "Draft is ready for your pass.",
		For:   "bob",
		Pages: []string{"ops/runbook"},
	})
	if err != nil {
		t.Fatal(err)
	}

	closedTodo, err := s.service.AddTodo("bob", core.NewTodo{
		Title: "Rotate test cert",
		Note:  "Needs fresh PEM.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.UpdateTodo("bob", closedTodo.ID, core.TodoDone, "Done and <i>verified</i>."); err != nil {
		t.Fatal(err)
	}

	// Default /web/todos shows open items (open + handoff), hides closed.
	body(t, s.get("GET", "/web/todos", session), http.StatusOK, []string{
		"Check &lt;b&gt;logs&lt;/b&gt;",
		"Look at &lt;script&gt;alert(1)&lt;/script&gt; lines 10-20.",
		"Finish release notes",
		"Draft is ready for your pass.",
		"Handoff",
		"To-do",
		"bob",
		"Anyone",
	}, "Rotate test cert", "<script>", "<b>logs</b>")

	// Closed tab shows closed items only.
	body(t, s.get("GET", "/web/todos?state=closed", session), http.StatusOK, []string{
		"Rotate test cert",
		"done",
	}, "Finish release notes", "Check &lt;b&gt;logs&lt;/b&gt;")

	// All tab shows both open and closed.
	body(t, s.get("GET", "/web/todos?state=all", session), http.StatusOK, []string{
		"Check &lt;b&gt;logs&lt;/b&gt;",
		"Finish release notes",
		"Rotate test cert",
	})

	// Record log size and exact state before opening items as a person.
	logBefore, err := s.store.LogLines()
	if err != nil {
		t.Fatal(err)
	}

	// Opening the open to-do shows escaped HTML, linked live page and trashed page.
	body(t, s.get("GET", "/web/todos/"+strconv.FormatInt(openTodo.ID, 10), session), http.StatusOK, []string{
		"<h1>#1 Check &lt;b&gt;logs&lt;/b&gt;</h1>",
		"Look at &lt;script&gt;alert(1)&lt;/script&gt; lines 10-20.",
		`<a href="/web/page/ops/runbook">ops/runbook</a>`,
		"ops/old", "(in the trash)",
		"Read-only view: opening this item does not take it or mark it done.",
	}, "<script>", "<b>logs</b>")

	// Opening the handoff and closed item with reply.
	body(t, s.get("GET", "/web/todos/"+strconv.FormatInt(handoff.ID, 10), session), http.StatusOK, []string{
		"Finish release notes",
		"Draft is ready for your pass.",
		"Handoff",
		"For: bob",
	})
	body(t, s.get("GET", "/web/todos/"+strconv.FormatInt(closedTodo.ID, 10), session), http.StatusOK, []string{
		"Rotate test cert",
		"Latest reply",
		"Done and &lt;i&gt;verified&lt;/i&gt;.",
	}, "<i>verified</i>")

	// Opening items as a person must not take, close, or touch any to-do or log.
	afterOpen, err := s.service.Todo("bob", openTodo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterOpen.State != store.TodoOpen || afterOpen.TakenBy != "" || afterOpen.Version != openTodo.Version {
		t.Fatalf("opening to-do changed it: %+v", afterOpen)
	}
	afterHandoff, err := s.service.Todo("bob", handoff.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterHandoff.State != store.TodoOpen || afterHandoff.TakenBy != "" || afterHandoff.Version != handoff.Version {
		t.Fatalf("opening handoff changed it: %+v", afterHandoff)
	}
	logAfter, err := s.store.LogLines()
	if err != nil {
		t.Fatal(err)
	}
	if logAfter != logBefore {
		t.Errorf("viewing to-dos wrote to activity log: %d -> %d", logBefore, logAfter)
	}

	// Missing or invalid to-do IDs return 404.
	want(t, s.get("GET", "/web/todos/999", session), http.StatusNotFound, "There is nothing here.")
	want(t, s.get("GET", "/web/todos/0", session), http.StatusNotFound, "There is nothing here.")
	want(t, s.get("GET", "/web/todos/abc", session), http.StatusNotFound, "There is nothing here.")

	// Spanish UI renders translated labels and messages.
	es := newSiteWith(t, "es", nil)
	esSession := es.login()
	if _, err := es.service.HandOff("alice", core.NewTodo{Title: "Revisar guía", Note: "Falta una sección.", For: "bob"}); err != nil {
		t.Fatal(err)
	}
	body(t, es.get("GET", "/web/todos", esSession), http.StatusOK, []string{
		`<a href="/web/todos">Tareas</a>`,
		"<h1>Tareas y traspasos</h1>",
		"Traspaso",
		"Revisar guía",
	})
	body(t, es.get("GET", "/web/todos/1", esSession), http.StatusOK, []string{
		"Vista de solo lectura",
		"Falta una sección.",
		"Volver a tareas y traspasos",
	})
}
