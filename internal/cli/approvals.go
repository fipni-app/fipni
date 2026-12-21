package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// Text from agents is never printed as it is: paths and titles are shown
// quoted with %q, which turns every invisible or control character into a code,
// and everything else goes through visible.

// These commands are how a person answers agents' approval requests. They open
// only the database, so they work while the server runs. Nothing in REST or
// MCP can do what they do: once Fipni runs under its own user, running them
// needs that user's rights, which agents do not have.

// approvals is "fipni approvals [--all]".
func (e env) approvals(args []string) int {
	var all bool
	dir, _, ok := e.parse("approvals", args, 0, func(f *flag.FlagSet) {
		f.BoolVar(&all, "all", false, "")
	})
	if !ok {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	// What expired requests asked for goes now, not only at the next request.
	if err := a.DropExpiredChanges(); err != nil {
		return e.failed(err)
	}
	list, err := a.Approvals(!all, 50)
	if err != nil {
		return e.failed(err)
	}
	if len(list) == 0 {
		e.say("approvals_none")
		return exitOK
	}
	slices.Reverse(list) // oldest first, like a queue
	for _, p := range list {
		// The expiry matters only while the request waits or can be applied.
		until := ""
		if p.State == store.ApprovalPending || p.State == store.ApprovalApproved {
			until = e.text.T("approval_until", e.when(p.Expires))
		}
		state := e.text.T("approval_state_" + p.State)
		switch {
		case core.IsRulesProposal(p) && p.Revision == 0:
			e.say("approval_line_new_pack", p.ID, p.Agent, e.text.T("action_"+p.Action), p.Path, state, until)
		case core.IsSecretRequest(p) || core.IsRulesProposal(p):
			// secrets and packs have versions, not revisions
			e.say("approval_line_secret", p.ID, p.Agent, e.text.T("action_"+p.Action), p.Path, p.Revision, state, until)
		default:
			e.say("approval_line", p.ID, p.Agent, e.text.T("action_"+p.Action), p.Path, p.Revision, state, until)
		}
	}
	e.say("approvals_next")
	return exitOK
}

// requestNumber reads a request number, with or without a leading "#".
func (e env) requestNumber(command string, args []string) (dir string, id int64, ok bool) {
	dir, rest, ok := e.parse(command, args, 1)
	if !ok {
		return "", 0, false
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(rest[0], "#"), 10, 64)
	if err != nil || id < 1 {
		fmt.Fprintln(e.stderr, e.text.T("bad_number", rest[0]))
		return "", 0, false
	}
	return dir, id, true
}

// show is "fipni show NUMBER": what a request would change, before deciding.
func (e env) show(args []string) int {
	dir, id, ok := e.requestNumber("show", args)
	if !ok {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	p, err := a.Approval(id)
	if err != nil {
		return e.failed(err)
	}
	code, whole := e.describe(dir, a, p)
	if code != exitOK {
		return code
	}
	if whole && p.State == store.ApprovalPending {
		fmt.Fprintln(e.stdout)
		e.say("show_next", p.ID)
	}
	return exitOK
}

// describe prints what request p is and what it would do: all that "fipni
// show" prints but its line on how to decide. "fipni approve" prints it too,
// before it asks. whole is false when what the request asked for is gone.
func (e env) describe(dir string, a *store.Access, p store.Approval) (code int, whole bool) {
	if core.IsSecretRequest(p) {
		return e.showSecretRequest(a, p)
	}
	if core.IsRulesProposal(p) {
		return e.showRulesProposal(a, p)
	}

	e.say("show_header", p.ID, e.text.T("approval_state_"+p.State))
	e.say("show_agent", p.Agent)
	if p.Action == "create" {
		e.say("show_asks_new", e.text.T("action_create"), p.Path)
	} else {
		e.say("show_asks", e.text.T("action_"+p.Action), p.Path, p.Revision)
	}
	e.say("show_reason", e.text.T("reason_"+p.Reason))
	e.say("show_times", e.when(p.Created), e.when(p.Expires))
	fmt.Fprintln(e.stdout)

	what, err := core.DecodeRequested(p)
	if err != nil {
		e.say("show_gone")
		return exitOK, false
	}
	e.say("show_changes")
	switch p.Action {
	case "create":
		e.showNewPage(p, what)
	case "update":
		if code := e.showUpdate(dir, p, what); code != exitOK {
			return code, false
		}
	case "delete":
		e.say("show_delete")
	case "restore_page":
		target := p.Path
		if what.NewPath != "" {
			target = what.NewPath
		}
		e.say("show_restore", target)
	case "move":
		e.say("show_move", what.NewPath)
	}
	e.warnIfStale(a, p)
	return exitOK, true
}

func (e env) none(s string) string {
	if s == "" {
		return e.text.T("show_none")
	}
	return visible(s)
}

func (e env) tagList(tags []string) string {
	if len(tags) == 0 {
		return e.text.T("show_none")
	}
	return visible(strings.Join(tags, ", "))
}

func (e env) showNewPage(p store.Approval, what core.Requested) {
	e.say("show_new_page", p.Agent, e.none(core.Value(what.BackupOwner)))
	e.say("show_title_new", core.Value(what.Title))
	if what.Tags != nil {
		tags, _ := store.NormalizeTags(*what.Tags)
		e.say("show_tags_new", e.tagList(tags))
	}
	if what.Sources != nil {
		e.say("show_sources_new")
		e.printSources("+ ", *what.Sources)
	}
	e.say("show_text")
	e.printDiff(diffLines("", core.Value(what.Content)))
}

// printSources lists sources one to a line, with a quote on a line of its own
// under it, made safe for the terminal: an agent wrote them.
func (e env) printSources(mark string, list []store.Source) {
	if len(list) == 0 {
		fmt.Fprintln(e.stdout, "    "+mark+e.text.T("show_none"))
	}
	for _, src := range list {
		line := "    " + mark + visible(src.From)
		if src.Checked != "" {
			line += " " + e.text.T("source_checked", visible(src.Checked))
		}
		fmt.Fprintln(e.stdout, line)
		if src.Quote != "" {
			fmt.Fprintln(e.stdout, "    "+mark+"  "+e.text.T("source_quote", visible(src.Quote)))
		}
	}
}

// showUpdate compares the change with the version the agent started from:
// that is the version the person is approving a change to.
func (e env) showUpdate(dir string, p store.Approval, what core.Requested) int {
	before, err := store.ReadSavedRevision(dir, p.PageID, p.Revision)
	if err != nil {
		return e.failed(err)
	}
	changed := false
	if what.Title != nil && *what.Title != before.Title {
		e.say("show_title", before.Title, *what.Title)
		changed = true
	}
	if what.Tags != nil {
		tags, _ := store.NormalizeTags(*what.Tags)
		if !slices.Equal(tags, before.Tags) {
			e.say("show_tags", e.tagList(before.Tags), e.tagList(tags))
			changed = true
		}
	}
	if what.Sources != nil && !slices.Equal(*what.Sources, before.Sources) {
		e.say("show_sources")
		e.printSources("- ", before.Sources)
		e.printSources("+ ", *what.Sources)
		changed = true
	}
	if what.Owner != nil && *what.Owner != before.Owner {
		e.say("show_owner", e.none(before.Owner), e.none(*what.Owner))
		changed = true
	}
	if what.BackupOwner != nil && *what.BackupOwner != before.BackupOwner {
		e.say("show_backup", e.none(before.BackupOwner), e.none(*what.BackupOwner))
		changed = true
	}
	if what.Content != nil && *what.Content != before.Content {
		e.say("show_text")
		e.printDiff(diffLines(before.Content, *what.Content))
		changed = true
	}
	if !changed {
		e.say("show_nothing")
	}
	return exitOK
}

// warnIfStale says when applying would be refused because the page moved on.
func (e env) warnIfStale(a *store.Access, p store.Approval) {
	if p.PageID == "" || !p.Open() {
		return
	}
	now, err := a.PageRecord(p.PageID)
	stale := err != nil || now.Revision != p.Revision || now.Path != p.Path
	if p.Action == "restore_page" {
		stale = stale || !now.Deleted()
	} else {
		stale = stale || now.Deleted()
	}
	if stale {
		fmt.Fprintln(e.stdout)
		e.say("show_stale")
	}
}

// decide is "fipni approve NUMBER" and "fipni deny NUMBER".
func (e env) decide(command string, args []string) int {
	dir, id, ok := e.requestNumber(command, args)
	if !ok {
		return exitUsage
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	if command == "approve" {
		p, err := a.Approval(id)
		if err != nil {
			return e.failed(err)
		}
		if code := e.askApprove(dir, a, p); code != exitOK {
			return code
		}
		if core.IsSecretRequest(p) {
			return e.approveSecretRequest(dir, a, p)
		}
		if core.IsRulesProposal(p) {
			return e.approveRulesProposal(a, p)
		}
	}
	p, err := a.Decide(id, command == "approve")
	if errors.Is(err, store.ErrNotWaiting) {
		if now, err := a.Approval(id); err == nil {
			fmt.Fprintln(e.stderr, e.text.T("not_waiting", id, e.text.T("approval_state_"+now.State)))
			return exitFailed
		}
	}
	if err != nil {
		return e.failed(err)
	}
	if command == "deny" {
		e.say("denied", p.ID)
		return exitOK
	}
	e.say("approved", p.ID, p.Agent, e.text.T("action_"+p.Action), p.Path, e.when(p.Expires))
	e.warnIfStale(a, p)
	return exitOK
}

// askApprove shows request p in full, as "fipni show" does, and asks the
// person to approve it. Only the answer that means yes goes on; any other
// answer, or none, changes nothing. No option skips the question: the agent
// that asked is who tells the person which number to approve, and it may
// describe the request wrongly. A request that is not waiting is refused
// before anything is asked.
func (e env) askApprove(dir string, a *store.Access, p store.Approval) int {
	if p.State != store.ApprovalPending {
		fmt.Fprintln(e.stderr, e.text.T("not_waiting", p.ID, e.text.T("approval_state_"+p.State)))
		return exitFailed
	}
	if code, whole := e.describe(dir, a, p); code != exitOK || !whole {
		return exitFailed
	}
	fmt.Fprintln(e.stdout)
	fmt.Fprint(e.stderr, e.text.T("approve_ask", p.ID))
	line, err := bufio.NewReader(io.LimitReader(e.stdin, 4096)).ReadString('\n')
	if err != nil {
		fmt.Fprintln(e.stderr) // nothing typed ended the line
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if !slices.Contains(strings.Split(e.text.T("approve_yes"), ","), answer) {
		fmt.Fprintln(e.stderr, e.text.T("approve_not", p.ID))
		return exitFailed
	}
	return exitOK
}

// showSecretRequest shows a request about a secret. A new value is never
// shown, not even to the person: only its size.
func (e env) showSecretRequest(a *store.Access, p store.Approval) (code int, whole bool) {
	e.say("show_header", p.ID, e.text.T("approval_state_"+p.State))
	e.say("show_agent", p.Agent)
	e.say("show_reason", e.text.T("reason_"+p.Reason))
	e.say("show_times", e.when(p.Created), e.when(p.Expires))
	fmt.Fprintln(e.stdout)
	sec, err := a.Secret(p.Path)
	if err != nil {
		return e.failed(err), false
	}
	readers := e.text.T("secret_no_readers")
	if len(sec.Readers) > 0 {
		readers = strings.Join(sec.Readers, ", ")
	}
	what, err := core.DecodeRequested(p)
	switch {
	case err != nil:
		e.say("show_gone")
		return exitOK, false
	case p.Action == core.ActionGrantSecret:
		e.say("show_secret_grant", p.Agent, sec.Name, sec.Creator, readers)
	case p.Action == core.ActionChangeSecret:
		e.say("show_secret_change", sec.Name, p.Revision, what.SecretBytes, readers)
	}
	if p.Open() && sec.Version != p.Revision {
		fmt.Fprintln(e.stdout)
		e.say("show_secret_stale", sec.Version)
	}
	return exitOK, true
}

// approveSecretRequest carries out a request about a secret at once: the
// value is unlocked in memory and locked again, and never shown.
func (e env) approveSecretRequest(dir string, a *store.Access, p store.Approval) int {
	sec, err := core.ApplySecretRequest(a, loadUnlock(dir), p.ID)
	if errors.Is(err, store.ErrNotWaiting) {
		fmt.Fprintln(e.stderr, e.text.T("not_waiting", p.ID, e.text.T("approval_state_"+p.State)))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	if p.Action == core.ActionGrantSecret {
		e.say("approved_secret_grant", p.ID, p.Agent, sec.Name)
	} else {
		e.say("approved_secret_change", p.ID, sec.Name, sec.Version)
	}
	return exitOK
}

// showRulesProposal shows the rule pack text an agent proposes, against the
// pack's text now, with the agent's reason. All of it was written by an
// agent, so it is made safe for the terminal.
func (e env) showRulesProposal(a *store.Access, p store.Approval) (code int, whole bool) {
	e.say("show_header", p.ID, e.text.T("approval_state_"+p.State))
	e.say("show_agent", p.Agent)
	e.say("show_reason", e.text.T("reason_"+p.Reason))
	e.say("show_times", e.when(p.Created), e.when(p.Expires))
	fmt.Fprintln(e.stdout)
	what, err := core.DecodeRequested(p)
	if err != nil || what.RulesText == nil {
		e.say("show_gone")
		return exitOK, false
	}
	before, now := "", 0
	if current, err := a.RulePack(p.Path); err == nil {
		before, now = current.Text, current.Version
	} else if !errors.Is(err, store.ErrNoSuchRulePack) {
		return e.failed(err), false
	}
	if p.Revision == 0 {
		e.say("show_rules_new", visible(p.Path))
	} else {
		e.say("show_rules_change", visible(p.Path), p.Revision)
	}
	e.say("show_rules_why")
	for _, line := range strings.Split(strings.TrimRight(what.Why, "\n"), "\n") {
		fmt.Fprintln(e.stdout, "    "+visible(line))
	}
	e.say("show_text")
	e.printDiff(diffLines(before, *what.RulesText))
	if p.Open() && now != p.Revision {
		fmt.Fprintln(e.stdout)
		e.say("show_rules_stale", now)
	}
	return exitOK, true
}

// approveRulesProposal saves the proposed text at once. It turns nothing on.
func (e env) approveRulesProposal(a *store.Access, p store.Approval) int {
	pack, err := core.ApplyRulesProposal(a, p.ID)
	if errors.Is(err, store.ErrNotWaiting) {
		fmt.Fprintln(e.stderr, e.text.T("not_waiting", p.ID, e.text.T("approval_state_"+p.State)))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	e.say("approved_rules", p.ID, pack.Name, pack.Version, p.Agent)
	packs, err := core.RulePacks(a, e.text.Lang())
	if err != nil {
		return e.failed(err)
	}
	i := slices.IndexFunc(packs, func(info core.PackInfo) bool { return info.Name == pack.Name })
	if i >= 0 && (packs[i].Everyone || len(packs[i].Agents) > 0) {
		e.say("rules_now", e.whom(packs[i]))
		return exitOK
	}
	e.say("rules_turn_on", pack.Name)
	return exitOK
}
