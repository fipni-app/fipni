package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Person is the name the activity log uses for a person typing a fipni command.
// No agent can take this name.
const Person = "person"

// Errors about agents and invites.
var (
	ErrNoSuchAgent = i18n.Err("err_no_agent")
	ErrAgentExists = i18n.Err("err_agent_exists")
	ErrRevoked     = i18n.Err("err_revoked")
	ErrBadInvite   = i18n.Err("err_bad_invite")
	ErrNotUpgraded = i18n.Err("err_not_upgraded")
)

// Access is the part of the database about who may use Fipni, and the activity
// log. It never touches pages, so commands such as "fipni invite" can use it
// while the server runs; SQLite keeps their changes from colliding.
type Access struct {
	db  *sql.DB
	now func() time.Time
	// meter is the token meter's counts not saved yet (meter.go).
	meter meterBuffer
	// seenFailed is when saving a browser's "last seen" time last failed, in
	// nanoseconds; 0 if it never did (web.go).
	seenFailed atomic.Int64
}

// OpenAccess opens only the access part of an existing data folder, without the
// "one writer" lock. It never creates or upgrades a database.
func OpenAccess(dir string) (*Access, error) {
	name := filepath.Join(dir, DatabaseName)
	if _, err := os.Stat(name); err != nil {
		return nil, err
	}
	db, err := connect(name)
	if err != nil {
		return nil, err
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != SchemaVersion() {
		db.Close()
		return nil, errors.Join(ErrNotUpgraded, err)
	}
	return &Access{db: db, now: time.Now}, nil
}

// Now is the time by Fipni's clock, which tests can set.
func (a *Access) Now() time.Time { return a.now() }

// Close releases an Access made by OpenAccess, saving the token meter first.
func (a *Access) Close() error { return errors.Join(a.SaveMeter(), a.db.Close()) }

// Agent is a program that has been invited.
type Agent struct {
	Name     string
	HasKey   bool
	Created  time.Time
	Revoked  time.Time // zero unless revoked
	LastSeen time.Time // zero if never
	// LastSession is when it last started a session (start_session); zero if
	// never.
	LastSession time.Time
	Invited     time.Time // when the open invite expires; zero if there is none
	// Rights is what the key may do, as stored: a comma-separated list that
	// internal/core reads. InvitedBy is who made the invite: "person" or an
	// agent's name.
	Rights, InvitedBy string
	// InviteRights is what the key of the open invite will be allowed, and
	// InviteBy who made that invite; both are empty when no invite is open.
	InviteRights, InviteBy string
}

func fromNanos(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n).UTC()
}

// Entry is one line of the activity log.
type Entry struct {
	ID       int64
	At       time.Time
	Agent    string
	Action   string
	PageID   string
	Path     string
	Revision int
	Detail   string
}

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

func logEntry(db execer, now time.Time, e Entry) error {
	_, err := db.Exec("INSERT INTO activity (at, agent, action, page_id, path, revision, detail) VALUES (?, ?, ?, ?, ?, ?, ?)",
		now.UnixNano(), e.Agent, e.Action, e.PageID, e.Path, e.Revision, e.Detail)
	return err
}

// Log adds a line to the activity log.
func (a *Access) Log(e Entry) error { return logEntry(a.db, a.now(), e) }

// Activity returns the newest entries first. An empty agent means everyone.
func (a *Access) Activity(agent string, limit int) ([]Entry, error) {
	rows, err := a.db.Query(`SELECT id, at, agent, action, page_id, path, revision, detail FROM activity
		WHERE ? = '' OR agent = ? ORDER BY id DESC LIMIT ?`, agent, agent, limit)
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

// change runs fn in one transaction.
func (a *Access) change(fn func(tx *sql.Tx) error) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveInvite stores a one-time invite for an agent, replacing any open one. If
// the agent already has a key, replace must be set; the old key keeps working
// until the new invite is used. rights is what the new key will be allowed to
// do, and invitedBy who asked; internal/core has already checked both.
func (a *Access) SaveInvite(agent, codeHash string, expires time.Time, replace bool, rights, invitedBy string) error {
	return a.change(func(tx *sql.Tx) error {
		var key string
		var revoked int64
		err := tx.QueryRow("SELECT key_hash, revoked FROM agents WHERE name = ?", agent).Scan(&key, &revoked)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		case revoked != 0:
			return ErrRevoked
		case key != "" && !replace:
			return ErrAgentExists
		}
		if _, err := tx.Exec("INSERT OR REPLACE INTO invites (code_hash, agent, expires, rights, invited_by) VALUES (?, ?, ?, ?, ?)",
			codeHash, agent, expires.UnixNano(), rights, invitedBy); err != nil {
			return err
		}
		return logEntry(tx, a.now(), Entry{Agent: invitedBy, Action: "invite", Detail: agent + " (" + rights + ")"})
	})
}

// Redeem uses up an invite and gives its agent the key with this fingerprint.
func (a *Access) Redeem(codeHash, keyHash string) (agent string, err error) {
	err = a.change(func(tx *sql.Tx) error {
		now := a.now()
		var rights, invitedBy string
		err := tx.QueryRow("DELETE FROM invites WHERE code_hash = ? AND expires > ? RETURNING agent, rights, invited_by",
			codeHash, now.UnixNano()).Scan(&agent, &rights, &invitedBy)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrBadInvite
		}
		if err != nil {
			return err
		}
		// A replaced key takes the rights of its new invite.
		result, err := tx.Exec(`INSERT INTO agents (name, key_hash, created, rights, invited_by) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET key_hash = excluded.key_hash, rights = excluded.rights,
				invited_by = excluded.invited_by WHERE revoked = 0`,
			agent, keyHash, now.UnixNano(), rights, invitedBy)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrBadInvite, err)
		}
		return logEntry(tx, now, Entry{Agent: agent, Action: "join"})
	})
	if err != nil {
		return "", err
	}
	return agent, nil
}

// lastSeenStep limits how often "last seen" is written.
const lastSeenStep = time.Minute

// AgentByKey finds whose key has this fingerprint. It is asked on every request,
// so revoking takes effect at once.
func (a *Access) AgentByKey(keyHash string) (string, error) {
	var name string
	var seen int64
	err := a.db.QueryRow("SELECT name, last_seen FROM agents WHERE key_hash = ? AND key_hash <> '' AND revoked = 0", keyHash).Scan(&name, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoSuchAgent
	}
	if err != nil {
		return "", err
	}
	if now := a.now(); now.Sub(fromNanos(seen)) >= lastSeenStep {
		// Only a convenience: if the database is busy, try again next time.
		_, _ = a.db.Exec("UPDATE agents SET last_seen = ? WHERE name = ?", now.UnixNano(), name)
	}
	return name, nil
}

// AgentRights returns what an agent that is not revoked may do, as stored.
func (a *Access) AgentRights(name string) (string, error) {
	var rights string
	err := a.db.QueryRow("SELECT rights FROM agents WHERE name = ? AND revoked = 0 AND key_hash <> ''", name).Scan(&rights)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoSuchAgent
	}
	return rights, err
}

// ActiveAgent reports whether a name belongs to an agent that is not revoked.
func (a *Access) ActiveAgent(name string) (bool, error) {
	var n int
	err := a.db.QueryRow("SELECT COUNT(*) FROM agents WHERE name = ? AND revoked = 0", name).Scan(&n)
	return n == 1, err
}

// Revoke ends an agent's access for good, cancels any open invite, stops
// sharing folders with it and ends its automatic access to new secrets. It
// also works for a name that was invited but never joined. The agent's requests
// that still wait (pending or approved, and not expired) are cancelled in the
// same step: approving one about a secret or a rule pack carries it out, with
// nothing left for the agent to do. It returns their numbers, lowest first.
func (a *Access) Revoke(agent string) (cancelled []int64, err error) {
	err = a.change(func(tx *sql.Tx) error {
		now := a.now()
		invites, err := tx.Exec("DELETE FROM invites WHERE agent = ?", agent)
		if err != nil {
			return err
		}
		agents, err := tx.Exec("UPDATE agents SET key_hash = '', revoked = ? WHERE name = ? AND revoked = 0", now.UnixNano(), agent)
		if err != nil {
			return err
		}
		i, err1 := invites.RowsAffected()
		n, err2 := agents.RowsAffected()
		if err := errors.Join(err1, err2); err != nil {
			return err
		}
		if i+n == 0 {
			return i18n.Err("err_no_agent_revoke", ErrNoSuchAgent, agent)
		}
		if _, err := tx.Exec("DELETE FROM shared_folders WHERE agent = ?", agent); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM auto_readers WHERE agent = ?", agent); err != nil {
			return err
		}
		var requests string
		if cancelled, requests, err = cancelRequests(tx, now, "agent", agent); err != nil {
			return err
		}
		detail := agent
		if requests != "" {
			detail += detailSeparator + requests
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "revoke", Detail: detail})
	})
	if err != nil {
		return nil, err
	}
	return cancelled, nil
}

// RevokeAllKeys cancels every key, invite and open approval request, and
// ends every web page login (links and browser sessions) and clears the web
// password, but keeps the agents. Restore uses it: an old backup must not
// bring back a key that was revoked since, a change approved back then, a
// login link used since, or a web password changed since.
func (a *Access) RevokeAllKeys() error {
	return a.change(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE agents SET key_hash = ''; DELETE FROM invites; DELETE FROM web_logins; DELETE FROM web_sessions; DELETE FROM web_admin"); err != nil {
			return err
		}
		if err := cancelOpenApprovals(tx); err != nil {
			return err
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "restore", Detail: "all keys, invites and approval requests cancelled; web page logins ended and the web password cleared"})
	})
}

// KnownRights returns the rights Fipni has on record for a name, in this order:
// those of its open invite (the person's latest choice), else those of its
// key, kept through a restore, else those of an invite it never used. known
// is false for a name Fipni has never seen.
func (a *Access) KnownRights(name string) (rights string, known bool, err error) {
	for _, q := range []struct {
		query string
		args  []any
	}{
		{"SELECT rights FROM invites WHERE agent = ? AND expires > ?", []any{name, a.now().UnixNano()}},
		{"SELECT rights FROM agents WHERE name = ?", []any{name}},
		{"SELECT rights FROM invites WHERE agent = ?", []any{name}},
	} {
		err := a.db.QueryRow(q.query, q.args...).Scan(&rights)
		if err == nil {
			return rights, true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", false, err
		}
	}
	return "", false, nil
}

// Agents lists every agent, including invited ones that have not joined.
// Rights are the key's own; an open invite's rights are given apart, and an
// invite that has run out is left out, since it can no longer change a key.
func (a *Access) Agents() ([]Agent, error) {
	now := a.now().UnixNano()
	rows, err := a.db.Query(`
		SELECT a.name, a.key_hash <> '', a.created, a.revoked, a.last_seen, a.last_session, COALESCE(i.expires, 0),
			a.rights, a.invited_by, COALESCE(i.rights, ''), COALESCE(i.invited_by, '')
		FROM agents a LEFT JOIN invites i ON i.agent = a.name AND i.expires > ?
		UNION ALL
		SELECT agent, 0, 0, 0, 0, 0, expires, '', '', IIF(expires > ?, rights, ''), IIF(expires > ?, invited_by, '')
		FROM invites WHERE agent NOT IN (SELECT name FROM agents)
		ORDER BY 1`, now, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Agent{}
	for rows.Next() {
		var g Agent
		var created, revoked, seen, session, invited int64
		if err := rows.Scan(&g.Name, &g.HasKey, &created, &revoked, &seen, &session, &invited, &g.Rights, &g.InvitedBy, &g.InviteRights, &g.InviteBy); err != nil {
			return nil, err
		}
		g.Created, g.Revoked, g.LastSeen, g.Invited = fromNanos(created), fromNanos(revoked), fromNanos(seen), fromNanos(invited)
		g.LastSession = fromNanos(session)
		if !g.Invited.After(a.now()) {
			g.Invited = time.Time{}
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
