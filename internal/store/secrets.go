package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Errors about secrets.
var (
	ErrNoSuchSecret  = i18n.Err("err_no_secret")
	ErrSecretExists  = i18n.Err("err_secret_exists")
	ErrSecretChanged = i18n.Err("err_secret_changed")
	ErrSecretsSetUp  = i18n.Err("err_secrets_set_up")
)

// Secret is a secret as stored. Value is always locked: the store never sees
// a value unlocked.
type Secret struct {
	Name      string
	Creator   string
	Version   int
	Value     []byte
	Created   time.Time
	Updated   time.Time
	UpdatedBy string
	Readers   []string // agents allowed to read it, besides its creator
	// RunAllowed is when a person allowed "fipni run" to hand this secret to
	// the programs it starts; zero if never. It belongs to this one secret:
	// it ends when the secret is removed.
	RunAllowed time.Time
}

// AgentIdentity is an agent's age identity. Locked is the private half,
// locked to the unlock key.
type AgentIdentity struct {
	Agent, Recipient string
	Locked           []byte
}

// SecretsSetup returns the recipients of the unlock key and of the recovery
// key, or two empty strings if secrets were never set up.
func (a *Access) SecretsSetup() (unlock, recovery string, err error) {
	rows, err := a.db.Query("SELECT key, value FROM meta WHERE key IN ('secrets_unlock', 'secrets_recovery')")
	if err != nil {
		return "", "", err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return "", "", err
		}
		if key == "secrets_unlock" {
			unlock = value
		} else {
			recovery = value
		}
	}
	return unlock, recovery, rows.Err()
}

// SetUpSecrets records the recipients of a new unlock key and recovery key,
// once. Only the public halves are stored.
func (a *Access) SetUpSecrets(unlock, recovery string) error {
	return a.change(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM meta WHERE key IN ('secrets_unlock', 'secrets_recovery')").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrSecretsSetUp
		}
		if _, err := tx.Exec("INSERT INTO meta (key, value) VALUES ('secrets_unlock', ?), ('secrets_recovery', ?)", unlock, recovery); err != nil {
			return err
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "secrets_init"})
	})
}

// AgentIdentity returns an agent's identity, if it has one.
func (a *Access) AgentIdentity(agent string) (AgentIdentity, bool, error) {
	id := AgentIdentity{Agent: agent}
	err := a.db.QueryRow("SELECT recipient, identity FROM agent_identities WHERE agent = ?", agent).Scan(&id.Recipient, &id.Locked)
	if errors.Is(err, sql.ErrNoRows) {
		return id, false, nil
	}
	return id, err == nil, err
}

// AddAgentIdentity stores an agent's identity, unless it has one already, and
// returns the one that is stored. Two processes making one at the same moment
// therefore end up using the same one.
func (a *Access) AddAgentIdentity(id AgentIdentity) (AgentIdentity, error) {
	if _, err := a.db.Exec("INSERT INTO agent_identities (agent, recipient, identity) VALUES (?, ?, ?) ON CONFLICT (agent) DO NOTHING",
		id.Agent, id.Recipient, id.Locked); err != nil {
		return id, err
	}
	stored, _, err := a.AgentIdentity(id.Agent)
	return stored, err
}

const secretColumns = "name, creator, version, value, created, updated, updated_by, run_allowed"

func scanSecret(row interface{ Scan(...any) error }) (Secret, error) {
	var s Secret
	var created, updated, runAllowed int64
	err := row.Scan(&s.Name, &s.Creator, &s.Version, &s.Value, &created, &updated, &s.UpdatedBy, &runAllowed)
	s.Created, s.Updated, s.RunAllowed = fromNanos(created), fromNanos(updated), fromNanos(runAllowed)
	return s, err
}

// readers lists the agents allowed to read a secret, besides its creator.
func readers(q querier, name string) ([]string, error) {
	rows, err := q.Query("SELECT agent FROM secret_readers WHERE secret = ? ORDER BY agent", name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var agent string
		if err := rows.Scan(&agent); err != nil {
			return nil, err
		}
		out = append(out, agent)
	}
	return out, rows.Err()
}

// Secret returns one secret, with its value still locked.
func (a *Access) Secret(name string) (Secret, error) {
	s, err := scanSecret(a.db.QueryRow("SELECT "+secretColumns+" FROM secrets WHERE name = ?", name))
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNoSuchSecret
	}
	if err != nil {
		return s, err
	}
	s.Readers, err = readers(a.db, name)
	return s, err
}

// Secrets lists every secret, without values.
func (a *Access) Secrets() ([]Secret, error) {
	rows, err := a.db.Query("SELECT " + secretColumns + " FROM secrets ORDER BY name")
	if err != nil {
		return nil, err
	}
	var out []Secret
	for rows.Next() {
		s, err := scanSecret(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		s.Value = nil
		out = append(out, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Readers, err = readers(a.db, out[i].Name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AddSecret stores a new secret, whose value is already locked, and logs it,
// all in one step. readers are the agents with automatic access that the value
// is locked to, and seen the list they were chosen from (AutoReaders): if that
// list is another one by now, nothing is saved.
func (a *Access) AddSecret(name, creator string, locked []byte, readers []string, seen []AutoReader) (Secret, error) {
	now := a.now()
	err := a.change(func(tx *sql.Tx) error {
		// A new secret is never allowed for "fipni run": only a person allows it.
		result, err := tx.Exec(`INSERT INTO secrets (`+secretColumns+`) VALUES (?, ?, 1, ?, ?, ?, ?, 0)
			ON CONFLICT (name) DO NOTHING`, name, creator, locked, now.UnixNano(), now.UnixNano(), creator)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrSecretExists, err)
		}
		if err := logEntry(tx, now, Entry{Agent: creator, Action: "create_secret", Path: name}); err != nil {
			return err
		}
		return addAutoReaders(tx, now, name, readers, seen)
	})
	if err != nil {
		return Secret{}, err
	}
	return a.Secret(name)
}

// SecretUpdate is a change to a secret: a newly locked value, and perhaps one
// reader more or less. Version is the version it was worked out from: if the
// secret has moved on since, nothing is saved.
type SecretUpdate struct {
	Name         string
	Version      int
	Value        []byte // the value, locked to the new list of recipients
	AddReader    string
	RemoveReader string
	By           string // who did it, for the log: "person"
	Action       string // for the log, such as "grant_secret"
	Detail       string
	// Approval is the request this carries out, if any. It must still be
	// waiting, and is marked applied in the same step: a person's approval of
	// a secret request carries it out at once.
	Approval int64
}

// UpdateSecret saves a change to a secret, all in one step: the new value,
// the reader change, the request it carries out and the log line.
func (a *Access) UpdateSecret(u SecretUpdate) (Secret, error) {
	err := a.change(func(tx *sql.Tx) error {
		now := a.now()
		result, err := tx.Exec("UPDATE secrets SET value = ?, version = version + 1, updated = ?, updated_by = ? WHERE name = ? AND version = ?",
			u.Value, now.UnixNano(), u.By, u.Name, u.Version)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			var exists int
			if err := tx.QueryRow("SELECT COUNT(*) FROM secrets WHERE name = ?", u.Name).Scan(&exists); err != nil {
				return err
			}
			if exists == 0 {
				return ErrNoSuchSecret
			}
			return ErrSecretChanged
		}
		how := Person
		if u.Approval != 0 {
			how = "approval " + strconv.FormatInt(u.Approval, 10)
		}
		if u.AddReader != "" {
			if _, err := tx.Exec("INSERT INTO secret_readers (secret, agent, granted, by) VALUES (?, ?, ?, ?)",
				u.Name, u.AddReader, now.UnixNano(), how); err != nil {
				return err
			}
		}
		if u.RemoveReader != "" {
			if _, err := tx.Exec("DELETE FROM secret_readers WHERE secret = ? AND agent = ?", u.Name, u.RemoveReader); err != nil {
				return err
			}
		}
		if u.Approval != 0 {
			result, err := tx.Exec("UPDATE approvals SET state = ?, decided = ?, change = '' WHERE id = ? AND state = ? AND expires > ?",
				ApprovalApplied, now.UnixNano(), u.Approval, ApprovalPending, now.UnixNano())
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return errors.Join(i18n.Err("err_request", ErrNotWaiting, u.Approval), err)
			}
			if err := logEntry(tx, now, Entry{Agent: Person, Action: "approve", Path: u.Name,
				Detail: strconv.FormatInt(u.Approval, 10)}); err != nil {
				return err
			}
		}
		return logEntry(tx, now, Entry{Agent: u.By, Action: u.Action, Path: u.Name, Detail: u.Detail})
	})
	if err != nil {
		return Secret{}, err
	}
	return a.Secret(u.Name)
}

// AllowRun records that a person allowed "fipni run" to hand a secret to the
// programs it starts, and logs it. made is when the secret the person was
// shown was made: if the secret of that name is another one by now, nothing
// is saved. It reports whether the secret was allowed already; then nothing
// changes and nothing is logged.
func (a *Access) AllowRun(name string, made time.Time) (already bool, err error) {
	err = a.change(func(tx *sql.Tx) error {
		var created, allowed int64
		err := tx.QueryRow("SELECT created, run_allowed FROM secrets WHERE name = ?", name).Scan(&created, &allowed)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoSuchSecret
		}
		if err != nil {
			return err
		}
		if created != made.UnixNano() {
			return ErrSecretChanged
		}
		if already = allowed != 0; already {
			return nil
		}
		now := a.now()
		if _, err := tx.Exec("UPDATE secrets SET run_allowed = ? WHERE name = ?", now.UnixNano(), name); err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "run_allow", Path: name})
	})
	return already, err
}

// RemoveSecret deletes a secret and its list of readers, cancels the requests
// about it that still wait, and logs it, all in one step. It returns the
// numbers of the requests it cancelled.
func (a *Access) RemoveSecret(name string) (cancelled []int64, err error) {
	err = a.change(func(tx *sql.Tx) error {
		now := a.now()
		result, err := tx.Exec("DELETE FROM secrets WHERE name = ?", name)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrNoSuchSecret, err)
		}
		if _, err := tx.Exec("DELETE FROM secret_readers WHERE secret = ?", name); err != nil {
			return err
		}
		var detail string
		cancelled, detail, err = cancelRequestsAbout(tx, now, name, ActionChangeSecret, ActionGrantSecret)
		if err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "remove_secret", Path: name, Detail: detail})
	})
	if err != nil {
		return nil, err
	}
	return cancelled, nil
}

// Relocked is a secret's value locked again during a recovery. Version is the
// version it was worked out from.
type Relocked struct {
	Name    string
	Version int
	Value   []byte
}

// ReplaceUnlockKey records a new unlock key after a recovery, all in one step:
// the new key's recipient, every agent's new identity in place of the old,
// and every secret's value locked again. If any secret changed meanwhile,
// nothing is saved.
func (a *Access) ReplaceUnlockKey(unlock string, identities []AgentIdentity, values []Relocked) error {
	return a.change(func(tx *sql.Tx) error {
		now := a.now()
		result, err := tx.Exec("UPDATE meta SET value = ? WHERE key = 'secrets_unlock'", unlock)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(i18n.Err("err_secrets_never"), err)
		}
		var count int
		if err := tx.QueryRow("SELECT COUNT(*) FROM secrets").Scan(&count); err != nil {
			return err
		}
		if count != len(values) {
			return ErrSecretChanged
		}
		if _, err := tx.Exec("DELETE FROM agent_identities"); err != nil {
			return err
		}
		for _, id := range identities {
			if _, err := tx.Exec("INSERT INTO agent_identities (agent, recipient, identity) VALUES (?, ?, ?)",
				id.Agent, id.Recipient, id.Locked); err != nil {
				return err
			}
		}
		for _, v := range values {
			result, err := tx.Exec("UPDATE secrets SET value = ?, version = version + 1, updated = ?, updated_by = ? WHERE name = ? AND version = ?",
				v.Value, now.UnixNano(), Person, v.Name, v.Version)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return errors.Join(ErrSecretChanged, err)
			}
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "secrets_recover", Detail: fmt.Sprintf("%d secrets", len(values))})
	})
}

// ResetSecrets sets secrets up afresh, with a new unlock key and recovery key,
// on a data folder that has none left: the way on after a recovery key is
// lost and the locked secrets were removed.
func (a *Access) ResetSecrets(unlock, recovery string) error {
	return a.change(func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRow("SELECT COUNT(*) FROM secrets").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrSecretsSetUp
		}
		if _, err := tx.Exec(`DELETE FROM agent_identities;
			DELETE FROM meta WHERE key IN ('secrets_unlock', 'secrets_recovery')`); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO meta (key, value) VALUES ('secrets_unlock', ?), ('secrets_recovery', ?)", unlock, recovery); err != nil {
			return err
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "secrets_init", Detail: "again, with new keys"})
	})
}
