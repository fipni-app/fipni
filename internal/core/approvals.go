package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

const (
	// ApprovalLife is how long a request waits for a person, and then for
	// the agent to apply it.
	ApprovalLife = 24 * time.Hour
	// MaxWaiting is how many open requests one agent may have.
	MaxWaiting = 20
)

// Why a change needs approval. These are stored with each request.
const (
	ReasonNotOwner   = "not_owner"   // the page belongs to another active agent
	ReasonAllChanges = "all_changes" // the person asked to approve every change
	ReasonSecret     = "secret"      // changing a secret, or who may read it, always needs approval
)

// ErrApprovalNeeded means the change waits for a person. Nothing was changed.
var ErrApprovalNeeded = i18n.Err("err_approval_needed")

// ApprovalNeeded is the error returned when a change waits for a person. It
// carries the request, so the agent can tell its person the number.
type ApprovalNeeded struct {
	Request store.Approval
}

func (e *ApprovalNeeded) Error() string {
	return fmt.Sprintf("%v (request %d is %s)", ErrApprovalNeeded, e.Request.ID, e.Request.State)
}

func (e *ApprovalNeeded) Unwrap() error { return ErrApprovalNeeded }

// Requested is what a request stores: exactly what the agent asked for. Fields
// that were not sent stay out, so "leave as it was" and "set to empty" differ.
// The page's path and revision are stored beside it, not in it.
type Requested struct {
	Title       *string         `json:"title,omitempty"`
	Content     *string         `json:"content,omitempty"`
	Tags        *[]string       `json:"tags,omitempty"`
	Sources     *[]store.Source `json:"sources,omitempty"`
	Owner       *string         `json:"owner,omitempty"`
	BackupOwner *string         `json:"backup_owner,omitempty"`
	NewPath     string          `json:"new_path,omitempty"` // moving, or restoring to another path
	// For a secret: the new value, already locked to its creator and the
	// recovery key (never stored unlocked), and its size; or the agent asking
	// to read it.
	SecretValue []byte `json:"secret_value,omitempty"`
	SecretBytes int    `json:"secret_bytes,omitempty"`
	Reader      string `json:"reader,omitempty"`
	// For a rule pack proposal: the text, and the agent's reason.
	RulesText *string `json:"rules_text,omitempty"`
	Why       string  `json:"why,omitempty"`
}

// approvalReason says why `who` needs a person's approval for this change, or
// "" if it needs none. page is nil for a new page. A setting it does not know
// gets the strictest rule.
func (s *Service) approvalReason(who, action string, page *store.Record) (string, error) {
	switch s.Settings().ApprovalFor {
	case config.ApprovalNothing:
		return "", nil
	case config.ApprovalOthersPages:
		// Making a page harms nobody. Bringing one back from the trash is a
		// change to that page like any other: its owners may, and another
		// agent waits for a person.
		if page == nil || action == "create" {
			return "", nil
		}
		if who == page.Owner || who == page.BackupOwner {
			return "", nil
		}
		for _, owner := range []string{page.Owner, page.BackupOwner} {
			if owner == "" {
				continue
			}
			active, err := s.store.ActiveAgent(owner)
			if err != nil {
				return "", err
			}
			if active {
				return ReasonNotOwner, nil
			}
		}
		// Nobody with access looks after the page, so anyone may.
		return "", nil
	}
	return ReasonAllChanges, nil
}

// ask stores a request for a person's approval and returns the error that
// tells the agent so.
func (s *Service) ask(who, action string, page store.Record, what Requested, reason string) error {
	change, err := json.Marshal(what)
	if err != nil {
		return err
	}
	p, err := s.store.RequestApproval(store.Approval{Agent: who, Action: action, PageID: page.ID, Path: page.Path,
		Revision: page.Revision, Change: string(change), Reason: reason}, ApprovalLife, MaxWaiting)
	if err != nil {
		return err
	}
	return &ApprovalNeeded{Request: p}
}

// stillMayAsk checks, when a person's approval itself carries out a request, that
// the agent that asked still has access and the right that asking takes. The
// other requests are carried out by the agent, whose key is checked then.
func stillMayAsk(a *store.Access, agent, right string) error {
	p, err := AgentPrincipal(a, agent)
	if errors.Is(err, store.ErrNoSuchAgent) {
		return invalid("err_no_agent_with_key", agent)
	}
	if err != nil {
		return err
	}
	if !p.Has(right) {
		return invalid("err_asker_no_right", agent, right)
	}
	return nil
}

// ownApproval returns one of the caller's own requests.
func (s *Service) ownApproval(who string, id int64) (store.Approval, error) {
	if err := known(who); err != nil {
		return store.Approval{}, err
	}
	p, err := s.store.Approval(id)
	if err != nil {
		return p, err
	}
	if p.Agent != who {
		return store.Approval{}, i18n.Err("err_request_not_yours", ErrForbidden, id)
	}
	return p, nil
}

// Approval tells an agent where one of its own requests stands. What it asked
// to change is left out: the agent knows, and it can be large.
func (s *Service) Approval(who string, id int64) (store.Approval, error) {
	p, err := s.ownApproval(who, id)
	p.Change = ""
	return p, err
}

// ApplyApproval carries out a change a person approved. Only the agent that
// asked can, only once, before the request expires, and only while the page is
// as it was when the agent asked. What is applied is what was stored, never
// anything sent now: what the person approved is what happens.
func (s *Service) ApplyApproval(who string, id int64) (Result, error) {
	r, err := s.applyApproval(who, id)
	if err != nil {
		return r, s.refused(who, "apply_approval", strconv.FormatInt(id, 10), err)
	}
	return r, nil
}

func (s *Service) applyApproval(who string, id int64) (Result, error) {
	p, err := s.ownApproval(who, id)
	if err != nil {
		return Result{}, err
	}
	if p.State != store.ApprovalApproved {
		return Result{}, i18n.Err("err_request_is", store.ErrNotApproved, id, p.State)
	}
	what, err := DecodeRequested(p)
	if err != nil {
		return Result{}, err
	}
	switch p.Action {
	case "create":
		n := NewPage{Path: p.Path, Title: Value(what.Title), Content: Value(what.Content), BackupOwner: Value(what.BackupOwner)}
		if what.Tags != nil {
			n.Tags = *what.Tags
		}
		if what.Sources != nil {
			n.Sources = *what.Sources
		}
		return s.create(who, n, id)
	case "update":
		return s.update(who, p.Path, p.Revision, store.Change{Title: what.Title, Content: what.Content, Tags: what.Tags,
			Sources: what.Sources, Owner: what.Owner, BackupOwner: what.BackupOwner}, id)
	case "delete":
		return s.delete(who, p.Path, "", p.Revision, id)
	case "restore_page":
		return s.restore(who, p.PageID, what.NewPath, id)
	case "move":
		return s.move(who, p.Path, "", p.Revision, what.NewPath, id)
	case ActionChangeSecret, ActionGrantSecret, ActionProposeRules:
		return Result{}, i18n.Err("err_nothing_to_apply", store.ErrNotApproved, id)
	}
	return Result{}, fmt.Errorf("request %d: unknown action %q", id, p.Action)
}

// DecodeRequested reads what a request asks to change. It fails once the
// request can no longer be used, because then that is no longer kept.
func DecodeRequested(p store.Approval) (Requested, error) {
	var what Requested
	if p.Change == "" {
		return what, i18n.Err("err_request_is", store.ErrNotApproved, p.ID, p.State)
	}
	err := json.Unmarshal([]byte(p.Change), &what)
	return what, err
}

// ApprovalMessage says where a request stands and, while it waits, what the
// person does next, in words an agent can pass on. REST and MCP both use it.
func ApprovalMessage(text i18n.Printer, p store.Approval) string {
	if p.State == store.ApprovalPending && IsRulesProposal(p) {
		// Approving saves the pack and turns it on for no one: an agent once
		// read "carries it out" as "turns it on" (M8 step 9).
		return text.T("approval_request_rules", p.ID, text.T("approval_state_"+p.State))
	}
	if p.State == store.ApprovalPending && IsSecretRequest(p) {
		// Approving a secret request carries it out: there is nothing to apply.
		return text.T("approval_request_secret", p.ID, text.T("approval_state_"+p.State))
	}
	if p.State == store.ApprovalPending {
		return text.T("approval_request", p.ID, text.T("approval_state_"+p.State))
	}
	return text.T("approval_request_decided", p.ID, text.T("approval_state_"+p.State))
}

// Value returns the text s points to, or "" when there is none, as for the
// fields of a Requested that were not asked for.
func Value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ApprovalNeededMessage is the error's message for a change that waits for a
// person: "then apply it", except for requests a person's approval carries
// out, where there is nothing to apply (open question 23).
func ApprovalNeededMessage(text i18n.Printer, p store.Approval) string {
	if IsSecretRequest(p) || IsRulesProposal(p) {
		return text.T("error_approval_needed_done")
	}
	return text.T("error_approval_needed")
}
