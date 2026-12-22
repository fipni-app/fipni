package cli

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/server"
	"github.com/fipni-app/fipni/internal/store"
)

// logLines is what "fipni log" prints, one entry to a line.
func (in install) logLines() []string {
	in.t.Helper()
	code, out, errs := in.fipni("en", "log", "--limit", "1000")
	if code != exitOK {
		in.t.Fatalf("fipni log: exit %d: %s", code, errs)
	}
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

// noRawCodes fails if text holds a character that could move the cursor,
// start a line or hide text on a terminal.
func noRawCodes(t *testing.T, what, text string) {
	t.Helper()
	for _, raw := range []string{"\x1b", "\r", "\x07", "\x00", "\u202e", "\u200b"} {
		if strings.Contains(text, raw) {
			t.Errorf("%s: %q reached the terminal:\n%q", what, raw, text)
		}
	}
}

// "fipni log" is what a person reads before resuming, undoing or revoking an
// agent, so each entry is one line, and nothing in it is printed as it is
// unless it is one of Fipni's own words. A to-do change with an action Fipni
// does not know adds exactly one line, under Fipni's own word, even from a key
// that may only read.
func TestLogAfterARefusedTodoAction(t *testing.T) {
	in := newInstall(t)
	code, _, err := core.Invite(in.store.Access, store.Person, "reader", time.Hour, false, []string{core.RightPagesRead})
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := in.service.Join(code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.service.AddTodo("alice", core.NewTodo{Title: "Water the plants"}); err != nil {
		t.Fatal(err)
	}
	before := in.logLines()

	handler := server.New(in.service, i18n.New("en"), slog.New(slog.NewTextHandler(io.Discard, nil)), "test", nil)
	sent := "take%1B%5B2J%0D%0A2026-12-10%2009:00%20%20person%20%20%20%20%20%20%20approve%20%22notes%2Fp%22%20r3"
	request := httptest.NewRequest("POST", "/api/v1/todos/1/"+sent, strings.NewReader(""))
	request.Header.Set("Authorization", "Bearer "+key)
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, request)
	if reply.Code != 403 || !strings.Contains(reply.Body.String(), `"no_right"`) {
		t.Fatalf("status %d: %s", reply.Code, reply.Body)
	}

	after := in.logLines()
	if len(after) != len(before)+1 {
		t.Fatalf("%d lines before, %d after:\n%q", len(before), len(after), after)
	}
	last := after[len(after)-1]
	noRawCodes(t, "the new line", last)
	if !strings.Contains(last, `  reader       refused todo_update "todo 1" ("no_right: `) {
		t.Errorf("the new line: %q", last)
	}
	for i, line := range after[:len(before)] {
		if line != before[i] {
			t.Errorf("line %d changed: %q, was %q", i+1, line, before[i])
		}
	}
}

// A log written by an older Fipni may hold an action that is not one of
// Fipni's own words. "fipni log" prints an agent's name and an action as they
// are only when they are plain: small letters, digits, "-" and "_", with
// "refused " allowed in front of an action. Anything else is quoted, as the
// path and the detail always are.
func TestLogQuotesWhatIsNotAPlainWord(t *testing.T) {
	in := newInstall(t)
	before := in.logLines()
	for _, e := range []store.Entry{
		{Agent: "alice", Action: "refused todo_take\x1b[2J\r\n2026-12-10 09:00  person       approve", Path: "todo 1", Detail: "invalid"},
		{Agent: "al\x1b[2Jice\r\nx", Action: "update", Path: "notes/p"},
		{Agent: "alice", Action: "refused refused update", Path: "notes/p"},
		{Agent: "alice", Action: "Update\u202e", Path: "notes/p"},
		{Agent: "alice", Action: "refused todo_give_back", Path: "todo 1", Detail: "forbidden"},
		{Agent: "bob-2_x", Action: "fix_links", Path: "notes/p"},
		{Agent: "", Action: "brake"},
	} {
		if err := in.store.Log(e); err != nil {
			t.Fatal(err)
		}
	}
	after := in.logLines()
	if len(after) != len(before)+7 {
		t.Fatalf("%d lines before, %d after:\n%q", len(before), len(after), after)
	}
	added := after[len(before):]
	noRawCodes(t, "the new lines", strings.Join(added, "\n"))
	for i, want := range []string{
		`  alice        "refused todo_take\x1b[2J\r\n2026-12-10 09:00  person       approve" "todo 1" ("invalid")`,
		`  "al\x1b[2Jice\r\nx" update "notes/p"`,
		`  alice        "refused refused update" "notes/p"`,
		`  alice        "Update\u202e" "notes/p"`,
		`  alice        refused todo_give_back "todo 1" ("forbidden")`,
		`  bob-2_x      fix_links "notes/p"`,
		`               brake`,
	} {
		if !strings.HasSuffix(added[i], want) {
			t.Errorf("line %d: %q\n   does not end in %q", i+1, added[i], want)
		}
	}
}
