package core

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/presets"
)

// Rule packs are written instructions that agents are given when they start.
// They are advice, not locks: Fipni cannot make an agent follow them. Only a
// person changes them, with "fipni rules": the functions that do are not
// methods of Service, take the database directly, and are never named by the
// code agents reach (a test checks).

// Limits for rule packs.
const (
	MaxRulePackBytes = 32 << 10 // one pack
	// RulesWarnBytes is how much an agent's packs may add up to before the
	// person is warned: every agent pays for this text at every start.
	RulesWarnBytes = 8 << 10
)

// ValidPackName checks a pack's name: small letters, digits, - and _, up to
// 32 characters, as for agents.
func ValidPackName(name string) error {
	if !store.ValidName(name) {
		return invalid("err_pack_name", name)
	}
	return nil
}

func checkRulesText(text string) error {
	if strings.TrimSpace(text) == "" {
		return invalid("err_rules_empty")
	}
	if len(text) > MaxRulePackBytes {
		return invalid("err_rules_size")
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return invalid("err_rules_text")
	}
	if found := FindSecrets("rules", text); len(found) > 0 {
		return &SecretFound{found}
	}
	return nil
}

// SetRulePack saves one of the person's own packs, new or replacing one.
// A built-in pack's name cannot be used: built-in packs cannot be changed.
func SetRulePack(a *store.Access, name, text string) (store.RulePack, error) {
	if err := ValidPackName(name); err != nil {
		return store.RulePack{}, err
	}
	if presets.IsRule(name) {
		return store.RulePack{}, invalid("err_pack_builtin_other_name", name)
	}
	if err := checkRulesText(text); err != nil {
		return store.RulePack{}, err
	}
	return a.SetRulePack(name, text)
}

// RemoveRulePack deletes one of the person's own packs, turning it off for
// everyone and cancelling the proposals about it that still wait; it returns
// their numbers. Built-in packs can only be turned off.
func RemoveRulePack(a *store.Access, name string) ([]int64, error) {
	if presets.IsRule(name) {
		return nil, invalid("err_pack_builtin_remove", name)
	}
	return a.RemoveRulePack(name)
}

// packExists says whether a pack is built in or one of the person's own.
func packExists(a *store.Access, name string) (builtIn bool, err error) {
	if presets.IsRule(name) {
		return true, nil
	}
	_, err = a.RulePack(name)
	return false, err
}

// UseRules turns a pack on for an agent, or for every agent if agent is "".
// It says whether that changed anything.
func UseRules(a *store.Access, pack, agent string) (bool, error) {
	if _, err := packExists(a, pack); err != nil {
		return false, err
	}
	if agent != "" {
		active, err := a.ActiveAgent(agent)
		if err != nil {
			return false, err
		}
		if !active {
			return false, invalid("err_no_agent_with_key", agent)
		}
	}
	return a.UseRules(pack, agent)
}

// StopRules turns a pack off for an agent, or for every agent if agent is "".
func StopRules(a *store.Access, pack, agent string) error {
	return a.StopRules(pack, agent)
}

// PackInfo describes a pack for the person: whether it is built in, its size
// in the language asked for, and whom it is on for.
type PackInfo struct {
	Name     string
	BuiltIn  bool
	Bytes    int
	Everyone bool
	Agents   []string
}

// RulePacks lists every pack, built-in ones first, then the person's own.
func RulePacks(a *store.Access, lang string) ([]PackInfo, error) {
	uses, err := a.RuleUses()
	if err != nil {
		return nil, err
	}
	own, err := a.RulePacks()
	if err != nil {
		return nil, err
	}
	var out []PackInfo
	for _, name := range presets.RuleNames() {
		text, _ := presets.Rule(name, lang)
		out = append(out, PackInfo{Name: name, BuiltIn: true, Bytes: len(text)})
	}
	for _, p := range own {
		out = append(out, PackInfo{Name: p.Name, Bytes: len(p.Text)})
	}
	for i := range out {
		out[i].Agents = []string{}
		for _, u := range uses {
			if u.Pack != out[i].Name {
				continue
			}
			if u.Agent == "" {
				out[i].Everyone = true
			} else {
				out[i].Agents = append(out[i].Agents, u.Agent)
			}
		}
	}
	return out, nil
}

// PackText returns a pack's text, built in (in the language asked for) or the
// person's own.
func PackText(a *store.Access, name, lang string) (text string, builtIn bool, err error) {
	if text, ok := presets.Rule(name, lang); ok {
		return text, true, nil
	}
	p, err := a.RulePack(name)
	return p.Text, false, err
}

// AgentRule is a pack as an agent is given it.
type AgentRule struct {
	Name        string
	Text        string
	BuiltIn     bool
	ForEveryone bool // on for every agent, not only this one
}

// RulesFor returns the packs on for an agent: those for every agent first,
// then its own, each once. A pack that no longer exists is left out.
func RulesFor(a *store.Access, agent, lang string) ([]AgentRule, error) {
	uses, err := a.RuleUses()
	if err != nil {
		return nil, err
	}
	out := []AgentRule{}
	var seen []string
	for _, forEveryone := range []bool{true, false} {
		for _, u := range uses {
			if (u.Agent == "") != forEveryone || (!forEveryone && u.Agent != agent) || slices.Contains(seen, u.Pack) {
				continue
			}
			text, builtIn, err := PackText(a, u.Pack, lang)
			if errors.Is(err, store.ErrNoSuchRulePack) {
				continue
			}
			if err != nil {
				return nil, err
			}
			seen = append(seen, u.Pack)
			out = append(out, AgentRule{u.Pack, text, builtIn, forEveryone})
		}
	}
	return out, nil
}

// HeavyRules lists the agents with a key whose packs add up to more than
// RulesWarnBytes, with their size, so the person can be warned.
func HeavyRules(a *store.Access, lang string) (map[string]int, error) {
	agents, err := a.Agents()
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, ag := range agents {
		if !ag.HasKey { // revoking an agent removes its key
			continue
		}
		rules, err := RulesFor(a, ag.Name, lang)
		if err != nil {
			return nil, err
		}
		total := 0
		for _, r := range rules {
			total += len(r.Text)
		}
		if total > RulesWarnBytes {
			out[ag.Name] = total
		}
	}
	return out, nil
}

// Rules returns the packs on for an agent, which every agent with a key is
// given, whatever its rights: they tell it how to behave.
func (s *Service) Rules(who, lang string) ([]AgentRule, error) {
	if err := known(who); err != nil {
		return nil, err
	}
	if _, err := AgentPrincipal(s.store.Access, who); errors.Is(err, store.ErrNoSuchAgent) {
		return nil, i18n.Err("err_no_key", ErrForbidden, who)
	} else if err != nil {
		return nil, err
	}
	return RulesFor(s.store.Access, who, lang)
}
