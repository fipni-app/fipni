package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// ErrBadLogin means a web page login code is wrong, used or expired, or a
// name and password do not match.
var ErrBadLogin = i18n.Err("err_bad_login")

// ErrWebAdminSet means the web page already has a name and password, so the
// first-run setup page is closed for good. "fipni web password" changes them.
var ErrWebAdminSet = i18n.Err("err_web_admin_set")

// ErrWebSessionOver means that what a change on the web page was confirmed with
// does not hold any more: this browser was logged out, or the web password
// changed, while Fipni was at it.
var ErrWebSessionOver = i18n.Err("err_web_session_over")

// How a browser logged in, and how a try to log in ended.
const (
	HowLink     = "link"     // a one-time link from "fipni web"
	HowPassword = "password" // the login page
	HowSetup    = "setup"    // the first-run setup page
	HowConfirm  = "confirm"  // the password asked again for a change on the web page; only when wrong

	LoginSuccess = "success"
	LoginFailed  = "failed"
	LoginLocked  = "locked" // refused unchecked: too many wrong tries
)

// KeepLoginEvents is how many tries to log in are kept for the health page: this
// many that worked, and this many that did not. Counted apart, so that a flood
// of wrong tries cannot push a login out of sight.
const KeepLoginEvents = 50

// lastSeenEvery is how often a session's "last seen" time is saved: not on
// every page view, which would write to the database each time.
const lastSeenEvery = time.Minute

// NewSession is a browser session about to start. Only the token's
// fingerprint is kept.
type NewSession struct {
	TokenHash       string
	Expires         time.Time
	Address         string // the browser's address
	Browser, System string // from what the browser says it is; "" if not known
	How             string // HowLink, HowPassword or HowSetup
	Replaces        string // the fingerprint of the session this browser had; "" if none
}

// WebSession is a browser session that has not ended, for the list of
// signed-in devices. Its token is never shown, only its number.
type WebSession struct {
	ID                       int64
	Created, LastSeen        time.Time // zero for one from before these were kept
	Expires                  time.Time
	Address, Browser, System string
	How                      string
}

// FreshLink says whether a session stands in for the web password while none is
// set: one that a one-time link started, not longer ago than life.
func (s WebSession) FreshLink(life time.Duration, now time.Time) bool {
	return s.How == HowLink && !now.Before(s.Created) && now.Before(s.Created.Add(life))
}

// WebProof is what a change on the web page was confirmed with. Checking a
// password is slow on purpose, and other things happen meanwhile, so it is looked
// at once more, in the same step as the change where there is one.
type WebProof struct {
	Session string // the fingerprint of the browser's session
	// Hash is the stored hash that the password was checked against, or "" when
	// none was set. Every hash has a salt of its own, so it names one choice of a
	// password.
	Hash string
	// LinkLife is for how long a one-time link counts while no password is set.
	LinkLife time.Duration
}

// WebProofHolds fails with ErrWebSessionOver if a proof does not hold any more.
func (a *Access) WebProofHolds(p WebProof) error { return p.holds(a.db, a.now()) }

// holds looks at the session and the password in one query, so at one moment.
func (p WebProof) holds(db interface {
	QueryRow(query string, args ...any) *sql.Row
}, now time.Time) error {
	var created int64
	var s WebSession
	var hash string
	err := db.QueryRow(`SELECT created, how, COALESCE((SELECT password_hash FROM web_admin WHERE id = 1), '')
		FROM web_sessions WHERE token_hash = ? AND expires > ?`, p.Session, now.UnixNano()).Scan(&created, &s.How, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWebSessionOver
	}
	if err != nil {
		return err
	}
	s.Created = unixOrZero(created)
	if hash != p.Hash || (hash == "" && !s.FreshLink(p.LinkLife, now)) {
		return ErrWebSessionOver
	}
	return nil
}

// LoginEvent is one try to log in to the web page.
type LoginEvent struct {
	At       time.Time
	Username string // "" when the name typed was not the person's
	Address  string
	How      string
	Outcome  string
}

// SaveLoginCode stores a one-time code for the web page, by its fingerprint,
// and clears codes that have expired. Only a person makes these ("fipni web",
// or "fipni serve" in a terminal while no password is set).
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

// LoginCodeValid reports whether a code is known and has not expired,
// without using it up: the setup page asks before showing its form.
func (a *Access) LoginCodeValid(codeHash string) (bool, error) {
	var n int
	err := a.db.QueryRow("SELECT COUNT(*) FROM web_logins WHERE code_hash = ? AND expires > ?",
		codeHash, a.now().UnixNano()).Scan(&n)
	return n > 0, err
}

// useCode deletes a code, and fails with ErrBadLogin if it was not there or
// had expired. In a transaction, so the code is only used up if the rest of
// the step works.
func useCode(tx *sql.Tx, now time.Time, codeHash string) error {
	var expires int64
	err := tx.QueryRow("DELETE FROM web_logins WHERE code_hash = ? RETURNING expires", codeHash).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && expires <= now.UnixNano()) {
		return ErrBadLogin
	}
	return err
}

// UseLoginCode uses up a code, if it is known and has not expired, and starts
// a browser session in the same step, so a code can never be used twice.
func (a *Access) UseLoginCode(codeHash string, s NewSession) error {
	return a.change(func(tx *sql.Tx) error {
		now := a.now()
		if err := useCode(tx, now, codeHash); err != nil {
			return err
		}
		return startSession(tx, now, s, "", "web_login")
	})
}

// SetupWebAdmin is the first-run setup page: it uses up a code, saves the
// name and password hash, and starts a browser session, all in one step. Every
// other browser is logged out and every other one-time code stops working, as
// when a password is changed: with none set, a link alone let them in. It fails
// with ErrWebAdminSet once a password is set, and then uses nothing up.
func (a *Access) SetupWebAdmin(codeHash, username, passwordHash string, s NewSession) error {
	return a.change(func(tx *sql.Tx) error {
		now := a.now()
		var set bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM web_admin)").Scan(&set); err != nil {
			return err
		}
		if set {
			return ErrWebAdminSet
		}
		if err := useCode(tx, now, codeHash); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO web_admin (id, username, password_hash, changed) VALUES (1, ?, ?, ?)",
			username, passwordHash, now.UnixNano()); err != nil {
			return err
		}
		if _, err := endAll(tx, now); err != nil {
			return err
		}
		return startSession(tx, now, s, username, "web_setup")
	})
}

// StartWebSession starts a browser session after the login page checked a name
// and password, and records the login. checkedHash is the stored hash that the
// password was checked against. If the stored one is another by now, the
// password was changed meanwhile, and every browser logged out: then it fails
// with ErrBadLogin. Every hash has a salt of its own, so setting the same
// password again counts as a change too.
func (a *Access) StartWebSession(s NewSession, username, checkedHash string) error {
	return a.change(func(tx *sql.Tx) error {
		var hash string
		err := tx.QueryRow("SELECT password_hash FROM web_admin WHERE id = 1").Scan(&hash)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && hash != checkedHash) {
			return ErrBadLogin
		}
		if err != nil {
			return err
		}
		return startSession(tx, a.now(), s, username, "web_login")
	})
}

// startSession saves a session, clears expired ones and the one this browser
// had, which its cookie no longer names, and records the login for the health
// page and in the activity log.
func startSession(tx *sql.Tx, now time.Time, s NewSession, username, action string) error {
	if _, err := tx.Exec("DELETE FROM web_sessions WHERE expires <= ? OR token_hash = ?", now.UnixNano(), s.Replaces); err != nil {
		return err
	}
	if err := insertSession(tx, now, s); err != nil {
		return err
	}
	if err := recordLogin(tx, LoginEvent{At: now, Username: username, Address: s.Address, How: s.How, Outcome: LoginSuccess}); err != nil {
		return err
	}
	return logEntry(tx, now, Entry{Agent: Person, Action: action, Detail: s.How})
}

func insertSession(tx *sql.Tx, now time.Time, s NewSession) error {
	_, err := tx.Exec(`INSERT INTO web_sessions (token_hash, expires, created, last_seen, address, browser, system, how)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, s.TokenHash, s.Expires.UnixNano(), now.UnixNano(), now.UnixNano(),
		s.Address, s.Browser, s.System, s.How)
	return err
}

// RecordLogin keeps a try to log in that did not start a session.
func (a *Access) RecordLogin(e LoginEvent) error {
	return a.change(func(tx *sql.Tx) error { return recordLogin(tx, e) })
}

// recordLogin adds a try to log in, and forgets all but the newest
// KeepLoginEvents of its kind: those that worked, or those that did not.
func recordLogin(tx *sql.Tx, e LoginEvent) error {
	if _, err := tx.Exec("INSERT INTO web_login_events (at, username, address, how, outcome) VALUES (?, ?, ?, ?, ?)",
		e.At.UnixNano(), e.Username, e.Address, e.How, e.Outcome); err != nil {
		return err
	}
	worked := e.Outcome == LoginSuccess
	_, err := tx.Exec(`DELETE FROM web_login_events WHERE (outcome = ?) = ? AND id <= (
		SELECT id FROM web_login_events WHERE (outcome = ?) = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`,
		LoginSuccess, worked, LoginSuccess, worked, KeepLoginEvents)
	return err
}

// LoginEvents returns the tries to log in that are kept, newest first.
func (a *Access) LoginEvents() ([]LoginEvent, error) {
	rows, err := a.db.Query("SELECT at, username, address, how, outcome FROM web_login_events ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoginEvent
	for rows.Next() {
		var e LoginEvent
		var at int64
		if err := rows.Scan(&at, &e.Username, &e.Address, &e.How, &e.Outcome); err != nil {
			return nil, err
		}
		e.At = time.Unix(0, at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// WebAdmin returns the web page's name and password hash; found is false
// while none is set.
func (a *Access) WebAdmin() (username, passwordHash string, found bool, err error) {
	err = a.db.QueryRow("SELECT username, password_hash FROM web_admin WHERE id = 1").Scan(&username, &passwordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return username, passwordHash, err == nil, err
}

// SetWebAdmin sets or changes the web page's name and password hash. Only a
// person does, with "fipni web password" or on the Settings page. Every browser session ends
// in the same step (the maintainer's choice, 2026-12-21), and every one-time
// code not used yet stops working: after a password leaked, whoever used it is
// out too. ended is how many sessions there were.
func (a *Access) SetWebAdmin(username, passwordHash string) (ended int64, err error) {
	err = a.change(func(tx *sql.Tx) error {
		ended, err = setWebAdmin(tx, a.now(), username, passwordHash)
		return err
	})
	return ended, err
}

// ChangeWebAdmin is SetWebAdmin from the web page's Settings. The browser it was
// done in goes on, with the new session s in place of its own; every other one is
// logged out. It fails with ErrWebSessionOver if the proof does not hold any more:
// someone set or changed the password, or logged every browser out, after this
// one was checked, and that must not be undone from here. So of two that choose
// the first password at once, one does.
func (a *Access) ChangeWebAdmin(username, passwordHash string, proof WebProof, s NewSession) error {
	return a.change(func(tx *sql.Tx) error {
		now := a.now()
		if err := proof.holds(tx, now); err != nil {
			return err
		}
		if _, err := setWebAdmin(tx, now, username, passwordHash); err != nil {
			return err
		}
		return insertSession(tx, now, s)
	})
}

func setWebAdmin(tx *sql.Tx, now time.Time, username, passwordHash string) (ended int64, err error) {
	var was string
	err = tx.QueryRow("SELECT username FROM web_admin WHERE id = 1").Scan(&was)
	action := "web_password_changed"
	if errors.Is(err, sql.ErrNoRows) {
		action = "web_password_set"
	} else if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT INTO web_admin (id, username, password_hash, changed) VALUES (1, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET username = excluded.username, password_hash = excluded.password_hash,
		changed = excluded.changed`, username, passwordHash, now.UnixNano()); err != nil {
		return 0, err
	}
	if ended, err = endAll(tx, now); err != nil {
		return 0, err
	}
	// Without the name: agents can read the activity log, and the name is
	// half of what the login page asks for.
	return ended, logEntry(tx, now, Entry{Agent: Person, Action: action})
}

// WebSession returns a browser session that is known and has not expired, and
// saves when it was last seen, at most once a minute. That it could not be
// saved (another program is writing for long, or the disk is full) is not an
// error: reading a page must work then too, and the list of devices shows an
// older time. It is tried again after a minute, since each try may wait some
// seconds for its turn to write.
func (a *Access) WebSession(tokenHash string) (s WebSession, found bool, err error) {
	now := a.now()
	var created, lastSeen, expires int64
	err = a.db.QueryRow(`SELECT id, created, last_seen, expires, address, browser, system, how FROM web_sessions
		WHERE token_hash = ? AND expires > ?`, tokenHash, now.UnixNano()).
		Scan(&s.ID, &created, &lastSeen, &expires, &s.Address, &s.Browser, &s.System, &s.How)
	if errors.Is(err, sql.ErrNoRows) {
		return WebSession{}, false, nil
	}
	if err != nil {
		return WebSession{}, false, err
	}
	if now.Sub(time.Unix(0, lastSeen)) >= lastSeenEvery && now.Sub(time.Unix(0, a.seenFailed.Load())) >= lastSeenEvery {
		if _, err := a.db.Exec("UPDATE web_sessions SET last_seen = ? WHERE id = ?", now.UnixNano(), s.ID); err != nil {
			a.seenFailed.Store(now.UnixNano())
		} else {
			lastSeen = now.UnixNano()
		}
	}
	s.Created, s.LastSeen, s.Expires = unixOrZero(created), unixOrZero(lastSeen), time.Unix(0, expires)
	return s, true, nil
}

func unixOrZero(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// WebSessions returns the browser sessions that have not ended, the one seen
// most recently first.
func (a *Access) WebSessions() ([]WebSession, error) {
	rows, err := a.db.Query(`SELECT id, created, last_seen, expires, address, browser, system, how FROM web_sessions
		WHERE expires > ? ORDER BY last_seen DESC, id DESC`, a.now().UnixNano())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WebSession
	for rows.Next() {
		var s WebSession
		var created, lastSeen, expires int64
		if err := rows.Scan(&s.ID, &created, &lastSeen, &expires, &s.Address, &s.Browser, &s.System, &s.How); err != nil {
			return nil, err
		}
		s.Created, s.LastSeen, s.Expires = unixOrZero(created), unixOrZero(lastSeen), time.Unix(0, expires)
		out = append(out, s)
	}
	return out, rows.Err()
}

// EndSession deletes a browser session, so its cookie no longer opens the
// web page. Ending one that is already gone is not an error. The logout is
// written in the activity log.
func (a *Access) EndSession(tokenHash string) error {
	return a.change(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM web_sessions WHERE token_hash = ?", tokenHash); err != nil {
			return err
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "web_logout"})
	})
}

// EndSessionByID ends one session from the list of signed-in devices. found
// is false if there was none with that number.
func (a *Access) EndSessionByID(id int64) (found bool, err error) {
	err = a.change(func(tx *sql.Tx) error {
		result, err := tx.Exec("DELETE FROM web_sessions WHERE id = ?", id)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		found = true
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "web_session_ended"})
	})
	return found, err
}

// EndAllSessions ends every browser session, and every one-time code not used
// yet: "Log out all devices".
func (a *Access) EndAllSessions() (ended int64, err error) {
	err = a.change(func(tx *sql.Tx) error {
		now := a.now()
		if ended, err = endAll(tx, now); err != nil {
			return err
		}
		return logEntry(tx, now, Entry{Agent: Person, Action: "web_logout_all"})
	})
	return ended, err
}

// endCodes deletes every one-time code, so no link made before works.
func endCodes(tx *sql.Tx) error {
	_, err := tx.Exec("DELETE FROM web_logins")
	return err
}

// endAll deletes every session and every one-time code, and counts the
// sessions that had not expired. Without the codes, a link made before could
// still log a browser in.
func endAll(tx *sql.Tx, now time.Time) (int64, error) {
	var live int64
	if err := tx.QueryRow("SELECT COUNT(*) FROM web_sessions WHERE expires > ?", now.UnixNano()).Scan(&live); err != nil {
		return 0, err
	}
	if err := endCodes(tx); err != nil {
		return 0, err
	}
	_, err := tx.Exec("DELETE FROM web_sessions")
	return live, err
}

// ValidSession reports whether a browser session is known and has not
// expired.
func (a *Access) ValidSession(tokenHash string) (bool, error) {
	_, found, err := a.WebSession(tokenHash)
	return found, err
}
