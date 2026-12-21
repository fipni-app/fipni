package cli

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// install is a data folder with a running core, as when the server runs.
type install struct {
	t       *testing.T
	dir     string
	store   *store.Store
	service *core.Service
}

func newInstall(t *testing.T, change ...func(*config.Config)) install {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	settings := config.Default()
	for _, c := range change {
		c(&settings)
	}
	in := install{t, dir, s, core.New(s, settings)}
	for _, name := range []string{"alice", "bob"} {
		code, _, err := core.Invite(s.Access, store.Person, name, time.Hour, false, core.AllRights)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := in.service.Join(code); err != nil {
			t.Fatal(err)
		}
	}
	return in
}

// fipni runs a command on the install, in a language.
func (in install) fipni(lang string, args ...string) (code int, stdout, stderr string) {
	in.t.Helper()
	getenv := func(key string) string {
		switch key {
		case "FIPNI_LANG":
			return lang
		case "FIPNI_DATA":
			return in.dir
		}
		return ""
	}
	var out, errs bytes.Buffer
	code = Run(context.Background(), args, getenv, strings.NewReader(""), &out, &errs)
	return code, out.String(), errs.String()
}

// fipniInput runs a command with something typed in, as a person would.
func (in install) fipniInput(typed, lang string, args ...string) (code int, stdout, stderr string) {
	in.t.Helper()
	getenv := func(key string) string {
		switch key {
		case "FIPNI_LANG":
			return lang
		case "FIPNI_DATA":
			return in.dir
		}
		return ""
	}
	var out, errs bytes.Buffer
	code = Run(context.Background(), args, getenv, strings.NewReader(typed), &out, &errs)
	return code, out.String(), errs.String()
}

// suggested returns the command a dry run tells the person to type, split as
// a shell would (it may quote a time), without the leading "fipni". The tests
// then run it: a suggestion the program would refuse is a bug.
func suggested(t *testing.T, out string) []string {
	t.Helper()
	_, after, found := strings.Cut(out, "To do it: fipni ")
	line, _, _ := strings.Cut(after, "\n")
	if !found || line == "" {
		t.Fatalf("no suggested command in:\n%s", out)
	}
	var args []string
	for i, part := range strings.Split(line, `"`) {
		if i%2 == 1 {
			args = append(args, part) // inside quotes: one argument
		} else {
			args = append(args, strings.Fields(part)...)
		}
	}
	return args
}

// waits makes a change that has to wait, and returns its request number.
func waits(t *testing.T, err error) int64 {
	t.Helper()
	var needed *core.ApprovalNeeded
	if !errors.As(err, &needed) {
		t.Fatalf("expected a change waiting for approval, got %v", err)
	}
	return needed.Request.ID
}

func contains(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%s does not contain %q:\n%s", what, want, got)
		}
	}
}

func TestApproveFromTheCommandLine(t *testing.T) {
	in := newInstall(t)
	if _, err := in.service.Create("alice", core.NewPage{Path: "notes/p", Title: "Plan", Content: "one\ntwo\nthree\n"}); err != nil {
		t.Fatal(err)
	}
	two := "one\nTWO\nthree\n"
	_, err := in.service.Update("bob", "notes/p", 1, store.Change{Content: &two})
	id := waits(t, err)

	code, out, _ := in.fipni("en", "approvals")
	if code != exitOK {
		t.Fatalf("approvals: exit %d", code)
	}
	contains(t, "approvals", out, `#1  bob wants to change the page "notes/p" (revision 1): waiting for a person to decide`,
		"fipni show NUMBER")

	code, out, _ = in.fipni("en", "show", "1")
	if code != exitOK {
		t.Fatalf("show: exit %d", code)
	}
	contains(t, "show", out, "Request 1: waiting for a person to decide", "Asked by:  bob",
		`change the page "notes/p", starting from its revision 1`, "the page belongs to another agent",
		"    - two\n    + TWO\n", "      one\n", "fipni approve 1   or   fipni deny 1")
	if strings.Contains(out, "Note: the page has changed") {
		t.Error("a current request is shown as out of date")
	}

	code, out, _ = in.fipniInput("y\n", "en", "approve", "#1")
	if code != exitOK {
		t.Fatalf("approve: exit %d", code)
	}
	contains(t, "approve", out, `Request 1 approved: bob can now change the page "notes/p"`)

	// A decision is final.
	for _, again := range []string{"approve", "deny"} {
		code, _, errs := in.fipni("en", again, "1")
		if code != exitFailed {
			t.Errorf("%s again: exit %d", again, code)
		}
		contains(t, again+" again", errs, "Request 1 is not waiting for a decision: it is approved, ready to apply.")
	}

	// The approval is real: the agent can now apply it.
	got, err := in.service.ApplyApproval("bob", id)
	if err != nil || got.Content != two {
		t.Fatalf("apply after fipni approve: %+v %v", got.Page, err)
	}
	_, out, _ = in.fipni("en", "approvals")
	contains(t, "approvals after", out, "No approval requests are waiting.")
	_, out, _ = in.fipni("en", "approvals", "--all")
	contains(t, "approvals --all", out, "#1  bob", "already applied")
	_, out, _ = in.fipni("en", "show", "1")
	contains(t, "show after", out, "Request 1: already applied", "no longer kept")

	// Denying.
	three := "denied text"
	_, err = in.service.Update("bob", "notes/p", 2, store.Change{Content: &three})
	denied := waits(t, err)
	if code, out, _ := in.fipni("en", "deny", "2"); code != exitOK || !strings.Contains(out, "Request 2 denied. Nothing will change.") {
		t.Errorf("deny: %d %q", code, out)
	}
	if _, err := in.service.ApplyApproval("bob", denied); !errors.Is(err, store.ErrNotApproved) {
		t.Errorf("a denied request was applied: %v", err)
	}

	// Mistakes in the number.
	for _, args := range [][]string{{"show", "abc"}, {"approve", "0"}, {"deny", "-1"}, {"approve"}, {"show", "1", "2"}} {
		if code, _, _ := in.fipni("en", args...); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
	if code, _, errs := in.fipniInput("y\n", "en", "approve", "99"); code != exitFailed || !strings.Contains(errs, "no such approval request") {
		t.Errorf("approve 99: %d %q", code, errs)
	}

	// The person's decisions are in the log.
	_, out, _ = in.fipni("en", "log")
	contains(t, "log", out, "bob          ask_approval \"notes/p\" r1 (\"1\")", "person       approve \"notes/p\" r1 (\"1\")",
		"bob          update \"notes/p\" r2 (\"approval 1\")", "person       deny \"notes/p\" r2 (\"2\")")
}

// An agent cannot hide, erase or reorder what the person reads.
func TestShowRevealsHiddenCharacters(t *testing.T) {
	in := newInstall(t)
	if _, err := in.service.Create("alice", core.NewPage{Path: "p", Title: "T", Content: "safe\n"}); err != nil {
		t.Fatal(err)
	}
	// An escape code that would erase the line, a carriage return that would
	// write over it, text shown backwards, and a character of no width.
	sneaky := "safe\nrm -rf \x1b[2K\rlooks harmless\nabc\u202edcba\nzero\u200bwidth\n"
	title := "Title \u202e reversed"
	_, err := in.service.Update("bob", "p", 1, store.Change{Content: &sneaky, Title: &title})
	waits(t, err)
	_, out, _ := in.fipni("en", "show", "1")
	contains(t, "show", out, `rm -rf \u001b[2K\u000dlooks harmless`, `abc\u202edcba`, `zero\u200bwidth`, `"Title \u202e reversed"`)
	for _, raw := range []string{"\x1b", "\r", "\u202e", "\u200b"} {
		if strings.Contains(out, raw) {
			t.Errorf("show printed %q as it is", raw)
		}
	}
}

func TestShowEveryKindOfRequest(t *testing.T) {
	in := newInstall(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalAllChanges })

	_, err := in.service.Create("alice", core.NewPage{Path: "new", Title: "Fresh", Content: "line 1\nline 2", Tags: []string{"Ideas"},
		BackupOwner: "bob"})
	create := waits(t, err)
	_, out, _ := in.fipni("en", "show", "1")
	contains(t, "create", out, `create the page "new"`, "A new page, owned by alice; backup owner: bob.", `Title: "Fresh"`,
		"Tags: ideas", "    + line 1\n    + line 2\n", "approval_for: all_changes")

	in.fipniInput("y\n", "en", "approve", "1")
	page, err := in.service.ApplyApproval("alice", create)
	if err != nil {
		t.Fatal(err)
	}

	title, tags, owner := "Renamed", []string{}, ""
	_, err = in.service.Update("alice", "new", 1, store.Change{Title: &title, Tags: &tags, BackupOwner: &owner})
	waits(t, err)
	_, out, _ = in.fipni("en", "show", "2")
	contains(t, "update", out, `Title: "Fresh" -> "Renamed"`, "Tags: ideas -> (none)", "Backup owner: bob -> (none)")
	if strings.Contains(out, "Text (") {
		t.Error("text shown as changed")
	}

	same := "line 1\nline 2"
	_, err = in.service.Update("alice", "new", 1, store.Change{Content: &same})
	waits(t, err)
	_, out, _ = in.fipni("en", "show", "3")
	contains(t, "no change", out, "Nothing would change")

	_, err = in.service.Delete("alice", "new", 1)
	trash := waits(t, err)
	_, out, _ = in.fipni("en", "show", "4")
	contains(t, "delete", out, `move to the trash the page "new"`, "The page goes to the trash")
	if strings.Contains(out, "Note:") {
		t.Error("a current request is shown as out of date")
	}
	in.fipniInput("y\n", "en", "approve", "4")
	if _, err := in.service.ApplyApproval("alice", trash); err != nil {
		t.Fatal(err)
	}

	_, err = in.service.Restore("alice", page.ID, "elsewhere")
	waits(t, err)
	_, out, _ = in.fipni("en", "show", "5")
	contains(t, "restore", out, `bring back from the trash the page "new"`, `comes back from the trash, at "elsewhere"`)
	if strings.Contains(out, "Note:") {
		t.Error("a current restore is shown as out of date")
	}

	// Requests 2 and 3 were for revision 1 of a page that has since gone to the
	// trash: the person is told applying them would be refused, before and
	// after approving.
	_, out, _ = in.fipni("en", "show", "2")
	contains(t, "stale", out, "Note: the page has changed since the agent asked")
	_, out, _ = in.fipniInput("y\n", "en", "approve", "2")
	contains(t, "approve stale", out, "Note: the page has changed since the agent asked")

	// In Spanish too.
	_, out, _ = in.fipni("es", "show", "5")
	contains(t, "Spanish", out, "Solicitud 5: esperando la decisión de una persona", "recuperar de la papelera la página")

}

// Sources show in full, with anything an agent could hide made visible.
func TestShowSources(t *testing.T) {
	in := newInstall(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalAllChanges })
	_, err := in.service.Create("alice", core.NewPage{Path: "p", Title: "T",
		Sources: []store.Source{{From: "a book", Checked: "2026-12-01"}, {From: "evil\u202eetxt"}}})
	create := waits(t, err)
	_, out, _ := in.fipni("en", "show", "1")
	contains(t, "new", out, "  Sources:\n    + a book (checked 2026-12-01)\n    + evil\\u202eetxt\n")
	in.fipniInput("y\n", "en", "approve", "1")
	if _, err := in.service.ApplyApproval("alice", create); err != nil {
		t.Fatal(err)
	}
	_, err = in.service.Update("alice", "p", 1, store.Change{Sources: &[]store.Source{}})
	waits(t, err)
	_, out, _ = in.fipni("es", "show", "2")
	contains(t, "removed", out, "  Fuentes:\n    - a book (comprobada el 2026-12-01)\n    - evil\\u202eetxt\n    + (ninguno)\n")
	// The same sources are no change.
	same := []store.Source{{From: "a book", Checked: "2026-12-01"}, {From: "evil\u202eetxt"}}
	_, err = in.service.Update("alice", "p", 1, store.Change{Sources: &same})
	waits(t, err)
	_, out, _ = in.fipni("en", "show", "3")
	contains(t, "same", out, "Nothing would change")
}

// A quote shows under its source, so a person sees which words come or go (M14).
func TestShowQuotes(t *testing.T) {
	in := newInstall(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalAllChanges })
	_, err := in.service.Create("alice", core.NewPage{Path: "p", Title: "T",
		Sources: []store.Source{{From: "a book", Checked: "2026-12-01", Quote: "evil\u202eetxt"}, {From: "no words"}}})
	create := waits(t, err)
	_, out, _ := in.fipni("en", "show", "1")
	contains(t, "new", out, "  Sources:\n    + a book (checked 2026-12-01)\n    +   quote: \"evil\\u202eetxt\"\n    + no words\n")
	in.fipniInput("y\n", "en", "approve", "1")
	if _, err := in.service.ApplyApproval("alice", create); err != nil {
		t.Fatal(err)
	}
	// Only the quote is different: that is a change too.
	_, err = in.service.Update("alice", "p", 1, store.Change{Sources: &[]store.Source{{From: "a book", Checked: "2026-12-01"}, {From: "no words"}}})
	waits(t, err)
	_, out, _ = in.fipni("es", "show", "2")
	contains(t, "dropped", out, "    - a book (comprobada el 2026-12-01)\n    -   cita: \"evil\\u202eetxt\"\n    - no words\n    + a book (comprobada el 2026-12-01)\n    + no words\n")
}

// A move says where to, and is out of date once the page moves on.
func TestShowAMove(t *testing.T) {
	in := newInstall(t)
	if _, err := in.service.Create("alice", core.NewPage{Path: "mine", Title: "T"}); err != nil {
		t.Fatal(err)
	}
	_, err := in.service.Move("bob", "mine", 1, "theirs/now")
	waits(t, err)
	_, out, _ := in.fipni("en", "show", "1")
	contains(t, "move", out, `move the page "mine", starting from its revision 1`, `The page moves to "theirs/now". Its old path keeps leading to it.`)
	if strings.Contains(out, "Note:") {
		t.Error("a current move is shown as out of date")
	}
	if _, err := in.service.Move("alice", "mine", 1, "elsewhere/mine"); err != nil {
		t.Fatal(err)
	}
	_, out, _ = in.fipni("es", "show", "1")
	contains(t, "move stale, Spanish", out, `mover la página "mine"`, `La página se mueve a "theirs/now"`, "Nota: la página ha cambiado")
}

func TestDiff(t *testing.T) {
	render := func(lines []diffLine) string {
		var b strings.Builder
		for _, l := range lines {
			b.WriteString(string(l.kind) + l.text + "|")
		}
		return b.String()
	}
	for _, tc := range []struct{ before, after, want string }{
		{"", "", ""},
		{"", "a\nb", "+a|+b|"},
		{"a\nb", "", "-a|-b|"},
		{"a\nb\nc", "a\nB\nc", " a|-b|+B| c|"},
		{"a\nb\nc\nd", "a\nc\nd\ne", " a|-b| c| d|+e|"},
		{"x\n", "x", " x|-|"}, // even the final line break counts
		{"same", "same", " same|"},
	} {
		if got := render(diffLines(tc.before, tc.after)); got != tc.want {
			t.Errorf("%q -> %q: got %s, want %s", tc.before, tc.after, got, tc.want)
		}
	}

	// Too big to compare closely: still every line, removed then added.
	var before, after []string
	for i := range 3000 {
		before = append(before, "old "+string(rune('a'+i%26)))
		after = append(after, "new "+string(rune('a'+i%26)))
	}
	big := diffLines("top\n"+strings.Join(before, "\n"), "top\n"+strings.Join(after, "\n"))
	if len(big) != 6001 || big[0].kind != ' ' || big[1].kind != '-' || big[3001].kind != '+' {
		t.Errorf("big comparison: %d lines", len(big))
	}

	// Long unchanged stretches are folded, keeping three lines around a change.
	var long []string
	for i := range 20 {
		long = append(long, "line "+string(rune('a'+i)))
	}
	changed := append(append([]string{}, long[:10]...), append([]string{"NEW"}, long[11:]...)...)
	var out bytes.Buffer
	e := env{text: i18n.New("en"), stdout: &out}
	e.printDiff(diffLines(strings.Join(long, "\n"), strings.Join(changed, "\n")))
	want := "      ... 7 unchanged lines ...\n      line h\n      line i\n      line j\n    - line k\n    + NEW\n" +
		"      line l\n      line m\n      line n\n      ... 6 unchanged lines ...\n"
	if out.String() != want {
		t.Errorf("folded:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestVisible(t *testing.T) {
	for in, want := range map[string]string{
		"plain text, ñ and 日本": "plain text, ñ and 日本",
		"tab\there":            "tab\there",
		"\x1b[31mred":          `\u001b[31mred`,
		"a\u2028b\u2029c":      `a\u2028b\u2029c`,
		"\u202ereversed":       `\u202ereversed`,
		"\ue000private":        `\ue000private`,
	} {
		if got := visible(in); got != want {
			t.Errorf("visible(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStopAndResumeFromTheCommandLine(t *testing.T) {
	in := newInstall(t)
	if code, out, _ := in.fipni("en", "stop"); code != exitOK || !strings.Contains(out, "Fipni is stopped: every agent is refused") {
		t.Errorf("stop: %d %q", code, out)
	}
	if _, on, _ := in.store.StoppedFor("alice"); !on {
		t.Fatal("fipni stop did not stop alice")
	}
	_, out, _ := in.fipni("en", "stop")
	contains(t, "stop again", out, "Fipni was already stopped", "(by person)")
	_, out, _ = in.fipni("en", "agents")
	contains(t, "agents", out, "Fipni is STOPPED since")

	_, out, _ = in.fipni("en", "resume")
	contains(t, "resume", out, "Fipni is running again")
	if _, on, _ := in.store.StoppedFor("alice"); on {
		t.Error("fipni resume did not let alice back in")
	}
	_, out, _ = in.fipni("en", "resume")
	contains(t, "resume again", out, "Fipni is not stopped.")

	// An agent the brake paused.
	if _, _, err := in.store.Stop("bob", store.Brake); err != nil {
		t.Fatal(err)
	}
	_, out, _ = in.fipni("en", "agents")
	contains(t, "agents", out, "PAUSED by the runaway brake", "fipni resume --agent bob")
	_, out, _ = in.fipni("en", "resume")
	contains(t, "resume without a name", out, "Fipni is not stopped.")
	if _, on, _ := in.store.StoppedFor("bob"); !on {
		t.Error("resuming the kill switch released the brake")
	}
	_, out, _ = in.fipni("en", "resume", "--agent", "bob")
	contains(t, "resume bob", out, "bob can work again.")
	_, out, _ = in.fipni("en", "resume", "--agent", "bob")
	contains(t, "resume bob again", out, "bob is not paused.")
	_, out, _ = in.fipni("es", "stop")
	contains(t, "Spanish", out, "Fipni está detenido")

	_, out, _ = in.fipni("en", "log")
	contains(t, "log", out, "person       stop", "person       resume", "bob          brake", "person       resume (\"bob\")")
}

func TestUndoFromTheCommandLine(t *testing.T) {
	in := newInstall(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalNothing })
	if _, err := in.service.Create("alice", core.NewPage{Path: "notes/p", Title: "T", Content: "alice's"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	bobs := "bob's"
	if _, err := in.service.Update("bob", "notes/p", 1, store.Change{Content: &bobs}); err != nil {
		t.Fatal(err)
	}
	if _, err := in.service.Move("bob", "notes/p", 2, "notes/q"); err != nil {
		t.Fatal(err)
	}

	code, out, _ := in.fipni("en", "undo", "--since", "1h", "bob")
	if code != exitOK {
		t.Fatalf("dry run: exit %d", code)
	}
	contains(t, "dry run", out, "Undoing bob's changes since", "would do this:", `"notes/q"`, "back to revision 1",
		`back to the path "notes/p"`, "Nothing has been changed yet. To do it: fipni undo --since ")
	// The suggested command is one the program takes. Without --yes (no server
	// answers in this test), it must show the same plan.
	again := slices.DeleteFunc(suggested(t, out), func(a string) bool { return a == "--yes" })
	if code, repeat, errs := in.fipni("en", again...); code != exitOK || repeat != out {
		t.Errorf("the suggested command %q: exit %d %q\n%s", again, code, errs, repeat)
	}
	if p, _ := in.service.Read("alice", "notes/q"); p.Content != bobs || p.MovedFrom != "" {
		t.Fatal("the dry run changed the page")
	}
	_, out, _ = in.fipni("en", "undo", "--since", "1h", "carol")
	contains(t, "nothing", out, "carol changed no pages since")

	for _, bad := range [][]string{{"undo", "bob"}, {"undo", "--since", "soon", "bob"}, {"undo", "--since", "-2h", "bob"},
		{"undo", "--since", "1h", "Not A Name"}, {"undo", "--since", "1h"}} {
		if code, _, errs := in.fipni("en", bad...); code != exitUsage || (len(bad) == 4 && !strings.Contains(errs, "Usage: fipni undo")) {
			t.Errorf("%v: exit %d %q", bad, code, errs)
		}
	}

	// With no server running, fipni undo does it itself.
	in.store.Close()
	code, out, errs := in.fipni("en", "undo", "--since", "1h", "--yes", "bob")
	if code != exitOK {
		t.Fatalf("undo --yes: exit %d %s", code, errs)
	}
	contains(t, "undo --yes", out, "Undoing bob's changes since", `done: back to revision 1, then back to the path "notes/p"`)
	s, err := store.Open(in.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if p, err := s.Get("notes/p"); err != nil || p.Content != "alice's" || p.UpdatedBy != store.Person {
		t.Errorf("after undo: %+v %v", p, err)
	}
}

// The command a dry run of undo suggests must undo exactly what the dry run
// showed. It once printed the time to the minute only, so after "--since" with
// seconds it named an earlier time: an agent's page made in that minute, which
// the dry run left alone, would go to the trash (found at M8 step 9).
func TestUndoSuggestsTheExactTime(t *testing.T) {
	in := newInstall(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalNothing })
	if _, err := in.service.Create("bob", core.NewPage{Path: "notes/a", Title: "A", Content: "first"}); err != nil {
		t.Fatal(err)
	}
	// The undo starts at the next whole second after the page was made, and
	// bob changes it after that. Undo goes by the activity log's time, which
	// is stamped once the page is saved, a little after the page's own
	// Created: so "since" comes from the log, or a slow save could put the
	// two on either side of a second.
	log, err := in.store.Activity("bob", 1)
	if err != nil || len(log) != 1 || log[0].Action != "create" {
		t.Fatalf("the log: %+v %v", log, err)
	}
	since := log[0].At.Truncate(time.Second).Add(time.Second)
	time.Sleep(time.Until(since) + 10*time.Millisecond)
	second := "second"
	if _, err := in.service.Update("bob", "notes/a", 1, store.Change{Content: &second}); err != nil {
		t.Fatal(err)
	}

	code, out, errs := in.fipni("en", "undo", "--since", since.Local().Format("2006-01-02 15:04:05"), "bob")
	if code != exitOK {
		t.Fatalf("dry run: exit %d %s", code, errs)
	}
	contains(t, "dry run", out, "since "+since.Local().Format(sinceLayout), `"notes/a"`, "back to revision 1")
	if strings.Contains(out, "trash") {
		t.Fatalf("the dry run would trash a page made before the time given:\n%s", out)
	}
	again := slices.DeleteFunc(suggested(t, out), func(a string) bool { return a == "--yes" })
	if code, repeat, errs := in.fipni("en", again...); code != exitOK || repeat != out {
		t.Fatalf("the suggested command %q does something else: exit %d %q\n%s", again, code, errs, repeat)
	}

	// Doing it, as suggested, with no server running.
	in.store.Close()
	code, out, errs = in.fipni("en", suggested(t, out)...)
	if code != exitOK || strings.Contains(out, "trash") {
		t.Fatalf("undo --yes as suggested: exit %d %s\n%s", code, errs, out)
	}
	s, err := store.Open(in.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if p, err := s.Get("notes/a"); err != nil || p.Content != "first" {
		t.Errorf("after undo: %+v %v", p, err)
	}
}

// Undo's time reads back as the same moment it was printed from, whatever
// was typed: fractions of a second ("2h"), seconds, another time zone.
func TestUndoTimeReadsBackExactly(t *testing.T) {
	now := time.Date(2026, 12, 2, 8, 54, 45, 987654321, time.Local)
	for _, typed := range []string{"2h", "90s", "2026-12-01 14:30", "2026-12-01 14:30:45", "2026-12-01 14:30:45.5", "2026-12-01T14:30:45.9-05:00", "2026-12-01"} {
		since, err := parseSince(typed, now)
		if err != nil {
			t.Fatalf("%q: %v", typed, err)
		}
		back, err := parseSince(exactly(since), now)
		if err != nil || !back.Equal(since) {
			t.Errorf("%q: shown as %q, read back as %v, not %v (%v)", typed, exactly(since), back, since, err)
		}
	}
	// Printed on one computer's clock and read on a clock elsewhere (or after
	// the clocks went back): the same moment.
	when := time.Date(2026, 11, 1, 1, 30, 45, 0, time.FixedZone("here", -4*3600))
	saved := time.Local
	time.Local = time.FixedZone("here", -4*3600)
	shown := exactly(when)
	time.Local = time.FixedZone("elsewhere", 3*3600)
	back, err := parseSince(shown, now)
	time.Local = saved
	if err != nil || !back.Equal(when) {
		t.Errorf("shown as %q, read back elsewhere as %v, not %v (%v)", shown, back, when, err)
	}
}

// With the default setting, an agent that wants to bring another agent's page
// back from the trash has to ask. The person sees the request like any other,
// and after "fipni approve" the agent applies it.
func TestBringingBackAnotherAgentsPageFromTheCommandLine(t *testing.T) {
	in := newInstall(t)
	page, err := in.service.Create("alice", core.NewPage{Path: "notes/p", Title: "Plan", Content: "alice's plan"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.service.Delete("alice", "notes/p", 1); err != nil {
		t.Fatal(err)
	}
	_, err = in.service.Restore("bob", page.ID, "")
	id := waits(t, err)

	_, out, _ := in.fipni("en", "approvals")
	contains(t, "approvals", out, `#1  bob wants to bring back from the trash the page "notes/p" (revision 1): waiting for a person to decide`)
	_, out, _ = in.fipni("en", "show", "1")
	contains(t, "show", out, "Asked by:  bob", `bring back from the trash the page "notes/p"`, "the page belongs to another agent",
		`comes back from the trash, at "notes/p"`, "fipni approve 1   or   fipni deny 1")
	if strings.Contains(out, "Note:") {
		t.Error("a current request is shown as out of date")
	}
	if _, err := in.service.Read("alice", "notes/p"); err == nil {
		t.Fatal("the page is back before the person approved")
	}

	if code, _, errs := in.fipniInput("y\n", "en", "approve", "1"); code != exitOK {
		t.Fatalf("approve: exit %d: %s", code, errs)
	}
	back, err := in.service.ApplyApproval("bob", id)
	if err != nil || back.ID != page.ID || back.Path != "notes/p" || back.Content != "alice's plan" || back.Owner != "alice" {
		t.Errorf("applied: %+v %v", back.Page, err)
	}
	_, out, _ = in.fipni("en", "log")
	contains(t, "log", out, `bob          ask_approval "notes/p" r1 ("1")`, `person       approve "notes/p" r1 ("1")`,
		`bob          restore_page "notes/p" r1 ("approval 1")`)
}
