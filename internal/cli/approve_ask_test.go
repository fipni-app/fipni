package cli

import (
	"strconv"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

// approveKinds makes one waiting request of each kind on a fresh install: a
// change to another agent's page, a request to read another agent's secret,
// and a rule pack proposal. Each comes with what "fipni approve" must show
// about it before asking, and a check of whether it was carried out.
func approveKinds(t *testing.T) []struct {
	name  string
	in    install
	id    int64
	shows []string
	done  func() bool
} {
	t.Helper()
	page := newInstall(t)
	if _, err := page.service.Create("alice", core.NewPage{Path: "notes/p", Title: "Plan", Content: "one\ntwo\n"}); err != nil {
		t.Fatal(err)
	}
	two := "one\nTWO\n"
	_, err := page.service.Update("bob", "notes/p", 1, store.Change{Content: &two})
	pageID := waits(t, err)

	secret := newInstall(t)
	if code, _, _ := secret.fipni("en", "secrets", "init"); code != exitOK {
		t.Fatal("secrets init failed")
	}
	secret.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(secret.dir) })
	if _, err := secret.service.CreateSecret("alice", "FAKE_TOKEN", "fake-ask-value"); err != nil {
		t.Fatal(err)
	}
	secretID := waits(t, secret.service.AskSecretAccess("bob", "FAKE_TOKEN"))

	rules := newInstall(t)
	rulesID := waits(t, rules.service.ProposeRules("alice", "made-up-pack", "# Made up\n- First rule.\n", "a made-up reason"))

	return []struct {
		name  string
		in    install
		id    int64
		shows []string
		done  func() bool
	}{
		{"page change", page, pageID, []string{"Asked by:  bob", `change the page "notes/p"`, "    - two\n    + TWO\n"},
			func() bool {
				p, err := page.store.Approval(pageID)
				return err != nil || p.State != store.ApprovalPending
			}},
		{"secret", secret, secretID, []string{"Asked by:  bob", "bob wants to be able to read the value of the secret FAKE_TOKEN, made by alice"},
			func() bool {
				_, err := secret.service.ReadSecret("bob", "FAKE_TOKEN")
				return err == nil
			}},
		{"rule pack", rules, rulesID, []string{"Asked by:  alice", `A new rule pack of yours, "made-up-pack"`, "    + - First rule.\n"},
			func() bool {
				_, err := rules.store.RulePack("made-up-pack")
				return err == nil
			}},
	}
}

func TestApproveShowsTheRequestAndAsksFirst(t *testing.T) {
	for _, typed := range []string{"", "\n", "n\n", "no\n", "N\n", "yes please\n", "s\n", "approve\n", mark, mark + "n\r\n"} {
		for _, k := range approveKinds(t) {
			id := strconv.FormatInt(k.id, 10)
			code, out, errs := k.in.fipniInput(typed, "en", "approve", id)
			if code != exitFailed {
				t.Errorf("%s, typed %q: exit %d, want %d", k.name, typed, code, exitFailed)
			}
			contains(t, k.name+" shown first", out, append([]string{"Request " + id + ": waiting for a person to decide"}, k.shows...)...)
			contains(t, k.name+" asked", errs, "Approve request "+id+"? Type y and press Enter", "Request "+id+" was not approved, and nothing changed")
			if strings.Contains(out, "approved") || strings.Contains(out, "fipni approve "+id+"   or") {
				t.Errorf("%s, typed %q: says it approved, or how to decide:\n%s", k.name, typed, out)
			}
			if k.done() {
				t.Errorf("%s, typed %q: carried out without a yes", k.name, typed)
			}
			if p, err := k.in.store.Approval(k.id); err != nil || p.State != store.ApprovalPending {
				t.Errorf("%s, typed %q: request no longer waits: %v %v", k.name, typed, p.State, err)
			}
		}
	}

	for _, typed := range []string{"y\n", "Y\n", "yes\n", " y \n", mark + "y\r\n"} {
		for _, k := range approveKinds(t) {
			id := strconv.FormatInt(k.id, 10)
			code, out, errs := k.in.fipniInput(typed, "en", "approve", id)
			if code != exitOK {
				t.Errorf("%s, typed %q: exit %d: %s", k.name, typed, code, errs)
			}
			contains(t, k.name+" shown, then done", out, append(k.shows, "Request "+id+" approved")...)
			if strings.Index(out, k.shows[0]) > strings.Index(out, "Request "+id+" approved") {
				t.Errorf("%s: the request is shown after it was approved:\n%s", k.name, out)
			}
			if k.name != "page change" && !k.done() {
				t.Errorf("%s, typed %q: not carried out", k.name, typed)
			}
			if k.name == "page change" {
				if p, _ := k.in.store.Approval(k.id); p.State != store.ApprovalApproved {
					t.Errorf("page change, typed %q: state %s", typed, p.State)
				}
			}
		}
	}
}

func TestApproveHasNoWayToSkipTheQuestion(t *testing.T) {
	for _, k := range approveKinds(t) {
		id := strconv.FormatInt(k.id, 10)
		for _, args := range [][]string{{"--yes", id}, {"-yes", id}, {"-y", id}, {"--force", id}} {
			code, _, _ := k.in.fipniInput("y\n", "en", append([]string{"approve"}, args...)...)
			if code != exitUsage {
				t.Errorf("%s, approve %v: exit %d, want %d", k.name, args, code, exitUsage)
			}
		}
		if k.done() {
			t.Errorf("%s: carried out by an option", k.name)
		}
	}
}

func TestApproveAsksInSpanish(t *testing.T) {
	for _, k := range approveKinds(t) {
		id := strconv.FormatInt(k.id, 10)
		code, _, errs := k.in.fipniInput("n\n", "es", "approve", id)
		if code != exitFailed || k.done() {
			t.Errorf("%s: no en español: exit %d", k.name, code)
		}
		contains(t, k.name+" en español", errs, "¿Aprobar la solicitud "+id+"? Escribe s y pulsa Intro", "La solicitud "+id+" no se aprobó")
		if code, _, errs := k.in.fipniInput("sí\n", "es", "approve", id); code != exitOK {
			t.Errorf("%s: sí en español: exit %d: %s", k.name, code, errs)
		}
	}
}

func TestApproveAsksNothingForARequestThatDoesNotWait(t *testing.T) {
	in := newInstall(t)
	if _, err := in.service.Create("alice", core.NewPage{Path: "notes/p", Title: "Plan", Content: "one\n"}); err != nil {
		t.Fatal(err)
	}
	two := "two\n"
	_, err := in.service.Update("bob", "notes/p", 1, store.Change{Content: &two})
	waits(t, err)
	if code, _, errs := in.fipni("en", "deny", "1"); code != exitOK {
		t.Fatalf("deny: %d %s", code, errs)
	}
	code, out, errs := in.fipniInput("y\n", "en", "approve", "1")
	if code != exitFailed || !strings.Contains(errs, "Request 1 is not waiting for a decision: it is denied") {
		t.Errorf("approve a denied request: %d %q", code, errs)
	}
	if strings.Contains(errs, "Approve request") || out != "" {
		t.Errorf("asked, or showed, for a request that does not wait:\n%s\n%s", out, errs)
	}
}
