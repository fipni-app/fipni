package store

import (
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Errors about automatic access to new secrets.
var (
	ErrNotAutoReader = i18n.Err("err_not_auto_reader")
	// ErrAutoReadersChanged is also an ErrSecretChanged: to an agent both mean
	// that nothing was saved, and that it can try again.
	ErrAutoReadersChanged = i18n.Err("err_auto_readers_changed", ErrSecretChanged)
)

// AutoReader is an agent that a person gave automatic access to new secrets,
// with what its key may do now: internal/core decides from that whether a new
// secret is locked to it.
type AutoReader struct {
	Agent  string
	Since  time.Time
	HasKey bool   // false once revoked, and after a restore until it joins again
	Rights string // as stored; empty without a key
}

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
}

func autoReaders(q querier) ([]AutoReader, error) {
	rows, err := q.Query(`SELECT r.agent, r.since, a.name IS NOT NULL, COALESCE(a.rights, '')
		FROM auto_readers r LEFT JOIN agents a ON a.name = r.agent AND a.revoked = 0 AND a.key_hash <> ''
		ORDER BY r.agent`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AutoReader{}
	for rows.Next() {
		var r AutoReader
		var since int64
		if err := rows.Scan(&r.Agent, &since, &r.HasKey, &r.Rights); err != nil {
			return nil, err
		}
		r.Since = fromNanos(since)
		out = append(out, r)
	}
	return out, rows.Err()
}

// AutoReaders lists the agents with automatic access to new secrets, by name.
func (a *Access) AutoReaders() ([]AutoReader, error) { return autoReaders(a.db) }

// AddAutoReader gives an agent automatic access to new secrets, and logs it.
// It says whether that changed anything. internal/core has checked the agent.
func (a *Access) AddAutoReader(agent string) (changed bool, err error) {
	err = a.change(func(tx *sql.Tx) error {
		now := a.now()
		result, err := tx.Exec("INSERT INTO auto_readers (agent, since) VALUES (?, ?) ON CONFLICT DO NOTHING", agent, now.UnixNano())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		changed = true
		return logEntry(tx, now, Entry{Agent: Person, Action: "auto_grant_on", Detail: agent})
	})
	return changed, err
}

// RemoveAutoReader ends an agent's automatic access to new secrets, and logs
// it. What the agent can read already stays as it is.
func (a *Access) RemoveAutoReader(agent string) error {
	return a.change(func(tx *sql.Tx) error {
		result, err := tx.Exec("DELETE FROM auto_readers WHERE agent = ?", agent)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrNotAutoReader, err)
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "auto_grant_off", Detail: agent})
	})
}

// addAutoReaders saves who may read a new secret automatically, as part of
// saving it. seen is the list the value was locked by: if a person changed it
// since, or if an agent on it was revoked or got other rights, the new secret
// is not saved at all. So taking access back always counts at once.
func addAutoReaders(tx *sql.Tx, now time.Time, secret string, readers []string, seen []AutoReader) error {
	current, err := autoReaders(tx)
	if err != nil {
		return err
	}
	if !slices.Equal(current, seen) {
		return ErrAutoReadersChanged
	}
	for _, agent := range readers {
		if _, err := tx.Exec("INSERT INTO secret_readers (secret, agent, granted, by) VALUES (?, ?, ?, 'auto')",
			secret, agent, now.UnixNano()); err != nil {
			return err
		}
		if err := logEntry(tx, now, Entry{Agent: Person, Action: "auto_grant_secret", Path: secret, Detail: agent}); err != nil {
			return err
		}
	}
	return nil
}
