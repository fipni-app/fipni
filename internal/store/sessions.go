package store

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

// StartSession records that an agent is starting a session now, and returns
// when it last did (zero if never). Reading and recording happen in one step,
// so two starts at once cannot both see the same "last time".
func (a *Access) StartSession(agent string) (previous time.Time, err error) {
	err = a.change(func(tx *sql.Tx) error {
		var last int64
		err := tx.QueryRow("SELECT last_session FROM agents WHERE name = ? AND revoked = 0", agent).Scan(&last)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoSuchAgent
		}
		if err != nil {
			return err
		}
		previous = fromNanos(last)
		_, err = tx.Exec("UPDATE agents SET last_session = ? WHERE name = ?", a.now().UnixNano(), agent)
		return err
	})
	return previous, err
}

// AgentApprovals lists one agent's requests that are still waiting for a
// person, or approved and not yet applied, newest first, without what they
// ask to change.
func (a *Access) AgentApprovals(agent string, limit int) ([]Approval, error) {
	rows, err := a.db.Query(`SELECT id, agent, action, page_id, path, revision, '', reason, created, expires, state, decided
		FROM approvals WHERE agent = ? AND `+openState+" ORDER BY id DESC LIMIT ?", agent, a.now().UnixNano(), limit)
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

// OthersChanges lists what everyone but agent changed from a moment on:
// changes to pages, new secrets and changes to the to-do list, newest first,
// with how many there are in all.
func (a *Access) OthersChanges(agent string, since time.Time, limit int) ([]Entry, int, error) {
	where := "agent <> ? AND at >= ? AND action IN (" + shown + ")"
	var total int
	if err := a.db.QueryRow("SELECT COUNT(*) FROM activity WHERE "+where, agent, since.UnixNano()).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err := a.entries(where+" ORDER BY id DESC LIMIT ?", agent, since.UnixNano(), limit)
	return list, total, err
}

// TaggedSince lists the pages in use with a tag that were made or changed
// from a moment on, newest change first, at most limit, with how many there
// are in all.
func (a *Access) TaggedSince(tag string, since time.Time, limit int) ([]Record, int, error) {
	// Tags are stored as a JSON list of tidied tags. Looking for the quoted
	// tag only narrows the search; the check below decides.
	rows, err := a.db.Query("SELECT "+columns+" FROM pages WHERE deleted_at = '' AND instr(tags, ?) > 0", `"`+tag+`"`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var found []Record
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, 0, err
		}
		if !r.Updated.Before(since) && slices.Contains(r.Tags, tag) {
			found = append(found, r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	slices.SortFunc(found, func(x, y Record) int {
		if c := y.Updated.Compare(x.Updated); c != 0 {
			return c
		}
		return strings.Compare(x.Path, y.Path)
	})
	total := len(found)
	if len(found) > limit {
		found = found[:limit]
	}
	return found, total, nil
}
