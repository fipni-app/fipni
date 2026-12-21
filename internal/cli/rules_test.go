package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

func (in install) rulesOf(who string) string {
	in.t.Helper()
	rules, err := core.RulesFor(in.store.Access, who, "en")
	if err != nil {
		in.t.Fatal(err)
	}
	var names []string
	for _, r := range rules {
		names = append(names, r.Name)
	}
	return strings.Join(names, " ")
}

// The person's whole round: list, read, turn on and off, write their own,
// remove it. Agents see each change at once.
func TestRulesCommand(t *testing.T) {
	in := newInstall(t)
	code, out, errs := in.fipni("en", "rules")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "list", out, "They are not locks", "basics       built in, ", "careful      built in, ", "cleanup      built in, ", "handoffs     built in, ",
		": off", "To read one: fipni rules show NAME")
	if strings.Contains(out, "on for") {
		t.Errorf("something is on from the start:\n%s", out)
	}

	if code, out, _ := in.fipni("en", "rules", "show", "careful"); code != exitOK || !strings.Contains(out, `Rule pack "careful" (built in):`) ||
		!strings.Contains(out, "  | # Careful") {
		t.Errorf("show: %d\n%s", code, out)
	}
	if _, out, _ := in.fipni("es", "rules", "show", "careful"); !strings.Contains(out, "  | # Con cuidado") {
		t.Errorf("show in Spanish:\n%s", out)
	}

	// Options go before the name, as everywhere; the word may come first.
	if code, out, errs := in.fipni("en", "rules", "on", "--agent", "bob", "careful"); code != exitOK ||
		!strings.Contains(out, `Rule pack "careful" is now on for bob.`) {
		t.Fatalf("on: %d %q %q", code, out, errs)
	}
	if _, out, _ := in.fipni("en", "rules", "on", "--agent", "bob", "careful"); !strings.Contains(out, "was already on for bob. Nothing changed.") {
		t.Errorf("on twice:\n%s", out)
	}
	if code, _, _ := in.fipni("en", "rules", "on", "handoffs"); code != exitOK {
		t.Fatal("on for everyone")
	}
	if got := in.rulesOf("bob"); got != "handoffs careful" {
		t.Errorf("bob gets: %s", got)
	}
	if got := in.rulesOf("alice"); got != "handoffs" {
		t.Errorf("alice gets: %s", got)
	}
	_, out, _ = in.fipni("en", "rules")
	contains(t, "list after on", out, "on for bob", "on for every agent")

	// Turning off for one agent says when it is still on for every agent.
	if code, _, _ := in.fipni("en", "rules", "on", "--agent", "bob", "handoffs"); code != exitOK {
		t.Fatal("on for bob too")
	}
	_, out, _ = in.fipni("en", "rules", "off", "--agent", "bob", "handoffs")
	contains(t, "off", out, `Rule pack "handoffs" is now off for bob.`, `Note: "handoffs" is still on for every agent.`)
	if got := in.rulesOf("bob"); got != "handoffs careful" {
		t.Errorf("bob still gets it from every agent: %s", got)
	}
	in.fipni("en", "rules", "off", "handoffs")
	if got := in.rulesOf("alice"); got != "" {
		t.Errorf("alice after off: %s", got)
	}
	if code, _, errs := in.fipni("en", "rules", "off", "handoffs"); code != exitFailed || !strings.Contains(errs, "not on") {
		t.Errorf("off twice: %d %q", code, errs)
	}

	// A pack of the person's own, read from standard input.
	code, out, errs = in.fipniInput("# House\n- Answer briefly.\n", "en", "rules", "set", "house")
	if code != exitOK {
		t.Fatalf("set: %d %q", code, errs)
	}
	contains(t, "set", out, `Saved your rule pack "house" (version 1, 26 bytes).`, "It is not on for anyone yet. To turn it on: fipni rules on [--agent NAME] house")
	in.fipni("en", "rules", "on", "house")
	_, out, _ = in.fipniInput("# House\n- Answer at length.\n", "en", "rules", "set", "house")
	contains(t, "set again", out, "(version 2,", "It is on for every agent; agents get the new text")
	if rules, _ := core.RulesFor(in.store.Access, "alice", "en"); len(rules) != 1 || !strings.Contains(rules[0].Text, "at length") {
		t.Errorf("alice: %+v", rules)
	}
	_, out, _ = in.fipni("en", "rules")
	contains(t, "list with own", out, "house        yours, 28 bytes: on for every agent")
	if code, out, _ := in.fipni("en", "rules", "remove", "house"); code != exitOK || !strings.Contains(out, `"house" removed, and turned off for everyone`) {
		t.Errorf("remove: %d %s", code, out)
	}
	if got := in.rulesOf("alice"); got != "" {
		t.Errorf("alice after remove: %s", got)
	}
}

func TestRulesCommandRefusals(t *testing.T) {
	in := newInstall(t)
	for _, args := range [][]string{
		{"rules", "show"}, {"rules", "on"}, {"rules", "on", "a", "b"}, {"rules", "nope"},
		{"rules", "show", "--agent", "bob", "basics"}, {"rules", "set", "--agent", "bob", "x"}, {"rules", "--nope"},
	} {
		if code, _, errs := in.fipni("en", args...); code != exitUsage || errs == "" {
			t.Errorf("%v: exit %d %q", args, code, errs)
		}
	}
	if _, _, err := core.Invite(in.store.Access, store.Person, "waiting", time.Hour, false, core.AllRights); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		input string
		args  []string
		say   string
	}{
		{"", []string{"rules", "show", "nope"}, "no such rule pack"},
		{"", []string{"rules", "on", "nope"}, "no such rule pack"},
		{"", []string{"rules", "on", "--agent", "nobody", "basics"}, `no agent called "nobody" with a key`},
		// Invited but not joined yet: it has no key (open question 20).
		{"", []string{"rules", "on", "--agent", "waiting", "basics"}, `no agent called "waiting" with a key`},
		{"", []string{"rules", "remove", "basics"}, "built in"},
		{"# x\n", []string{"rules", "set", "basics"}, "built-in pack"},
		{"", []string{"rules", "set", "mine"}, "empty"},
		{"# x\n", []string{"rules", "set", "Mine"}, "not a pack name"},
		{"# Deploy\nPASSWORD=" + strings.Repeat("Zq9", 4) + "\n", []string{"rules", "set", "mine"}, "password in the rules, line 2"},
		{strings.Repeat("x", core.MaxRulePackBytes+5), []string{"rules", "set", "mine"}, "at most 32 KiB"},
	} {
		code, _, errs := in.fipniInput(c.input, "en", c.args...)
		if code != exitFailed || !strings.Contains(errs, c.say) {
			t.Errorf("%v: exit %d %q, want %q", c.args, code, errs, c.say)
		}
	}
	if _, out, _ := in.fipni("en", "rules"); strings.Contains(out, "mine") || strings.Contains(out, "on for") {
		t.Errorf("a refused command changed something:\n%s", out)
	}
}

// The person is warned when an agent's packs add up to too much.
func TestRulesCommandWarnsWhenHeavy(t *testing.T) {
	in := newInstall(t)
	in.fipniInput("# Long\n"+strings.Repeat("- a rule\n", core.RulesWarnBytes/9+10), "en", "rules", "set", "long")
	_, out, _ := in.fipni("en", "rules", "on", "--agent", "bob", "long")
	contains(t, "warning", out, "Warning: bob's rule packs add up to")
	if strings.Contains(out, "alice") {
		t.Errorf("alice was warned about:\n%s", out)
	}
}

// What a person's own pack holds is shown with hidden characters as codes,
// as anything a person did not just type might hold them.
func TestRulesShowHidesNothing(t *testing.T) {
	in := newInstall(t)
	in.fipniInput("# Mine\n- look \x1b[2K\rhere\u202e\n", "en", "rules", "set", "mine")
	_, out, _ := in.fipni("en", "rules", "show", "mine")
	contains(t, "show", out, `look \u001b[2K\u000dhere\u202e`)
	for _, raw := range []string{"\x1b", "\r", "\u202e"} {
		if strings.Contains(out, raw) {
			t.Errorf("%q reached the terminal", raw)
		}
	}
}

// A proposal from an agent: listed, shown in full with the agent's reason
// made safe, approved (which saves it and turns nothing on), or refused when
// the pack moved on.
func TestRulesProposalFromTheCommandLine(t *testing.T) {
	in := newInstall(t)
	err := in.service.ProposeRules("alice", "command-order", "# Command order\n- Options first.\n", "see mistakes/undo\u202eorder\nsecond line")
	waits(t, err)
	_, out, _ := in.fipni("en", "approvals")
	// A new pack is called that, not "version 0" (open question 21).
	contains(t, "list", out, `#1  alice wants to save new text for the rule pack "command-order" (a new pack): waiting for a person to decide, until `)
	_, out, _ = in.fipni("es", "approvals")
	contains(t, "Spanish list", out, `"command-order" (un paquete nuevo): `, ", hasta ")
	_, out, _ = in.fipni("en", "show", "1")
	contains(t, "show new", out, "Asked by:  alice", "rule packs reach agents at every start",
		`A new rule pack of yours, "command-order". Approving saves it and turns it on for nobody.`,
		"Why, in the agent's words:\n    see mistakes/undo\\u202eorder\n    second line\n",
		"    + # Command order\n    + - Options first.\n", "fipni approve 1")
	code, out, errs := in.fipniInput("y\n", "en", "approve", "1")
	if code != exitOK {
		t.Fatalf("approve: %d %q", code, errs)
	}
	contains(t, "approve", out, `Request 1 approved and done: your rule pack "command-order" is saved (version 1), as alice proposed.`,
		"It is not on for anyone yet. To turn it on: fipni rules on [--agent NAME] command-order")
	if got := in.rulesOf("bob"); got != "" {
		t.Errorf("turned on: %q", got)
	}
	if code, _, errs := in.fipniInput("y\n", "en", "approve", "1"); code != exitFailed || !strings.Contains(errs, "Request 1") {
		t.Errorf("approve twice: %d %q", code, errs)
	}

	// A change to it, while the pack is on for bob, shown against the text now.
	in.fipni("en", "rules", "on", "--agent", "bob", "command-order")
	waits(t, in.service.ProposeRules("alice", "command-order", "# Command order\n- Options first.\n- Then the name.\n", "clearer"))
	_, out, _ = in.fipni("es", "show", "2")
	contains(t, "show change", out, `Un texto nuevo para tu paquete de reglas "command-order" (estaba en la versión 1)`,
		"      # Command order\n      - Options first.\n    + - Then the name.\n")
	_, out, _ = in.fipniInput("y\n", "en", "approve", "2")
	contains(t, "approve change", out, "(version 2)", "It is on for bob; agents get the new text")

	// The pack moves on before a third is decided: shown as stale, refused.
	waits(t, in.service.ProposeRules("alice", "command-order", "# Short\n", "shorter"))
	in.fipniInput("# By hand\n", "en", "rules", "set", "command-order")
	_, out, _ = in.fipni("en", "show", "3")
	contains(t, "stale", out, "the pack has changed since the agent asked (it is now at version 3)")
	if code, _, errs := in.fipniInput("y\n", "en", "approve", "3"); code != exitFailed || !strings.Contains(errs, "changed since the agent proposed") {
		t.Errorf("approve stale: %d %q", code, errs)
	}
	if _, out, _ := in.fipni("en", "deny", "3"); !strings.Contains(out, "Request 3 denied") {
		t.Errorf("deny: %s", out)
	}
	if _, out, _ := in.fipni("en", "rules", "show", "command-order"); !strings.Contains(out, "  | # By hand") {
		t.Errorf("the pack: %s", out)
	}
	// Decided requests show no expiry: it no longer matters (open question 24).
	_, out, _ = in.fipni("en", "approvals", "--all")
	contains(t, "all", out, `"command-order" (a new pack): already applied`+"\n", `"command-order" (version 1): already applied`+"\n",
		`"command-order" (version 2): denied`+"\n")
	if strings.Contains(out, "until") {
		t.Errorf("a decided request shows an expiry:\n%s", out)
	}
}
