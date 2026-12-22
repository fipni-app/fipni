package cli

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

// wantRequest checks where a request stands.
func wantRequest(t *testing.T, in install, id int64, state string) {
	t.Helper()
	p, err := in.store.Approval(id)
	if err != nil {
		t.Fatal(err)
	}
	if p.State != state {
		t.Errorf("request %d is %s, want %s", id, p.State, state)
	}
}

// lastLog returns the newest line of the activity log with that action.
func lastLog(t *testing.T, in install, action string) store.Entry {
	t.Helper()
	entries, err := in.store.Activity("", 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == action {
			return e
		}
	}
	t.Fatalf("no %s in the log", action)
	return store.Entry{}
}

// Removing a secret cancels, in the same step, the requests about it that
// still wait, and says which. A secret made later under the same name is a
// new one: approving an old request about the removed one is refused, and
// nothing is carried out. Requests about other secrets go on waiting.
func TestRemovingASecretCancelsItsWaitingRequests(t *testing.T) {
	in := newInstall(t)
	if code, _, errs := in.fipni("en", "secrets", "init"); code != exitOK {
		t.Fatal(errs)
	}
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	for _, name := range []string{"FAKE_TOKEN", "OTHER_FAKE"} {
		if _, err := in.service.CreateSecret("alice", name, "fake-old-value"); err != nil {
			t.Fatal(err)
		}
	}
	read := waits(t, in.service.AskSecretAccess("bob", "FAKE_TOKEN"))
	change := waits(t, in.service.ChangeSecret("alice", "FAKE_TOKEN", "fake-changed-value"))
	other := waits(t, in.service.AskSecretAccess("bob", "OTHER_FAKE"))

	code, out, errs := in.fipni("en", "secrets", "remove", "FAKE_TOKEN")
	if code != exitOK {
		t.Fatalf("remove: exit %d %s", code, errs)
	}
	contains(t, "remove", out, "Secret FAKE_TOKEN removed.",
		"Cancelled the requests about it that were waiting: #"+strconv.FormatInt(read, 10)+", #"+strconv.FormatInt(change, 10)+".")
	wantRequest(t, in, read, store.ApprovalCancelled)
	wantRequest(t, in, change, store.ApprovalCancelled)
	wantRequest(t, in, other, store.ApprovalPending)
	if e := lastLog(t, in, "remove_secret"); e.Path != "FAKE_TOKEN" ||
		e.Detail != "cancelled waiting requests "+strconv.FormatInt(read, 10)+", "+strconv.FormatInt(change, 10) {
		t.Errorf("log line: %+v", e)
	}

	// The same name again, with a new value.
	if _, err := in.service.CreateSecret("alice", "FAKE_TOKEN", "fake-new-value"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{read, change} {
		code, out, errs := in.fipniInput("y\n", "en", "approve", strconv.FormatInt(id, 10))
		if code == exitOK {
			t.Errorf("approve %d of the removed secret went ahead:\n%s%s", id, out, errs)
		}
		contains(t, "approve", errs, "it is cancelled (by a restore, because its secret or rule pack was removed, because its page was redacted, or because the agent that asked was revoked)")
	}
	if _, err := in.service.ReadSecret("bob", "FAKE_TOKEN"); err == nil {
		t.Error("bob can read the new secret through a request about the removed one")
	}
	if value, err := in.service.ReadSecret("alice", "FAKE_TOKEN"); err != nil || value != "fake-new-value" {
		t.Errorf("the new secret was changed: %q %v", value, err)
	}

	// With nothing waiting about it, remove says only what it always said,
	// and its log line has no detail.
	code, out, _ = in.fipni("en", "secrets", "remove", "FAKE_TOKEN")
	if code != exitOK || strings.Contains(out, "Cancelled") {
		t.Errorf("remove with nothing waiting: exit %d\n%s", code, out)
	}
	if e := lastLog(t, in, "remove_secret"); e.Detail != "" {
		t.Errorf("log line with nothing cancelled: %+v", e)
	}
	// The request about the other secret was left alone, and still works.
	if code, _, errs := in.fipniInput("y\n", "en", "approve", strconv.FormatInt(other, 10)); code != exitOK {
		t.Errorf("approve of the other secret's request: %s", errs)
	}
}

// Removing a rule pack cancels the proposals about it that still wait, and
// says which, in the person's language. A proposal for the removed pack
// cannot then replace a new pack of the same name. Proposals about other
// packs go on waiting.
func TestRemovingARulePackCancelsItsWaitingProposals(t *testing.T) {
	in := newInstall(t)
	if code, _, errs := in.fipniInput("Write dates as YYYY-MM-DD.\n", "en", "rules", "set", "house"); code != exitOK {
		t.Fatal(errs)
	}
	proposal := waits(t, in.service.ProposeRules("bob", "house", "Write dates as DD/MM/YYYY.\n", "a made-up reason"))
	other := waits(t, in.service.ProposeRules("bob", "garden", "Water on Mondays.\n", "a made-up reason"))

	code, out, errs := in.fipni("es", "rules", "remove", "house")
	if code != exitOK {
		t.Fatalf("remove: exit %d %s", code, errs)
	}
	contains(t, "remove", out, `Paquete de reglas "house" borrado`,
		"Se cancelaron las solicitudes sobre él que esperaban: #"+strconv.FormatInt(proposal, 10)+".")
	wantRequest(t, in, proposal, store.ApprovalCancelled)
	wantRequest(t, in, other, store.ApprovalPending)
	if e := lastLog(t, in, "rules_remove"); e.Path != "house" ||
		e.Detail != "cancelled waiting requests "+strconv.FormatInt(proposal, 10) {
		t.Errorf("log line: %+v", e)
	}

	// A new pack of the same name, on for every agent.
	in.fipniInput("Never trash a page without asking.\n", "en", "rules", "set", "house")
	in.fipni("en", "rules", "on", "house")
	code, out, errs = in.fipniInput("s\n", "es", "approve", strconv.FormatInt(proposal, 10))
	if code == exitOK {
		t.Errorf("approve of the removed pack's proposal went ahead:\n%s%s", out, errs)
	}
	contains(t, "approve", errs, "está cancelada (por una restauración, porque se borró su secreto o su paquete de reglas, porque se tachó algo de su página, o porque se revocó al agente que la hizo)")
	if pack, err := in.store.RulePack("house"); err != nil || pack.Text != "Never trash a page without asking.\n" {
		t.Errorf("the new pack was changed: %q %v", pack.Text, err)
	}
	// The proposal about the other pack was left alone, and still works.
	if code, _, errs := in.fipniInput("y\n", "en", "approve", strconv.FormatInt(other, 10)); code != exitOK {
		t.Errorf("approve of the other pack's proposal: %s", errs)
	}
}

// Revoking an agent cancels its own requests that still wait, and says which, in
// both languages. Another agent's go on waiting, and with none waiting nothing is
// said of them.
func TestRevokingAnAgentCancelsItsWaitingRequests(t *testing.T) {
	in := newInstall(t)
	first := waits(t, in.service.ProposeRules("alice", "mine", "Made-up rules.\n", "a made-up reason"))
	second := waits(t, in.service.ProposeRules("alice", "more", "Made-up rules.\n", "a made-up reason"))
	other := waits(t, in.service.ProposeRules("bob", "bobs", "Made-up rules.\n", "a made-up reason"))

	code, out, errs := in.fipni("en", "revoke", "alice")
	if code != exitOK {
		t.Fatal(errs)
	}
	contains(t, "revoke", out, "alice no longer has access.", "Cancelled its requests that were waiting: #1, #2.")
	wantRequest(t, in, first, store.ApprovalCancelled)
	wantRequest(t, in, second, store.ApprovalCancelled)
	wantRequest(t, in, other, store.ApprovalPending)
	if e := lastLog(t, in, "revoke"); e.Agent != store.Person || e.Detail != "alice, cancelled waiting requests 1, 2" {
		t.Errorf("log: %+v", e)
	}
	code, _, _ = in.fipni("en", "approve", strconv.FormatInt(first, 10))
	if _, err := in.store.RulePack("mine"); code == exitOK || err == nil {
		t.Errorf("its request was still approved: exit %d", code)
	}

	code, out, errs = in.fipni("es", "revoke", "bob")
	if code != exitOK {
		t.Fatal(errs)
	}
	contains(t, "revoke, en español", out, "Se cancelaron sus solicitudes que esperaban: #3.")
	if _, _, err := core.Invite(in.store.Access, store.Person, "carol", time.Hour, false, core.AllRights); err != nil {
		t.Fatal(err)
	}
	if _, out, _ = in.fipni("en", "revoke", "carol"); strings.Contains(out, "waiting") {
		t.Errorf("with nothing waiting: %q", out)
	}
	if e := lastLog(t, in, "revoke"); e.Detail != "carol" {
		t.Errorf("log, with nothing waiting: %+v", e)
	}
}
