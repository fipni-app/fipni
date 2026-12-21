package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// rules is "fipni rules [show NAME | on PACK | off PACK | set NAME | remove NAME]",
// with --agent NAME for on and off. Rule packs are written instructions given
// to agents when they start; only a person changes them, and only here.
// It opens only the database, so it works while the server runs, and agents
// get the change at their next start.
func (e env) rulesCommand(args []string) int {
	// As for "fipni secrets": the word and names may come before or after the
	// options. --data and --agent take a value.
	var options, words []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			words = append(words, args[i])
			continue
		}
		options = append(options, args[i])
		switch strings.TrimLeft(args[i], "-") {
		case "data", "agent":
			if i+1 < len(args) {
				options = append(options, args[i+1])
				i++
			}
		}
	}
	var agent string
	dir, names, ok := e.parse("rules", append(options, words...), len(words), func(f *flag.FlagSet) {
		f.StringVar(&agent, "agent", "", "")
	})
	if !ok {
		return exitUsage
	}
	word := ""
	if len(names) > 0 {
		word, names = names[0], names[1:]
	}
	wanted, known := map[string]int{"": 0, "show": 1, "on": 1, "off": 1, "set": 1, "remove": 1}[word]
	if !known || len(names) != wanted || (agent != "" && word != "on" && word != "off") {
		fmt.Fprintln(e.stderr, e.text.T("rules_usage"))
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	lang := e.text.Lang()
	switch word {
	case "show":
		text, builtIn, err := core.PackText(a, names[0], lang)
		if err != nil {
			return e.failed(err)
		}
		if builtIn {
			e.say("rules_show_builtin", names[0])
		} else {
			e.say("rules_show_own", names[0])
		}
		fmt.Fprintln(e.stdout)
		for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
			fmt.Fprintln(e.stdout, "  | "+visible(line))
		}
		return exitOK
	case "on":
		changed, err := core.UseRules(a, names[0], agent)
		if err != nil {
			return e.failed(err)
		}
		if changed {
			e.say("rules_on", names[0], e.forWhom(agent))
		} else {
			e.say("rules_already_on", names[0], e.forWhom(agent))
		}
		return e.warnHeavy(a, lang)
	case "off":
		if err := core.StopRules(a, names[0], agent); err != nil {
			return e.failed(err)
		}
		e.say("rules_off", names[0], e.forWhom(agent))
		return e.stillOn(a, lang, names[0])
	case "set":
		return e.setRules(a, lang, names[0])
	case "remove":
		cancelled, err := core.RemoveRulePack(a, names[0])
		if err != nil {
			return e.failed(err)
		}
		e.say("rules_removed", names[0])
		e.sayCancelled(cancelled)
		return exitOK
	}
	return e.listRules(a, lang)
}

func (e env) forWhom(agent string) string {
	if agent == "" {
		return e.text.T("rules_every_agent")
	}
	return agent
}

// whom says whom a pack is on for, or that it is off.
func (e env) whom(p core.PackInfo) string {
	var to []string
	if p.Everyone {
		to = append(to, e.text.T("rules_every_agent"))
	}
	to = append(to, p.Agents...)
	if len(to) == 0 {
		return e.text.T("rules_off_for_all")
	}
	return e.text.T("rules_on_for", strings.Join(to, ", "))
}

func (e env) listRules(a *store.Access, lang string) int {
	packs, err := core.RulePacks(a, lang)
	if err != nil {
		return e.failed(err)
	}
	e.say("rules_header")
	for _, p := range packs {
		kind := "rules_own"
		if p.BuiltIn {
			kind = "rules_builtin"
		}
		e.say("rules_line", p.Name, e.text.T(kind), p.Bytes, e.whom(p))
	}
	e.say("rules_next")
	return exitOK
}

// stillOn tells the person if a pack they just turned off for someone is
// still on for others, so "off" never seems to do more than it did.
func (e env) stillOn(a *store.Access, lang, name string) int {
	packs, err := core.RulePacks(a, lang)
	if err != nil {
		return e.failed(err)
	}
	for _, p := range packs {
		if p.Name == name && (p.Everyone || len(p.Agents) > 0) {
			e.say("rules_still", name, e.whom(p))
		}
	}
	return exitOK
}

func (e env) setRules(a *store.Access, lang, name string) int {
	if f, ok := e.stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprintln(e.stderr, e.text.T("rules_reading", name))
		}
	}
	data, err := io.ReadAll(io.LimitReader(e.stdin, core.MaxRulePackBytes+1))
	if err != nil {
		return e.failed(err)
	}
	p, err := core.SetRulePack(a, name, string(data))
	if err != nil {
		return e.failed(err)
	}
	e.say("rules_saved", p.Name, p.Version, len(p.Text))
	packs, err := core.RulePacks(a, lang)
	if err != nil {
		return e.failed(err)
	}
	i := slices.IndexFunc(packs, func(info core.PackInfo) bool { return info.Name == name })
	if i >= 0 && !packs[i].Everyone && len(packs[i].Agents) == 0 {
		e.say("rules_turn_on", name)
		return exitOK
	}
	if i >= 0 {
		e.say("rules_now", e.whom(packs[i]))
	}
	return e.warnHeavy(a, lang)
}

// warnHeavy warns when an agent's packs add up to more than is wise: every
// agent is given all of its packs at every start.
func (e env) warnHeavy(a *store.Access, lang string) int {
	heavy, err := core.HeavyRules(a, lang)
	if err != nil {
		return e.failed(err)
	}
	var names []string
	for name := range heavy {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		e.say("rules_heavy", name, heavy[name], core.RulesWarnBytes)
	}
	return exitOK
}
