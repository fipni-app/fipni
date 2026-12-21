package core

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

const (
	// DefaultInviteLife is how long an invite code works.
	DefaultInviteLife = 24 * time.Hour
	maxInviteLife     = 7 * 24 * time.Hour

	defaultActivityLimit = 50
	maxActivityLimit     = 500
)

// ErrForbidden means this agent is not allowed to do that.
var ErrForbidden = i18n.Err("err_forbidden")

// Invite makes a one-time code that gives one agent its key, with the given
// rights. by is who asks: store.Person, or an agent's name.
//
// A key can never hold more than its inviter: an agent may only pass on rights
// its own key has, read from the database here rather than trusted from the
// caller. Today only a person invites, through the fipni command; there is no
// REST or MCP way to invite, and a test makes sure of that.
func Invite(a *store.Access, by, name string, life time.Duration, replace bool, rights []string) (code string, expires time.Time, err error) {
	// "brake" is what the log and "fipni agents" show when the runaway brake
	// stops an agent, so no agent may be called that.
	if !store.ValidAgentName(name) || name == store.Brake {
		return "", expires, invalid("err_agent_name", store.Person, store.Brake)
	}
	if life < time.Minute || life > maxInviteLife {
		return "", expires, invalid("err_invite_length")
	}
	checked, err := ParseRights(strings.Join(rights, ","))
	if err != nil {
		return "", expires, err
	}
	inviter := PersonPrincipal()
	if by != store.Person {
		if inviter, err = AgentPrincipal(a, by); errors.Is(err, store.ErrNoSuchAgent) {
			return "", expires, i18n.Err("err_cannot_invite", ErrForbidden, by)
		} else if err != nil {
			return "", expires, err
		}
		// An agent may only invite a name nobody has: a new key for an existing
		// agent (--replace), or replacing someone's open invite, would let it
		// act as that agent. Only a person may do that.
		agents, err := a.Agents()
		if err != nil {
			return "", expires, err
		}
		for _, g := range agents {
			if g.Name == name {
				return "", expires, i18n.Err("err_already_invited", ErrForbidden, name)
			}
		}
	}
	if !inviter.within(checked) {
		return "", expires, i18n.Err("err_more_rights",
			ErrForbidden, by, strings.Join(inviter.Rights, ","))
	}
	code, expires = auth.NewInviteCode(), time.Now().Add(life)
	if err := a.SaveInvite(name, auth.Fingerprint(code), expires, replace, strings.Join(checked, ","), by); err != nil {
		return "", expires, err
	}
	return code, expires, nil
}

// RightsToKeep is what an invite gives when the person names no rights. For
// a name Fipni knows it is the rights on record for it (store.KnownRights),
// so that rights grow only when they are typed, after a restore too; for a
// new name, every right. kept says which.
func RightsToKeep(a *store.Access, name string) (rights []string, kept bool, err error) {
	text, known, err := a.KnownRights(name)
	if err != nil || !known {
		return slices.Clone(AllRights), false, err
	}
	rights, err = ParseRights(text)
	return rights, err == nil, err
}

// Join trades an invite code for a new key. The key is returned this once and
// never stored.
func (s *Service) Join(code string) (agent, key string, err error) {
	if !auth.LooksLikeInviteCode(code) {
		return "", "", store.ErrBadInvite
	}
	if stop, on, err := s.store.StoppedFor(""); err != nil {
		return "", "", err
	} else if on {
		return "", "", &Stopped{stop}
	}
	key = auth.NewKey()
	agent, err = s.store.Redeem(auth.Fingerprint(code), auth.Fingerprint(key))
	if err != nil {
		return "", "", err
	}
	return agent, key, nil
}

// Authenticate says whose key this is. Every REST and MCP request comes
// through here, so this is also where the kill switch and the runaway brake
// stop agents: no way in can skip it.
func (s *Service) Authenticate(key string) (string, error) {
	if !auth.LooksLikeKey(key) {
		return "", store.ErrNoSuchAgent
	}
	name, err := s.store.AgentByKey(auth.Fingerprint(key))
	if err != nil {
		return "", err
	}
	if stop, on, err := s.store.StoppedFor(name); err != nil {
		return "", err
	} else if on {
		return "", &Stopped{stop}
	}
	return name, nil
}

// AgentNames lists the agents that have access, for choosing owners.
func (s *Service) AgentNames() ([]string, error) {
	all, err := s.store.Agents()
	names := []string{}
	for _, a := range all {
		if a.Revoked.IsZero() && !a.Created.IsZero() {
			names = append(names, a.Name)
		}
	}
	return names, err
}

// Activity returns what happened, newest first.
func (s *Service) Activity(who, agent string, limit int) ([]store.Entry, error) {
	if err := s.allow(who, RightPagesRead); err != nil {
		return nil, err
	}
	if limit < 0 || limit > maxActivityLimit {
		return nil, invalid("err_limit_from", maxActivityLimit)
	}
	if limit == 0 {
		limit = defaultActivityLimit
	}
	return s.store.Activity(agent, limit)
}

// mustBeAgent checks that a name can own a page.
func (s *Service) mustBeAgent(name string) error {
	active, err := s.store.ActiveAgent(name)
	if err == nil && !active {
		return invalid("err_no_agent_called", name)
	}
	return err
}

// checkOwners decides whether `who` may make this change to a page's owners.
// Only the owner or backup owner may. If neither still has access (or the page
// has none, because it is older than agent names), any agent may take it.
//
// The page cannot change between this check and the save: the save fails unless
// the page at that path is still this very page, at the revision the caller
// read.
func (s *Service) checkOwners(who string, page store.Page, change store.Change) error {
	owner, backup := page.Owner, page.BackupOwner
	if change.Owner != nil {
		if *change.Owner == "" {
			return invalid("err_no_owner")
		}
		if err := s.mustBeAgent(*change.Owner); err != nil {
			return err
		}
		owner = *change.Owner
	}
	if change.BackupOwner != nil {
		if *change.BackupOwner != "" {
			if err := s.mustBeAgent(*change.BackupOwner); err != nil {
				return err
			}
		}
		backup = *change.BackupOwner
	}
	if owner != "" && owner == backup {
		return invalid("err_backup_owner_same")
	}
	if who == page.Owner || who == page.BackupOwner {
		return nil
	}
	for _, current := range []string{page.Owner, page.BackupOwner} {
		if current == "" {
			continue
		}
		active, err := s.store.ActiveAgent(current)
		if err != nil {
			return err
		}
		if active {
			return i18n.Err("err_owners_who", ErrForbidden)
		}
	}
	return nil
}

// unknownAction is what the log says in place of an action that is not one of
// Fipni's own words.
const unknownAction = "unknown_action"

// plainAction reports whether action can be one of Fipni's own words for the
// log, such as "update" or "todo_take": 1 to 40 small English letters and "_".
func plainAction(action string) bool {
	return action != "" && len(action) <= 40 && strings.Trim(action, "abcdefghijklmnopqrstuvwxyz_") == ""
}

// refused logs a change that was turned down, then returns the error unchanged.
// An agent with as many refusals as the runaway brake allows changes is paused
// here: from its next request on it is turned away at the door (Authenticate),
// where nothing is logged, so a loop of refused requests cannot grow the log
// for ever.
// A change waiting for approval is not logged here: asking was logged already.
// action is one of Fipni's own words. Text from a caller must never become the
// log's action, so anything that is not a plain word is logged as
// unknownAction.
func (s *Service) refused(who, action, target string, err error) error {
	if code := ErrorCode(err); code != CodeInternal && !errors.Is(err, ErrApprovalNeeded) {
		if !plainAction(action) {
			action = unknownAction
		}
		// The log is a record for people; failing to add to it, or to pause
		// the agent, must not hide the refusal. Long targets are cut so the
		// log cannot be flooded.
		target = refusalTarget(action, target)
		_ = s.store.Log(store.Entry{Agent: who, Action: "refused " + action, Path: target[:min(len(target), 200)], Detail: refusalDetail(code, err)})
		_ = s.pauseAtLimit(who, "refused requests", s.store.RecentRefusals)
	}
	return err
}

// What the log keeps in place of a refused request's target when that target
// must not be kept: agents read the log, and it goes into every backup.
const (
	targetLikeSecret = "(looked like a secret)"
	targetNotAName   = "(not a valid secret name)"
)

// secretActions are the refusals whose target is a secret's name.
var secretActions = map[string]bool{"create_secret": true, "read_secret": true, ActionChangeSecret: true, ActionGrantSecret: true}

// refusalTarget is what the log keeps of what a refused request was aimed at:
// a secret's name only when it is a valid name (a value sent in the wrong
// field is not one), and nothing that looks like a secret.
func refusalTarget(action, target string) string {
	switch {
	case secretActions[action] && ValidSecretName(target) != nil:
		return targetNotAName
	case len(FindSecrets("target", target)) > 0:
		return targetLikeSecret
	}
	return target
}

// refusalDetail is what the log keeps of a refusal: its code and why, in
// English, cut to 300 characters (open question 29: the code alone lost the
// reason). Agents read the log too, and the reason can repeat what an agent
// sent, such as a path or a name: if it looks like it holds a secret, only
// the code is kept.
func refusalDetail(code string, err error) string {
	why := err.Error()
	if len(FindSecrets("detail", why)) > 0 {
		return code
	}
	if r := []rune(why); len(r) > 300 {
		why = string(r[:300]) + "…"
	}
	return code + ": " + why
}
