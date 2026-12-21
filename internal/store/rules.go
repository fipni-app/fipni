package store

import (
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Errors about rule packs.
var (
	ErrNoSuchRulePack = i18n.Err("err_no_rule_pack")
	ErrRulesNotOn     = i18n.Err("err_rules_not_on")
)

// RulePack is one of the person's own rule packs.
type RulePack struct {
	Name    string
	Text    string
	Created time.Time
	Updated time.Time
	Version int
}

// RuleUse says that a pack is on for an agent; Agent "" means every agent.
type RuleUse struct {
	Pack  string
	Agent string
	Since time.Time
}

// rulesDetail is what the activity log says about whom a change is for.
func rulesDetail(agent string) string {
	if agent == "" {
		return "every agent"
	}
	return agent
}

// RulePacks lists the person's own packs, by name.
func (a *Access) RulePacks() ([]RulePack, error) {
	rows, err := a.db.Query("SELECT name, text, created, updated, version FROM rule_packs ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RulePack{}
	for rows.Next() {
		p, err := scanRulePack(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanRulePack(row interface{ Scan(...any) error }) (RulePack, error) {
	var p RulePack
	var created, updated int64
	err := row.Scan(&p.Name, &p.Text, &created, &updated, &p.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoSuchRulePack
	}
	p.Created, p.Updated = fromNanos(created), fromNanos(updated)
	return p, err
}

// RulePack returns one of the person's own packs.
func (a *Access) RulePack(name string) (RulePack, error) {
	return scanRulePack(a.db.QueryRow("SELECT name, text, created, updated, version FROM rule_packs WHERE name = ?", name))
}

// SetRulePack saves a pack of the person's own, new or replacing the one of
// that name. internal/core has checked the name and the text.
func (a *Access) SetRulePack(name, text string) (RulePack, error) {
	err := a.change(func(tx *sql.Tx) error {
		now := a.now().UnixNano()
		if _, err := tx.Exec(`INSERT INTO rule_packs (name, text, created, updated) VALUES (?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET text = excluded.text, updated = excluded.updated, version = version + 1`,
			name, text, now, now); err != nil {
			return err
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "rules_set", Path: name})
	})
	if err != nil {
		return RulePack{}, err
	}
	return a.RulePack(name)
}

// RemoveRulePack deletes one of the person's own packs, turns it off for
// everyone and cancels the proposals about it that still wait, in one step.
// It returns the numbers of the requests it cancelled.
func (a *Access) RemoveRulePack(name string) (cancelled []int64, err error) {
	err = a.change(func(tx *sql.Tx) error {
		now := a.now()
		result, err := tx.Exec("DELETE FROM rule_packs WHERE name = ?", name)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrNoSuchRulePack, err)
		}
		if _, err := tx.Exec("DELETE FROM rule_uses WHERE pack = ?", name); err != nil {
			return err
		}
		var detail string
		cancelled, detail, err = cancelRequestsAbout(tx, now, name, ActionProposeRules)
		if err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "rules_remove", Path: name, Detail: detail})
	})
	if err != nil {
		return nil, err
	}
	return cancelled, nil
}

// RuleUses lists which packs are on, and for whom: every agent first, then by
// agent, then by pack.
func (a *Access) RuleUses() ([]RuleUse, error) {
	rows, err := a.db.Query("SELECT pack, agent, since FROM rule_uses ORDER BY agent, pack")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RuleUse{}
	for rows.Next() {
		var u RuleUse
		var since int64
		if err := rows.Scan(&u.Pack, &u.Agent, &since); err != nil {
			return nil, err
		}
		u.Since = fromNanos(since)
		out = append(out, u)
	}
	return out, rows.Err()
}

// UseRules turns a pack on for an agent, or for every agent if agent is "".
// It says whether that changed anything. internal/core has checked the pack
// and the agent.
func (a *Access) UseRules(pack, agent string) (changed bool, err error) {
	err = a.change(func(tx *sql.Tx) error {
		result, err := tx.Exec("INSERT INTO rule_uses (pack, agent, since) VALUES (?, ?, ?) ON CONFLICT DO NOTHING",
			pack, agent, a.now().UnixNano())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		changed = true
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "rules_on", Path: pack, Detail: rulesDetail(agent)})
	})
	return changed, err
}

// StopRules turns a pack off for an agent, or for every agent if agent is ""
// (which leaves it on for agents it was turned on for by name).
func (a *Access) StopRules(pack, agent string) error {
	return a.change(func(tx *sql.Tx) error {
		result, err := tx.Exec("DELETE FROM rule_uses WHERE pack = ? AND agent = ?", pack, agent)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrRulesNotOn, err)
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "rules_off", Path: pack, Detail: rulesDetail(agent)})
	})
}

// ErrRulesChanged means a rule pack changed (or was made, or removed) since an
// agent proposed new text for it.
var ErrRulesChanged = i18n.Err("err_rules_changed")

// ApplyRulesProposal saves the text an agent proposed for one of the person's
// own packs, once a person approves request id, all in one step: the pack is
// still at version (0: there was none), the request is still waiting, the
// text is saved, the request is marked applied, and both are logged.
// internal/core has checked the name, the text and the request.
func (a *Access) ApplyRulesProposal(id int64, name, text string, version int, agent string) (RulePack, error) {
	err := a.change(func(tx *sql.Tx) error {
		now := a.now()
		var current int
		err := tx.QueryRow("SELECT version FROM rule_packs WHERE name = ?", name).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) {
			current = 0
		} else if err != nil {
			return err
		}
		if current != version {
			return i18n.Err("err_rules_version", ErrRulesChanged, name, current, version)
		}
		result, err := tx.Exec("UPDATE approvals SET state = ?, decided = ?, change = '' WHERE id = ? AND state = ? AND expires > ?",
			ApprovalApplied, now.UnixNano(), id, ApprovalPending, now.UnixNano())
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(i18n.Err("err_request", ErrNotWaiting, id), err)
		}
		if _, err := tx.Exec(`INSERT INTO rule_packs (name, text, created, updated) VALUES (?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET text = excluded.text, updated = excluded.updated, version = version + 1`,
			name, text, now.UnixNano(), now.UnixNano()); err != nil {
			return err
		}
		if err := logEntry(tx, now, Entry{Agent: Person, Action: "approve", Path: name, Detail: strconv.FormatInt(id, 10)}); err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "rules_set", Path: name,
			Detail: "approval " + strconv.FormatInt(id, 10) + ", proposed by " + agent})
	})
	if err != nil {
		return RulePack{}, err
	}
	return a.RulePack(name)
}

// RulePackVersion is the version of one of the person's own packs, or 0 if
// there is none of that name.
func (a *Access) RulePackVersion(name string) (int, error) {
	p, err := a.RulePack(name)
	if errors.Is(err, ErrNoSuchRulePack) {
		return 0, nil
	}
	return p.Version, err
}
