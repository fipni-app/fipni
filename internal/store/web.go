package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// ErrBadLogin means a web page login code is wrong, used or expired.
var ErrBadLogin = i18n.Err("err_bad_login")

// SaveLoginCode stores a one-time code for the web page, by its fingerprint,
// and clears codes that have expired. Only a person makes these ("fipni web").
func (a *Access) SaveLoginCode(codeHash string, expires time.Time) error {
	return a.change(func(tx *sql.Tx) error {
		now := a.now()
		if _, err := tx.Exec("DELETE FROM web_logins WHERE expires <= ?", now.UnixNano()); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO web_logins (code_hash, expires) VALUES (?, ?)", codeHash, expires.UnixNano()); err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "web_link"})
	})
}

// UseLoginCode uses up a code, if it is known and has not expired, and starts
// a browser session in the same step, so a code can never be used twice.
// Expired sessions are cleared.
func (a *Access) UseLoginCode(codeHash, sessionHash string, sessionExpires time.Time) error {
	return a.change(func(tx *sql.Tx) error {
		now := a.now()
		var expires int64
		err := tx.QueryRow("DELETE FROM web_logins WHERE code_hash = ? RETURNING expires", codeHash).Scan(&expires)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && expires <= now.UnixNano()) {
			return ErrBadLogin
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM web_sessions WHERE expires <= ?", now.UnixNano()); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO web_sessions (token_hash, expires) VALUES (?, ?)", sessionHash, sessionExpires.UnixNano()); err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "web_login"})
	})
}

// ValidSession reports whether a browser session is known and has not
// expired.
func (a *Access) ValidSession(sessionHash string) (bool, error) {
	var n int
	err := a.db.QueryRow("SELECT COUNT(*) FROM web_sessions WHERE token_hash = ? AND expires > ?",
		sessionHash, a.now().UnixNano()).Scan(&n)
	return n > 0, err
}

// EndSession deletes a browser session, so its cookie no longer opens the
// web page. Ending one that is already gone is not an error. The logout is
// written in the activity log.
func (a *Access) EndSession(sessionHash string) error {
	return a.change(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM web_sessions WHERE token_hash = ?", sessionHash); err != nil {
			return err
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "web_logout"})
	})
}
