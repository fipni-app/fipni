package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/presets"
)

func ruleNames(rules []AgentRule) string {
	var names []string
	for _, r := range rules {
		names = append(names, r.Name)
	}
	return strings.Join(names, " ")
}

func (s *Service) rulesOf(t *testing.T, who, lang string) []AgentRule {
	t.Helper()
	rules, err := RulesFor(s.store.Access, who, lang)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// Nothing is on until a person turns it on. A pack on for every agent comes
// first, then the agent's own; a pack for one agent never reaches another.
func TestRulesForEachAgent(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	a := s.store.Access
	if got := s.rulesOf(t, "alice", "en"); len(got) != 0 {
		t.Errorf("on before anyone turned them on: %v", ruleNames(got))
	}
	for _, use := range [][2]string{{"handoffs", ""}, {"careful", "bob"}, {"basics", "bob"}, {"handoffs", "bob"}} {
		if _, err := UseRules(a, use[0], use[1]); err != nil {
			t.Fatal(use, err)
		}
	}
	if got := ruleNames(s.rulesOf(t, "alice", "en")); got != "handoffs" {
		t.Errorf("alice: %s", got)
	}
	bob := s.rulesOf(t, "bob", "en")
	if got := ruleNames(bob); got != "handoffs basics careful" {
		t.Errorf("bob: %s", got)
	}
	want, _ := presets.Rule("handoffs", "en")
	if bob[0].Text != want || !bob[0].BuiltIn || !bob[0].ForEveryone || bob[1].ForEveryone {
		t.Errorf("bob's first: %+v", bob[0])
	}
	// In the server's language.
	if got := s.rulesOf(t, "bob", "es"); !strings.HasPrefix(got[0].Text, "# Traspasos") {
		t.Errorf("Spanish: %.30q", got[0].Text)
	}

	// Turning one off for every agent leaves it on for those named.
	if err := StopRules(a, "handoffs", ""); err != nil {
		t.Fatal(err)
	}
	if got := ruleNames(s.rulesOf(t, "alice", "en")); got != "" {
		t.Errorf("alice after off: %s", got)
	}
	if got := ruleNames(s.rulesOf(t, "bob", "en")); got != "basics careful handoffs" {
		t.Errorf("bob after off: %s", got)
	}
}

// The cleanup pack (M12) is off until the person turns it on, then reaches
// every agent at its session start, in the server's language, and goes when
// it is turned off.
func TestTheCleanupPackReachesAgents(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	cleanup := func(lang string) string {
		got, err := s.StartSession("alice", lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range got.Rules {
			if r.Name == "cleanup" {
				return r.Text
			}
		}
		return ""
	}
	if text := cleanup("en"); text != "" {
		t.Errorf("on before anyone turned it on: %.30q", text)
	}
	if _, err := UseRules(s.store.Access, "cleanup", ""); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "es"} {
		want, _ := presets.Rule("cleanup", lang)
		if got := cleanup(lang); got != want || !strings.Contains(got, "tidy_check") {
			t.Errorf("%s: %.40q", lang, got)
		}
	}
	if !strings.HasPrefix(cleanup("es"), "# Limpieza") {
		t.Errorf("not in Spanish: %.30q", cleanup("es"))
	}
	if err := StopRules(s.store.Access, "cleanup", ""); err != nil {
		t.Fatal(err)
	}
	if text := cleanup("en"); text != "" {
		t.Errorf("still on after off: %.30q", text)
	}
}

func TestOwnRulePacks(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	a := s.store.Access
	p, err := SetRulePack(a, "house", "# House\n- Answer in Spanish.\n")
	if err != nil || p.Version != 1 {
		t.Fatal(p, err)
	}
	if _, err := UseRules(a, "house", "alice"); err != nil {
		t.Fatal(err)
	}
	if got := s.rulesOf(t, "alice", "en"); len(got) != 1 || got[0].BuiltIn || !strings.Contains(got[0].Text, "Answer in Spanish") {
		t.Errorf("alice: %+v", got)
	}
	// A new version reaches agents at once; the language does not matter.
	if _, err := SetRulePack(a, "house", "# House\n- Answer in English.\n"); err != nil {
		t.Fatal(err)
	}
	if got := s.rulesOf(t, "alice", "es"); !strings.Contains(got[0].Text, "Answer in English") {
		t.Errorf("after change: %+v", got)
	}
	if text, builtIn, err := PackText(a, "house", "en"); err != nil || builtIn || !strings.Contains(text, "English") {
		t.Errorf("PackText: %q %v %v", text, builtIn, err)
	}

	// Removing it turns it off for everyone.
	if _, err := RemoveRulePack(a, "house"); err != nil {
		t.Fatal(err)
	}
	if got := s.rulesOf(t, "alice", "en"); len(got) != 0 {
		t.Errorf("after remove: %+v", got)
	}
	_, _, err = PackText(a, "house", "en")
	want(t, err, store.ErrNoSuchRulePack)
}

func TestBadRulePacksAreRefused(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	a := s.store.Access
	value := fake("gh", "p_", strings.Repeat("R4", 18))
	for name, c := range map[string]struct{ name, text string }{
		"built-in name":  {"basics", "# x\n"},
		"empty name":     {"", "# x\n"},
		"capitals":       {"Mine", "# x\n"},
		"slash":          {"a/b", "# x\n"},
		"dash first":     {"-x", "# x\n"},
		"too long name":  {strings.Repeat("a", 33), "# x\n"},
		"empty text":     {"mine", " \n "},
		"too long text":  {"mine", strings.Repeat("x", MaxRulePackBytes+1)},
		"not text":       {"mine", "a\xffb"},
		"nul":            {"mine", "a\x00b"},
		"secret in text": {"mine", "# Deploy\n- The token is " + value + "\n"},
	} {
		_, err := SetRulePack(a, c.name, c.text)
		if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrSecretLike) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), value) {
			t.Errorf("%s: the refusal holds the value", name)
		}
	}
	if _, err := SetRulePack(a, "mine", "# Deploy\n- The token is "+value+"\n"); !errors.Is(err, ErrSecretLike) ||
		!strings.Contains(err.Error(), "rules, line 2") {
		t.Errorf("secret: %v", err)
	}
	if packs, _ := a.RulePacks(); len(packs) != 0 {
		t.Errorf("saved anyway: %+v", packs)
	}
	if _, err := SetRulePack(a, "mine", strings.Repeat("x", MaxRulePackBytes)); err != nil {
		t.Errorf("the largest pack: %v", err)
	}

	_, err := RemoveRulePack(a, "basics")
	want(t, err, ErrInvalid)
	_, err = RemoveRulePack(a, "nope")
	want(t, err, store.ErrNoSuchRulePack)
	_, err = UseRules(a, "nope", "")
	want(t, err, store.ErrNoSuchRulePack)
	_, err = UseRules(a, "basics", "nobody")
	want(t, err, ErrInvalid)
	if _, err := s.store.Revoke("alice"); err != nil {
		t.Fatal(err)
	}
	_, err = UseRules(a, "basics", "alice")
	want(t, err, ErrInvalid)
	want(t, StopRules(a, "basics", ""), store.ErrRulesNotOn)
	if uses, _ := a.RuleUses(); len(uses) != 0 {
		t.Errorf("turned on anyway: %+v", uses)
	}
}

// Every agent with a key gets its rules at the start of a session, whatever
// its rights: they tell it how to behave. Nobody else gets anything.
func TestWhoGetsRules(t *testing.T) {
	s := newService(t)
	s.joinWith(t, "names", RightSecretNames)
	if _, err := UseRules(s.store.Access, "careful", ""); err != nil {
		t.Fatal(err)
	}
	if got := ruleNames(s.start(t, "names").Rules); got != "careful" {
		t.Errorf("an agent without page rights: %s", got)
	}
	for _, who := range []string{"", "nokey", store.Person} {
		got, err := s.StartSession(who, "en")
		want(t, err, ErrForbidden)
		if len(got.Rules) != 0 {
			t.Errorf("%q got rules: %v", who, ruleNames(got.Rules))
		}
	}
}

// The person is warned when an agent's packs add up to more than
// RulesWarnBytes; only agents with a key count.
func TestHeavyRules(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice", "bob")
	a := s.store.Access
	if _, err := SetRulePack(a, "long", "# Long\n"+strings.Repeat("- a rule\n", RulesWarnBytes/9-50)); err != nil {
		t.Fatal(err)
	}
	if _, err := UseRules(a, "long", "bob"); err != nil {
		t.Fatal(err)
	}
	heavy, err := HeavyRules(a, "en")
	if err != nil || len(heavy) != 0 {
		t.Errorf("under the limit: %v %v", heavy, err)
	}
	if _, err := UseRules(a, "basics", ""); err != nil {
		t.Fatal(err)
	}
	heavy, err = HeavyRules(a, "en")
	if err != nil || len(heavy) != 1 || heavy["bob"] <= RulesWarnBytes {
		t.Errorf("over the limit: %v %v", heavy, err)
	}
	if _, err := s.store.Revoke("bob"); err != nil {
		t.Fatal(err)
	}
	if heavy, _ := HeavyRules(a, "en"); len(heavy) != 0 {
		t.Errorf("a revoked agent counts: %v", heavy)
	}
}

// A pack that is on but no longer exists (a built-in pack a later version
// dropped, say) is left out, and the others still reach the agent.
func TestRulesSkipPacksThatAreGone(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	// Straight into the store, as core would refuse it.
	if _, err := s.store.UseRules("dropped", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := UseRules(s.store.Access, "basics", "alice"); err != nil {
		t.Fatal(err)
	}
	if got := ruleNames(s.rulesOf(t, "alice", "en")); got != "basics" {
		t.Errorf("alice: %s", got)
	}
}
