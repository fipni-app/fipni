package store

import (
	"database/sql"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Approval states. ApprovalExpired is never stored: a request that is still
// pending or approved when its time runs out reads as expired.
const (
	ApprovalPending   = "pending"
	ApprovalApproved  = "approved"
	ApprovalDenied    = "denied"
	ApprovalApplied   = "applied"
	ApprovalCancelled = "cancelled" // by a restore, by removing its secret or rule pack, by redacting its page, or by revoking its agent
	ApprovalExpired   = "expired"
)

// Brake is recorded as who stopped an agent when the runaway brake did it.
const Brake = "brake"

// Errors about approvals and stops.
var (
	ErrNoSuchApproval = i18n.Err("err_no_approval")
	ErrNotWaiting     = i18n.Err("err_not_waiting")
	ErrTooManyWaiting = i18n.Err("err_too_many_waiting")
	ErrNotApproved    = i18n.Err("err_not_approved")
	ErrNotStopped     = i18n.Err("err_not_stopped")
	// ErrOtherStop means a switch is on, but not since the moment the person
	// saw: it was turned off and on again.
	ErrOtherStop = i18n.Err("err_other_stop")
)

// Approval is a change an agent asked for that needs a person's approval.
type Approval struct {
	ID       int64
	Agent    string // who asked; only that agent may apply it
	Action   string
	PageID   string
	Path     string
	Revision int    // the page revision the change starts from
	Change   string // what was asked, as JSON; empty once it can no longer be used
	Reason   string
	Created  time.Time
	Expires  time.Time
	Decided  time.Time // zero until a person decides
	State    string
}

// Open reports whether the request can still lead to a change.
func (p Approval) Open() bool {
	return p.State == ApprovalPending || p.State == ApprovalApproved
}

const approvalColumns = "id, agent, action, page_id, path, revision, change, reason, created, expires, state, decided"

// openState is the SQL test for a request that is pending or approved and not
// yet expired. It takes the current time as its one argument.
const openState = "state IN ('" + ApprovalPending + "', '" + ApprovalApproved + "') AND expires > ?"

func (a *Access) scanApproval(row interface{ Scan(...any) error }) (Approval, error) {
	var p Approval
	var created, expires, decided int64
	err := row.Scan(&p.ID, &p.Agent, &p.Action, &p.PageID, &p.Path, &p.Revision, &p.Change, &p.Reason,
		&created, &expires, &p.State, &decided)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoSuchApproval
	}
	if err != nil {
		return p, err
	}
	p.Created, p.Expires, p.Decided = fromNanos(created), fromNanos(expires), fromNanos(decided)
	if p.Open() && !p.Expires.After(a.now()) {
		p.State = ApprovalExpired
	}
	return p, nil
}

// dropExpired drops what expired requests asked for. An expired request can
// never be used, and what it asked for (a page's text, or a locked secret
// value) must not stay in the database, nor in its backups.
const dropExpired = "UPDATE approvals SET change = '' WHERE change <> '' AND expires <= ?"

// DropExpiredChanges drops what expired requests asked for. It runs when Fipni
// starts, when the person lists the requests, and with each new request, so a
// quiet install keeps no such text either.
func (a *Access) DropExpiredChanges() error {
	_, err := a.db.Exec(dropExpired, a.now().UnixNano())
	return err
}

// RequestApproval stores a request, which waits for a person for life. An agent
// may have at most maxWaiting requests open at once, so it cannot bury the
// person in them. The request's number is never reused. If the agent already
// has an open request for exactly the same change, that one is returned
// instead: an agent that asks again gets the same number, not a copy.
func (a *Access) RequestApproval(p Approval, life time.Duration, maxWaiting int) (Approval, error) {
	err := a.change(func(tx *sql.Tx) error {
		now := a.now()
		if _, err := tx.Exec(dropExpired, now.UnixNano()); err != nil {
			return err
		}
		same, err := a.scanApproval(tx.QueryRow("SELECT "+approvalColumns+` FROM approvals
			WHERE agent = ? AND action = ? AND page_id = ? AND path = ? AND revision = ? AND change = ? AND `+openState+
			" ORDER BY id DESC LIMIT 1", p.Agent, p.Action, p.PageID, p.Path, p.Revision, p.Change, now.UnixNano()))
		if err == nil {
			p = same
			return nil
		} else if !errors.Is(err, ErrNoSuchApproval) {
			return err
		}
		var waiting int
		if err := tx.QueryRow("SELECT COUNT(*) FROM approvals WHERE agent = ? AND "+openState,
			p.Agent, now.UnixNano()).Scan(&waiting); err != nil {
			return err
		}
		if waiting >= maxWaiting {
			return ErrTooManyWaiting
		}
		// Times as they will read back from the database: in UTC.
		p.Created, p.Expires = fromNanos(now.UnixNano()), fromNanos(now.Add(life).UnixNano())
		p.Decided, p.State = time.Time{}, ApprovalPending
		err = tx.QueryRow(`INSERT INTO approvals (agent, action, page_id, path, revision, change, reason, created, expires)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			p.Agent, p.Action, p.PageID, p.Path, p.Revision, p.Change, p.Reason,
			p.Created.UnixNano(), p.Expires.UnixNano()).Scan(&p.ID)
		if err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: p.Agent, Action: "ask_approval", PageID: p.PageID, Path: p.Path,
			Revision: p.Revision, Detail: strconv.FormatInt(p.ID, 10)})
	})
	if err != nil {
		return Approval{}, err
	}
	return p, nil
}

// Approval returns one request, including what it asks to change.
func (a *Access) Approval(id int64) (Approval, error) {
	return a.scanApproval(a.db.QueryRow("SELECT "+approvalColumns+" FROM approvals WHERE id = ?", id))
}

// Approvals lists requests, newest first, without what they ask to change
// (which can be large): read one with Approval for that. With openOnly set, it
// lists only those still pending or approved and not expired.
func (a *Access) Approvals(openOnly bool, limit int) ([]Approval, error) {
	where := "1 = 1 OR ? = 0"
	if openOnly {
		where = openState
	}
	rows, err := a.db.Query(`SELECT id, agent, action, page_id, path, revision, '', reason, created, expires, state, decided
		FROM approvals WHERE `+where+" ORDER BY id DESC LIMIT ?", a.now().UnixNano(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Approval{}
	for rows.Next() {
		p, err := a.scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Decide records a person's answer to a pending request. A denied request's
// change is dropped: it can never be used.
func (a *Access) Decide(id int64, approve bool) (Approval, error) {
	var p Approval
	err := a.change(func(tx *sql.Tx) error {
		var err error
		p, err = a.scanApproval(tx.QueryRow("SELECT "+approvalColumns+" FROM approvals WHERE id = ?", id))
		if err != nil {
			return err
		}
		if p.State != ApprovalPending {
			return i18n.Err("err_it_is", ErrNotWaiting, p.State)
		}
		now := a.now()
		state, action, change := ApprovalApproved, "approve", p.Change
		if !approve {
			state, action, change = ApprovalDenied, "deny", ""
		}
		if _, err := tx.Exec("UPDATE approvals SET state = ?, decided = ?, change = ? WHERE id = ?",
			state, now.UnixNano(), change, id); err != nil {
			return err
		}
		p.State, p.Decided, p.Change = state, fromNanos(now.UnixNano()), change
		return logEntry(tx, now, Entry{Agent: Person, Action: action, PageID: p.PageID, Path: p.Path,
			Revision: p.Revision, Detail: strconv.FormatInt(id, 10)})
	})
	if err != nil {
		return Approval{}, err
	}
	return p, nil
}

// useApproval checks, under the store's lock, that request id allows this
// change: it is the agent's own, approved, not expired, and for this very
// action, page, path and revision. For a new page, pageID is "" and revision 0.
// An id of 0 means the change carries out no request.
func (s *Store) useApproval(id int64, agent, action, pageID, pagePath string, revision int) error {
	if id == 0 {
		return nil
	}
	p, err := s.Approval(id)
	if err != nil {
		return err
	}
	if p.Agent != agent || p.State != ApprovalApproved || p.Action != action || p.PageID != pageID ||
		p.Path != pagePath || p.Revision != revision {
		return i18n.Err("err_request", ErrNotApproved, id)
	}
	return nil
}

// PageRecord returns a page's record, from the database alone. It works while
// the server runs, for showing a person what a request would change.
func (a *Access) PageRecord(id string) (Record, error) {
	r, err := scanRecord(a.db.QueryRow("SELECT "+columns+" FROM pages WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// ReadSavedRevision reads Fipni's saved copy of one version of a page, straight
// from the data folder. A saved copy never changes once written, except by a
// person's redaction (which writes a whole new file in its place), so this is
// safe while the server runs.
func ReadSavedRevision(dir, id string, n int) (Page, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Page{}, err
	}
	defer root.Close()
	data, found, err := readFile(root, revisionFile(id, n))
	if err != nil {
		return Page{}, err
	}
	if !found {
		return Page{}, ErrNotFound
	}
	h, content, err := decodePage(data)
	if err != nil || h.ID != id || h.Revision != n {
		return Page{}, i18n.Err("err_revision_of_unreadable", ErrOutsideChange, n, id)
	}
	return Page{Record: Record{ID: id, Title: h.Title, Tags: append([]string{}, h.Tags...), Revision: n, Created: h.Created,
		Updated: h.Updated, Owner: h.Owner, BackupOwner: h.BackupOwner, UpdatedBy: h.UpdatedBy, Hash: fingerprint(data)},
		Content: content, Sources: sources(h)}, nil
}

// ActionUpdate is the kind of request that would change a page: the only one
// about a page that is there which keeps a copy of text meant for it.
const ActionUpdate = "update"

// The kinds of request about a secret or a rule pack, rather than a page.
// internal/core uses these names; they are here because removing a secret or
// a pack cancels the requests about it, in the same step.
const (
	ActionChangeSecret = "change_secret"
	ActionGrantSecret  = "grant_secret"
	ActionProposeRules = "propose_rules"
)

// cancelRequestsAbout ends the requests of these kinds about one secret or
// rule pack (their path is its name) that are still waiting (pending or approved, and not expired),
// in the step that removes it: a secret or pack made later under the same
// name is a new one, and a request about the old one must not reach it. It
// returns their numbers, lowest first, and the words the log line gives
// them ("" when there were none).
func cancelRequestsAbout(tx *sql.Tx, now time.Time, name string, actions ...string) ([]int64, string, error) {
	return cancelRequests(tx, now, "path", name, actions...)
}

// CancelPageEdits ends the requests to change one page that are still waiting
// (pending or approved, and not expired), whatever they would change, because
// each keeps a copy of text meant for the page. A redaction does this. The
// request's number and the rest of it stay, and the agent can ask again. It
// returns their numbers, lowest first.
func (a *Access) CancelPageEdits(r Record) ([]int64, error) {
	var ids []int64
	err := a.change(func(tx *sql.Tx) error {
		now := a.now()
		var detail string
		var err error
		if ids, detail, err = cancelRequests(tx, now, "page_id", r.ID, ActionUpdate); err != nil || len(ids) == 0 {
			return err
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "cancel_requests", PageID: r.ID, Path: r.Path, Revision: r.Revision, Detail: detail})
	})
	return ids, err
}

// cancelRequests is what cancelRequestsAbout, CancelPageEdits and Revoke share:
// column is where the requests hold what they are about, or who asked, as value
// says it. With no actions named, it is every kind of request.
func cancelRequests(tx *sql.Tx, now time.Time, column, value string, actions ...string) ([]int64, string, error) {
	query := "UPDATE approvals SET state = ?, change = '' WHERE " + column + " = ? AND " + openState
	args := []any{ApprovalCancelled, value, now.UnixNano()}
	if len(actions) > 0 {
		query += " AND action IN (?" + strings.Repeat(", ?", len(actions)-1) + ")"
		for _, action := range actions {
			args = append(args, action)
		}
	}
	rows, err := tx.Query(query+" RETURNING id", args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, "", err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if len(ids) == 0 {
		return ids, "", nil
	}
	slices.Sort(ids)
	numbers := make([]string, len(ids))
	for i, id := range ids {
		numbers[i] = strconv.FormatInt(id, 10)
	}
	return ids, "cancelled waiting requests " + strings.Join(numbers, ", "), nil
}

// cancelOpenApprovals ends every request that could still lead to a change.
func cancelOpenApprovals(tx *sql.Tx) error {
	_, err := tx.Exec("UPDATE approvals SET state = ?, change = '' WHERE state IN (?, ?)",
		ApprovalCancelled, ApprovalPending, ApprovalApproved)
	return err
}

// Stop is a switch that stops agents.
type Stop struct {
	Agent string // "" for the kill switch, which stops every agent
	Since time.Time
	By    string // an agent's name, Person, or Brake
}

// Stop pulls a switch: for one agent, or for every agent when agent is "". It
// returns the switch as it now is, and whether this call pulled it. Pulling one
// that is already on changes nothing and is not logged again, so pulling it
// over and over cannot flood the log. There is no way for an agent to turn a
// switch off: see Resume.
func (a *Access) Stop(agent, by string) (s Stop, pulled bool, err error) {
	return a.stop(agent, by, "")
}

// Pause pulls the switch of one agent for the runaway brake, as Stop does. why
// is what the log says of it: which count was reached. It is only ever for one
// agent: no name at all is the kill switch, which the brake never pulls.
func (a *Access) Pause(agent, why string) (Stop, error) {
	if agent == "" {
		return Stop{}, i18n.Err("err_quoted", ErrNoSuchAgent, agent)
	}
	s, _, err := a.stop(agent, Brake, why)
	return s, err
}

// stop is what Stop and Pause share.
func (a *Access) stop(agent, by, why string) (s Stop, pulled bool, err error) {
	if agent != "" && !ValidAgentName(agent) {
		return Stop{}, false, i18n.Err("err_quoted", ErrNoSuchAgent, agent)
	}
	err = a.change(func(tx *sql.Tx) error {
		now := a.now()
		result, err := tx.Exec("INSERT INTO stops (agent, since, by) VALUES (?, ?, ?) ON CONFLICT (agent) DO NOTHING",
			agent, now.UnixNano(), by)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n == 1 {
			pulled = true
			entry := Entry{Agent: by, Action: "stop", Detail: agent}
			if by == Brake {
				entry = Entry{Agent: agent, Action: "brake", Detail: why}
			}
			if err := logEntry(tx, now, entry); err != nil {
				return err
			}
		}
		s, err = scanStop(tx.QueryRow("SELECT agent, since, by FROM stops WHERE agent = ?", agent))
		return err
	})
	return s, pulled, err
}

// Resume turns a switch off. Only a person can, through the fipni command or on
// the web page (ResumeConfirmed): nothing in REST or MCP calls it.
func (a *Access) Resume(agent string) error {
	return a.change(func(tx *sql.Tx) error { return resume(tx, a.now(), agent) })
}

// ResumeConfirmed is Resume from the web page, for the switch that the person saw
// there: seen is whose it is and since when it was on. If it was pulled again
// since, by whomever, they have not looked at that yet, and it fails with
// ErrOtherStop. In the same step it looks again at what the person confirmed it
// with, and fails with ErrWebSessionOver if that no longer holds.
func (a *Access) ResumeConfirmed(seen Stop, proof WebProof) error {
	return a.change(func(tx *sql.Tx) error {
		now := a.now()
		if err := proof.holds(tx, now); err != nil {
			return err
		}
		s, err := scanStop(tx.QueryRow("SELECT agent, since, by FROM stops WHERE agent = ?", seen.Agent))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotStopped
		}
		if err != nil {
			return err
		}
		if !s.Since.Equal(seen.Since) {
			return ErrOtherStop
		}
		return resume(tx, now, seen.Agent)
	})
}

func resume(tx *sql.Tx, now time.Time, agent string) error {
	result, err := tx.Exec("DELETE FROM stops WHERE agent = ?", agent)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotStopped
	}
	return logEntry(tx, now, Entry{Agent: Person, Action: "resume", Detail: agent})
}

func scanStop(row interface{ Scan(...any) error }) (Stop, error) {
	var s Stop
	var since int64
	err := row.Scan(&s.Agent, &since, &s.By)
	s.Since = fromNanos(since)
	return s, err
}

// agentPageChanges are the log's actions by which an agent changed a page
// itself. A refused or waiting change changed nothing and is not one.
const agentPageChanges = "'create', 'update', 'delete', 'restore_page', 'move'"

// pageChanges are every log action that changed a page: also the link fixes
// that follow a move (ActionFixLinks), logged under the agent that moved it.
// Undo looks at these.
const pageChanges = agentPageChanges + ", '" + ActionFixLinks + "'"

// ActionFixLinks is how the log records a page whose links Fipni changed
// because a page it links to moved.
const ActionFixLinks = "fix_links"

// ActionTransferOwner is how the log records a page a person gave to another
// owner with "fipni transfer-owner". Only the person makes one, so the brake,
// which counts what agents do, does not know it.
const ActionTransferOwner = "transfer_owner"

// todoChanges are the log's actions that changed the to-do list.
const todoChanges = "'todo_add', 'todo_take', 'todo_give_back', 'todo_done', 'todo_cancel'"

// counted are what the runaway brake counts: an agent's own page changes, new
// secrets and to-do changes. Link fixes are not counted: they follow from a
// move, which is.
const counted = agentPageChanges + ", 'create_secret', " + todoChanges

// shown are what the session start summary lists as others' changes.
const shown = pageChanges + ", 'create_secret', " + todoChanges

// RecentChanges counts the changes an agent made within the last window, since
// a person last resumed it.
func (a *Access) RecentChanges(agent string, window time.Duration) (int, error) {
	return a.recent(agent, window, "action IN ("+counted+")")
}

// RecentRefusals counts an agent's requests that the log records as refused,
// within the last window, since a person last resumed it.
func (a *Access) RecentRefusals(agent string, window time.Duration) (int, error) {
	return a.recent(agent, window, "action LIKE 'refused %'")
}

// recent counts an agent's log lines of one kind within the last window,
// leaving out any from before a person last resumed it: after a person looks
// and lets an agent go on, it starts afresh.
func (a *Access) recent(agent string, window time.Duration, kind string) (int, error) {
	since := a.now().Add(-window).UnixNano()
	var resumed sql.NullInt64
	if err := a.db.QueryRow("SELECT MAX(at) FROM activity WHERE agent = ? AND action = 'resume' AND detail = ?",
		Person, agent).Scan(&resumed); err != nil {
		return 0, err
	}
	if resumed.Valid && resumed.Int64 >= since {
		since = resumed.Int64 + 1
	}
	var n int
	err := a.db.QueryRow("SELECT COUNT(*) FROM activity WHERE agent = ? AND at >= ? AND "+kind,
		agent, since).Scan(&n)
	return n, err
}

// ChangesSince returns the page changes an agent made from a moment on, oldest
// first.
func (a *Access) ChangesSince(agent string, since time.Time) ([]Entry, error) {
	return a.entries("agent = ? AND at >= ? AND action IN ("+pageChanges+") ORDER BY id", agent, since.UnixNano())
}

// laterWork are the log's actions that undo counts as someone's later work on
// a page: every page change; the person's accept and redact, which put the
// person's own text in the page; and the person's transfer of the page to
// another owner, which undoing the old owner's work would quietly take back.
// A fipni revert is not counted: it adds nothing of the person's, only puts
// back what Fipni had saved (the maintainer's decision, M13).
const laterWork = pageChanges + ", 'accept', 'redact', '" + ActionTransferOwner + "'"

// PageChangesAfter returns the changes to one page, by anyone, logged after the
// log entry numbered after, oldest first: what undo counts as later work.
func (a *Access) PageChangesAfter(pageID string, after int64) ([]Entry, error) {
	return a.entries("page_id = ? AND id > ? AND action IN ("+laterWork+") ORDER BY id", pageID, after)
}

// versionChanges are the log's actions that did something to a page's
// versions: every page change, and the person's accept, revert, redact and
// transfer to another owner. Approval requests and decisions are left out: a
// change made with one names it in its detail.
const versionChanges = pageChanges + ", 'accept', 'revert', 'redact', '" + ActionTransferOwner + "'"

// PageLog returns what the log says was done to one page's versions, by
// anyone, oldest first. Page history uses it for the why of each version.
func (a *Access) PageLog(pageID string) ([]Entry, error) {
	return a.entries("page_id = ? AND action IN ("+versionChanges+") ORDER BY id", pageID)
}

// LivePageAt reports whether a page that is not in the trash uses a path.
func (a *Access) LivePageAt(pagePath string) (bool, error) {
	var n int
	err := a.db.QueryRow("SELECT COUNT(*) FROM pages WHERE path = ? AND deleted_at = ''", pagePath).Scan(&n)
	return n > 0, err
}

// TrashedPageAt reports whether a page in the trash was at this path when it
// was put there.
func (a *Access) TrashedPageAt(pagePath string) (bool, error) {
	var n int
	err := a.db.QueryRow("SELECT COUNT(*) FROM pages WHERE path = ? AND deleted_at <> ''", pagePath).Scan(&n)
	return n > 0, err
}

func (a *Access) entries(where string, args ...any) ([]Entry, error) {
	rows, err := a.db.Query("SELECT id, at, agent, action, page_id, path, revision, detail FROM activity WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.Agent, &e.Action, &e.PageID, &e.Path, &e.Revision, &e.Detail); err != nil {
			return nil, err
		}
		e.At = fromNanos(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Stops lists the switches that are on, the kill switch first.
func (a *Access) Stops() ([]Stop, error) {
	rows, err := a.db.Query("SELECT agent, since, by FROM stops ORDER BY agent")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Stop{}
	for rows.Next() {
		s, err := scanStop(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// StoppedFor says whether an agent is stopped, by the kill switch or by a
// switch of its own. If both are on, it returns the kill switch. It is asked
// on every request, so pulling a switch takes effect at once.
func (a *Access) StoppedFor(agent string) (Stop, bool, error) {
	s, err := scanStop(a.db.QueryRow("SELECT agent, since, by FROM stops WHERE agent = '' OR agent = ? ORDER BY agent LIMIT 1", agent))
	if errors.Is(err, sql.ErrNoRows) {
		return Stop{}, false, nil
	}
	return s, err == nil, err
}
