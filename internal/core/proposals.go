package core

import (
	"strings"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/presets"
)

// Agents may propose the text of a rule pack: a new pack of the person's own,
// or a change to one. The proposal always waits for a person, whatever
// approval_for says, because a pack reaches agents at every start. Approving
// saves the text and turns nothing on; the person does that with
// "fipni rules on". Built-in packs cannot be proposed over.

// ActionProposeRules is a proposal's action in approval requests. It is the
// store's: removing a pack cancels its proposals (internal/store).
const ActionProposeRules = store.ActionProposeRules

// ReasonRules is why a proposal needs approval: always.
const ReasonRules = "rules"

const maxProposalWhyRunes = 1000

// ProposeRules asks a person to save text for one of their own rule packs.
// It never changes anything itself: it returns approval_needed with the
// request, or a refusal.
func (s *Service) ProposeRules(who, name, text, why string) error {
	return s.refused(who, ActionProposeRules, name, s.proposeRules(who, name, text, why))
}

func (s *Service) proposeRules(who, name, text, why string) error {
	if err := s.allow(who, RightPagesWrite); err != nil {
		return err
	}
	if err := ValidPackName(name); err != nil {
		return err
	}
	if presets.IsRule(name) {
		return invalid("err_proposal_builtin", name)
	}
	if err := checkRulesText(text); err != nil {
		return err
	}
	if err := checkWhy(why); err != nil {
		return err
	}
	version, err := s.store.RulePackVersion(name)
	if err != nil {
		return err
	}
	if version > 0 {
		if current, err := s.store.RulePack(name); err == nil && current.Text == text {
			return invalid("err_proposal_same", name)
		}
	}
	return s.ask(who, ActionProposeRules, store.Record{Path: name, Revision: version},
		Requested{RulesText: &text, Why: why}, ReasonRules)
}

// checkWhy checks the agent's reason, which the person reads with fipni show.
func checkWhy(why string) error {
	if strings.TrimSpace(why) == "" {
		return invalid("err_say_why")
	}
	if !utf8.ValidString(why) || utf8.RuneCountInString(why) > maxProposalWhyRunes || strings.ContainsRune(why, 0) {
		return invalid("err_proposal_why", maxProposalWhyRunes)
	}
	if found := FindSecrets("reason", why); len(found) > 0 {
		return &SecretFound{found}
	}
	return nil
}

// IsRulesProposal says whether a request proposes rule pack text.
func IsRulesProposal(p store.Approval) bool { return p.Action == ActionProposeRules }

// ApplyRulesProposal is for a person only, through "fipni approve": no agent
// route reaches it. It saves what request id proposed, in one step with
// marking the request applied, if the pack has not changed since. Everything
// is checked again, also that the agent may still ask: a request in the
// database is not trusted to be one core made.
func ApplyRulesProposal(a *store.Access, id int64) (store.RulePack, error) {
	p, err := a.Approval(id)
	if err != nil {
		return store.RulePack{}, err
	}
	if !IsRulesProposal(p) {
		return store.RulePack{}, i18n.Err("err_not_rules_request", ErrInvalid, id)
	}
	if p.State != store.ApprovalPending {
		return store.RulePack{}, i18n.Err("err_it_is", store.ErrNotWaiting, p.State)
	}
	what, err := DecodeRequested(p)
	if err != nil {
		return store.RulePack{}, err
	}
	if what.RulesText == nil {
		return store.RulePack{}, i18n.Err("err_request_no_rules", ErrInvalid, id)
	}
	if err := stillMayAsk(a, p.Agent, RightPagesWrite); err != nil {
		return store.RulePack{}, err
	}
	if err := ValidPackName(p.Path); err != nil {
		return store.RulePack{}, err
	}
	if presets.IsRule(p.Path) {
		return store.RulePack{}, invalid("err_pack_builtin", p.Path)
	}
	if err := checkRulesText(*what.RulesText); err != nil {
		return store.RulePack{}, err
	}
	return a.ApplyRulesProposal(id, p.Path, *what.RulesText, p.Revision, p.Agent)
}
