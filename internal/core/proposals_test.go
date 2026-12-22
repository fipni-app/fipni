package core

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

const proposed = "# Command order\n\n- Options go before the name in every fipni command.\n"

func TestAProposalWaitsAndIsSavedOnApproval(t *testing.T) {
	// Even with approvals off for pages, a proposal waits.
	s := newService(t, approvalsOff)
	s.joinAll(t, "alice", "bob")
	err := s.ProposeRules("alice", "command-order", proposed, "see mistakes/undo-option-order")
	p := waiting(t, err)
	if p.Action != ActionProposeRules || p.Path != "command-order" || p.Revision != 0 || p.Reason != ReasonRules || p.Agent != "alice" {
		t.Errorf("request: %+v", p)
	}
	what, _ := DecodeRequested(p)
	if what.RulesText == nil || *what.RulesText != proposed || what.Why != "see mistakes/undo-option-order" {
		t.Errorf("stored: %+v", what)
	}
	if !strings.Contains(ApprovalMessage(i18n.New("en"), p), "there is nothing for you to apply") {
		t.Errorf("message: %s", ApprovalMessage(i18n.New("en"), p))
	}
	if _, err := s.store.RulePack("command-order"); !errors.Is(err, store.ErrNoSuchRulePack) {
		t.Fatalf("saved before approval: %v", err)
	}
	// Asking again gives the same request; the agent cannot apply it.
	if again := waiting(t, s.ProposeRules("alice", "command-order", proposed, "see mistakes/undo-option-order")); again.ID != p.ID {
		t.Errorf("a second request: %d", again.ID)
	}
	_, err = s.ApplyApproval("alice", p.ID)
	want(t, err, store.ErrNotApproved)

	// Even a proposal marked approved by other means is not the agent's to
	// apply: only the person's fipni approve saves it.
	other := waiting(t, s.ProposeRules("alice", "other", proposed, "why"))
	s.decide(t, other.ID, true)
	_, err = s.ApplyApproval("alice", other.ID)
	if !errors.Is(err, store.ErrNotApproved) || !strings.Contains(err.Error(), "nothing to apply") {
		t.Errorf("applying an approved proposal: %v", err)
	}
	if _, err := s.store.RulePack("other"); !errors.Is(err, store.ErrNoSuchRulePack) {
		t.Errorf("the agent saved it: %v", err)
	}

	pack, err := ApplyRulesProposal(s.store.Access, p.ID)
	if err != nil || pack.Name != "command-order" || pack.Text != proposed || pack.Version != 1 {
		t.Fatalf("applied: %+v, %v", pack, err)
	}
	// Approving turns nothing on.
	if uses, _ := s.store.RuleUses(); len(uses) != 0 {
		t.Errorf("turned on: %+v", uses)
	}
	if now, _ := s.store.Approval(p.ID); now.State != store.ApprovalApplied {
		t.Errorf("state: %s", now.State)
	}
	_, err = ApplyRulesProposal(s.store.Access, p.ID)
	want(t, err, store.ErrNotWaiting)
	entries, _ := s.store.Activity(store.Person, 2)
	if len(entries) != 2 || entries[0].Action != "rules_set" || entries[0].Detail != "approval 1, proposed by alice" ||
		entries[1].Action != "approve" || entries[1].Path != "command-order" {
		t.Errorf("log: %+v", entries)
	}
}

// A change to one of the person's packs keeps whom it is on for, and agents
// get the new text at their next start.
func TestAProposalChangesAPack(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	if _, err := SetRulePack(s.store.Access, "mine", "# Mine\n- one\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := UseRules(s.store.Access, "mine", "bob"); err != nil {
		t.Fatal(err)
	}
	p := waiting(t, s.ProposeRules("alice", "mine", "# Mine\n- one\n- two\n", "two matters"))
	if p.Revision != 1 {
		t.Errorf("version asked from: %d", p.Revision)
	}
	if _, err := ApplyRulesProposal(s.store.Access, p.ID); err != nil {
		t.Fatal(err)
	}
	rules := s.rulesOf(t, "bob", "en")
	if len(rules) != 1 || rules[0].Text != "# Mine\n- one\n- two\n" {
		t.Errorf("bob gets: %+v", rules)
	}
	if rules := s.rulesOf(t, "alice", "en"); len(rules) != 0 {
		t.Errorf("alice gets: %+v", rules)
	}
}

// If the pack changed since the agent asked, approving is refused and nothing
// changes; the person denies it.
func TestAStaleProposalIsRefused(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	a := s.store.Access
	if _, err := SetRulePack(a, "mine", "# Mine\n- one\n"); err != nil {
		t.Fatal(err)
	}
	change := waiting(t, s.ProposeRules("alice", "mine", "# Mine\n- two\n", "why"))
	fresh := waiting(t, s.ProposeRules("alice", "new-one", "# New\n- x\n", "why"))
	if _, err := SetRulePack(a, "mine", "# Mine\n- three\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetRulePack(a, "new-one", "# Made by the person\n"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{change.ID, fresh.ID} {
		_, err := ApplyRulesProposal(a, id)
		if !errors.Is(err, store.ErrRulesChanged) || ErrorCode(err) != "rules_changed" {
			t.Errorf("request %d: %v", id, err)
		}
		if p, _ := a.Approval(id); p.State != store.ApprovalPending {
			t.Errorf("request %d is %s", id, p.State)
		}
	}
	if p, _ := a.RulePack("mine"); p.Text != "# Mine\n- three\n" || p.Version != 2 {
		t.Errorf("mine: %+v", p)
	}
	if p, _ := a.RulePack("new-one"); p.Text != "# Made by the person\n" {
		t.Errorf("new-one: %+v", p)
	}
}

func TestProposalsAreRefused(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	s.joinWith(t, "reader", RightPagesRead)
	if _, err := SetRulePack(s.store.Access, "same", proposed); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		why, who, name, text, reason string
		want                         error
	}{
		{"read-only key", "reader", "x", proposed, "why", ErrNoRight},
		{"unidentified", "", "x", proposed, "why", ErrForbidden},
		{"built-in pack", "alice", "careful", proposed, "why", ErrInvalid},
		{"bad name", "alice", "Command Order", proposed, "why", ErrInvalid},
		{"empty rules", "alice", "x", " \n", "why", ErrInvalid},
		{"too long", "alice", "x", strings.Repeat("x", MaxRulePackBytes+1), "why", ErrInvalid},
		{"secret in the rules", "alice", "x", "# X\n" + fakeSecret() + "\n", "why", ErrSecretLike},
		{"no reason", "alice", "x", proposed, "  ", ErrInvalid},
		{"long reason", "alice", "x", proposed, strings.Repeat("é", 1001), ErrInvalid},
		{"reason not text", "alice", "x", proposed, "\xff", ErrInvalid},
		{"secret in the reason", "alice", "x", proposed, fakeSecret(), ErrSecretLike},
		{"no change", "alice", "same", proposed, "why", ErrInvalid},
	} {
		if err := s.ProposeRules(c.who, c.name, c.text, c.reason); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.why, err, c.want)
		}
	}
	if open, _ := s.store.Approvals(false, 10); len(open) != 0 {
		t.Errorf("requests were made: %+v", open)
	}
	// A reason of exactly the limit is fine.
	waiting(t, s.ProposeRules("alice", "x", proposed, strings.Repeat("é", 1000)))
	entries, _ := s.store.Activity("reader", 1)
	if len(entries) != 1 || entries[0].Action != "refused propose_rules" {
		t.Errorf("log: %+v", entries)
	}
}

// What is applied is checked again: a request in the database is not trusted
// to be one core made.
// errNoRules is matched by its words: the refusal must say what is wrong.
var errNoRules = errors.New("holds no rules")

func TestApplyingChecksTheRequestAgain(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	a := s.store.Access
	forge := func(action, path, change string) int64 {
		t.Helper()
		p, err := a.RequestApproval(store.Approval{Agent: "alice", Action: action, Path: path, Change: change, Reason: ReasonRules},
			time.Hour, MaxWaiting)
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	text := func(s string) string { b, _ := json.Marshal(Requested{RulesText: &s, Why: "x"}); return string(b) }
	for why, c := range map[string]struct {
		id   int64
		want error
	}{
		"not a proposal":      {forge("update", "p", text(proposed)), ErrInvalid},
		"a built-in pack":     {forge(ActionProposeRules, "basics", text(proposed)), ErrInvalid},
		"a bad name":          {forge(ActionProposeRules, "Bad Name", text(proposed)), ErrInvalid},
		"no rules in it":      {forge(ActionProposeRules, "x", `{"why":"x"}`), errNoRules},
		"a secret in it":      {forge(ActionProposeRules, "y", text("# Y\n"+fakeSecret()+"\n")), ErrSecretLike},
		"an empty pack in it": {forge(ActionProposeRules, "z", text("")), ErrInvalid},
	} {
		_, err := ApplyRulesProposal(a, c.id)
		if c.want == errNoRules {
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "holds no rules") {
				t.Errorf("%s: %v", why, err)
			}
		} else if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", why, err, c.want)
		}
	}
	if packs, _ := a.RulePacks(); len(packs) != 0 {
		t.Errorf("saved: %+v", packs)
	}
	// A denied request cannot be applied (expiry: see the store's test).
	denied := waiting(t, s.ProposeRules("alice", "d", proposed, "why"))
	s.decide(t, denied.ID, false)
	_, err := ApplyRulesProposal(a, denied.ID)
	want(t, err, store.ErrNotWaiting)
	if packs, _ := a.RulePacks(); len(packs) != 0 {
		t.Errorf("saved: %+v", packs)
	}
}

func TestProposalsWaitWhateverTheSetting(t *testing.T) {
	for _, setting := range []string{config.ApprovalNothing, config.ApprovalOthersPages, config.ApprovalAllChanges} {
		s := newService(t, func(c *config.Config) { c.ApprovalFor = setting })
		s.joinAll(t, "alice")
		waiting(t, s.ProposeRules("alice", "x", proposed, "why"))
		if packs, _ := s.store.RulePacks(); !slices.Equal(packs, []store.RulePack{}) {
			t.Errorf("%s: saved %+v", setting, packs)
		}
	}
}

// What a person's approval carries out at once needs an agent that may still ask:
// one that was revoked, or whose new key lacks the right, gets nothing saved. Its
// request is refused and goes on waiting, for the person to deny. (Revoking
// cancels requests; these stand for some from before it did.)
func TestApprovingChecksThatTheAgentMayStillAsk(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob", "carol")
	for _, name := range []string{"alice", "bob"} {
		if _, err := v.CreateSecret(name, "TOKEN_OF_"+strings.ToUpper(name), fakeValue); err != nil {
			t.Fatal(err)
		}
	}
	type asked struct{ secret, rules store.Approval }
	requests := map[string]asked{}
	for _, name := range []string{"alice", "bob"} {
		requests[name] = asked{
			waiting(t, v.ChangeSecret(name, "TOKEN_OF_"+strings.ToUpper(name), "fake-test-value-0004")),
			waiting(t, v.ProposeRules(name, "rules-of-"+name, proposed, "why")),
		}
	}
	// alice is revoked, and the same requests are there again.
	if _, err := v.store.Revoke("alice"); err != nil {
		t.Fatal(err)
	}
	again := func(p store.Approval) store.Approval {
		t.Helper()
		p, err := v.store.RequestApproval(p, ApprovalLife, MaxWaiting)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	requests["alice"] = asked{again(requests["alice"].secret), again(requests["alice"].rules)}
	// bob has a new key that may only read, and see secrets' names.
	v.rejoin(t, "bob", RightPagesRead, RightSecretNames)

	for name, words := range map[string][2]string{
		"alice": {`no agent called "alice" with a key`, `no agent called "alice" with a key`},
		"bob":   {"does not have the secret-create right", "does not have the pages-write right"},
	} {
		sec, err := ApplySecretRequest(v.store.Access, v.load, requests[name].secret.ID)
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), words[0]) || sec.Version != 1 {
			t.Errorf("%s's new value: version %d, %v", name, sec.Version, err)
		}
		_, err = ApplyRulesProposal(v.store.Access, requests[name].rules.ID)
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), words[1]) {
			t.Errorf("%s's rules: %v", name, err)
		}
		if _, err := v.store.RulePack("rules-of-" + name); !errors.Is(err, store.ErrNoSuchRulePack) {
			t.Errorf("%s's rules were saved: %v", name, err)
		}
		if p, _ := v.store.Approval(requests[name].secret.ID); p.State != store.ApprovalPending {
			t.Errorf("%s's request is %s", name, p.State)
		}
	}
}
