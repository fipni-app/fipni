package core

import (
	"crypto/subtle"
	"errors"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// The person's web page has two ways in, and only a person can open either:
//
//   - a one-time link from "fipni web", a command on Fipni's computer (the
//     maintainer's decision for M9). Agents that run commands as the person's
//     own user cannot open Fipni's data, so they cannot make one;
//   - a name and password, set with "fipni web password" (also a person's
//     command) or once, on the first-run setup page, which needs a one-time
//     link too (Batch 2).
//
// An agent key never opens the web page.
const (
	WebLinkLife      = 10 * time.Minute    // how long a login link works, once
	WebSetupLinkLife = time.Hour           // the setup link "fipni serve" shows in a terminal
	WebSessionLife   = 30 * 24 * time.Hour // how long a browser stays logged in
)

// The rules for the web name and password.
const (
	MaxWebName        = 64
	MinWebPassword    = 10
	MaxWebPassword    = 256
	maxWebPasswordLen = 4 * MaxWebPassword // in bytes: no longer password is hashed at all
)

// Errors about the web name and password.
var (
	ErrWebName          = i18n.Err("err_web_name", MaxWebName)
	ErrWebPasswordShort = i18n.Err("err_web_password_short", MinWebPassword)
	ErrWebPasswordLong  = i18n.Err("err_web_password_long", MaxWebPassword)
)

// CheckWebName checks a name for the web page: 1 to MaxWebName characters,
// no spaces at either end, and nothing invisible.
func CheckWebName(name string) error {
	n := utf8.RuneCountInString(name)
	if n == 0 || n > MaxWebName || !utf8.ValidString(name) || strings.TrimSpace(name) != name ||
		strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return ErrWebName
	}
	return nil
}

// CheckWebPassword checks a new password: at least MinWebPassword characters,
// at most MaxWebPassword.
func CheckWebPassword(password string) error {
	n := utf8.RuneCountInString(password)
	switch {
	case n < MinWebPassword:
		return ErrWebPasswordShort
	case n > MaxWebPassword || !utf8.ValidString(password):
		return ErrWebPasswordLong
	}
	return nil
}

// WebClient is what the web page knows about a browser: its address (see
// web.clientAddress), what it says it is, and the session its cookie holds,
// if any. When it logs in again, that session ends.
type WebClient struct {
	Address         string
	Browser, System string
	Session         string
}

func (c WebClient) session(token string, how string, now time.Time) store.NewSession {
	s := store.NewSession{TokenHash: auth.Fingerprint(token), Expires: now.Add(WebSessionLife),
		Address: c.Address, Browser: c.Browser, System: c.System, How: how}
	if auth.LooksLikeSession(c.Session) {
		s.Replaces = auth.Fingerprint(c.Session)
	}
	return s
}

// NewWebLink makes a one-time login code for the web page. Only the
// person's command calls it: there is no route to it in REST or MCP.
func NewWebLink(a *store.Access, now time.Time) (code string, expires time.Time, err error) {
	return newWebCode(a, now, WebLinkLife)
}

// NewWebSetupLink makes the one-time code that "fipni serve" shows in a
// terminal while no web password is set. It lasts longer than a link from
// "fipni web": the person may read it some time after starting the server.
func NewWebSetupLink(a *store.Access, now time.Time) (code string, expires time.Time, err error) {
	return newWebCode(a, now, WebSetupLinkLife)
}

func newWebCode(a *store.Access, now time.Time, life time.Duration) (string, time.Time, error) {
	code, expires := auth.NewLoginCode(), now.Add(life)
	return code, expires, a.SaveLoginCode(auth.Fingerprint(code), expires)
}

// SetWebPassword sets or changes the web page's name and password. Only the
// person's command calls it ("fipni web password"). Every browser is logged
// out in the same step; ended is how many were logged in.
func SetWebPassword(a *store.Access, name, password string) (ended int64, err error) {
	if err := CheckWebChange(name, password); err != nil {
		return 0, err
	}
	return a.SetWebAdmin(name, auth.HashPassword(password))
}

// WebPasswordSet says whether the web page has a name and password yet. While
// it has none, the first-run setup page is open (to a one-time link).
func (s *Service) WebPasswordSet() (bool, error) {
	_, _, found, err := s.store.WebAdmin()
	return found, err
}

// WebLogin trades a login code for a browser session. It fails with
// store.ErrBadLogin for a code that is wrong, used or expired.
func (s *Service) WebLogin(code string, c WebClient) (session string, expires time.Time, err error) {
	if !auth.LooksLikeLoginCode(code) {
		return "", time.Time{}, store.ErrBadLogin
	}
	session = auth.NewSession()
	started := c.session(session, store.HowLink, s.store.Now())
	if err := s.store.UseLoginCode(auth.Fingerprint(code), started); err != nil {
		return "", time.Time{}, err
	}
	return session, started.Expires, nil
}

// WebSetupCode reports whether a code would open the first-run setup page:
// it is known, has not expired, and no password is set yet. It uses nothing
// up.
func (s *Service) WebSetupCode(code string) (bool, error) {
	if set, err := s.WebPasswordSet(); err != nil || set {
		return false, err
	}
	if !auth.LooksLikeLoginCode(code) {
		return false, nil
	}
	return s.store.LoginCodeValid(auth.Fingerprint(code))
}

// WebSetup is the first-run setup page: with a one-time code, it sets the
// web page's name and password and logs this browser in, all in one step.
// The name and password are checked before the code is used up. It fails
// with store.ErrWebAdminSet once a password is set, and with
// store.ErrBadLogin for a code that is wrong, used or expired.
func (s *Service) WebSetup(code, name, password string, c WebClient) (session string, expires time.Time, err error) {
	if !auth.LooksLikeLoginCode(code) {
		return "", time.Time{}, store.ErrBadLogin
	}
	if err := CheckWebName(name); err != nil {
		return "", time.Time{}, err
	}
	if err := CheckWebPassword(password); err != nil {
		return "", time.Time{}, err
	}
	if set, err := s.WebPasswordSet(); err != nil {
		return "", time.Time{}, err
	} else if set {
		return "", time.Time{}, store.ErrWebAdminSet
	}
	session = auth.NewSession()
	started := c.session(session, store.HowSetup, s.store.Now())
	if err := s.store.SetupWebAdmin(auth.Fingerprint(code), name, auth.HashPassword(password), started); err != nil {
		return "", time.Time{}, err
	}
	return session, started.Expires, nil
}

// WebPasswordLogin checks a name and password from the login page and, if
// they match, starts a browser session. Anything else fails with
// store.ErrBadLogin, and takes as long whether the name or the password was
// wrong. Every try is recorded for the health page; a wrong name is
// recorded as "", since it could be a password typed in the wrong box.
// A password that is changed while it is being checked is wrong too.
// The lockout after wrong tries is the web page's (web.lockout): it asks,
// and counts the try, before calling this.
func (s *Service) WebPasswordLogin(name, password string, c WebClient) (session string, expires time.Time, err error) {
	user, hash, found, err := s.store.WebAdmin()
	if err != nil {
		return "", time.Time{}, err
	}
	known := found && subtle.ConstantTimeCompare([]byte(name), []byte(user)) == 1
	ok := false
	switch {
	case len(password) > maxWebPasswordLen:
		// Too long to be the password: refused without the work of a hash.
	case known:
		if ok, err = auth.CheckPassword(hash, password); err != nil {
			return "", time.Time{}, err
		}
	default:
		auth.CheckNoPassword(password)
	}
	session = auth.NewSession()
	started := c.session(session, store.HowPassword, s.store.Now())
	if ok {
		// The hash goes along: if the password was changed since it was read,
		// this one is no longer right, and starts no session.
		err := s.store.StartWebSession(started, user, hash)
		if err == nil {
			return session, started.Expires, nil
		}
		if !errors.Is(err, store.ErrBadLogin) {
			return "", time.Time{}, err
		}
	}
	event := store.LoginEvent{At: s.store.Now(), Address: c.Address, How: store.HowPassword, Outcome: store.LoginFailed}
	if known {
		event.Username = user
	}
	if err := s.store.RecordLogin(event); err != nil {
		return "", time.Time{}, err
	}
	return "", time.Time{}, store.ErrBadLogin
}

// WebLoginLocked records a try to log in that the lockout refused unchecked.
// The name is kept only if it is the web page's.
func (s *Service) WebLoginLocked(name string, c WebClient) error {
	user, _, found, err := s.store.WebAdmin()
	if err != nil {
		return err
	}
	event := store.LoginEvent{At: s.store.Now(), Address: c.Address, How: store.HowPassword, Outcome: store.LoginLocked}
	if found && subtle.ConstantTimeCompare([]byte(name), []byte(user)) == 1 {
		event.Username = user
	}
	return s.store.RecordLogin(event)
}

// WebAdminName is the web page's name; found is false while no password is set.
func (s *Service) WebAdminName() (name string, found bool, err error) {
	name, _, found, err = s.store.WebAdmin()
	return name, found, err
}

// WebConfirm checks the web password again, before a change on the web page that
// asks for it: a browser's session alone, which another program on the person's
// computer might copy, is then not enough. A wrong one fails with
// store.ErrBadLogin and is recorded for the health page, as a wrong login is. The
// lockout is the web page's here too: it asks, and counts the try, before
// calling this. The proof is for the change itself, which looks at it again. A
// right password fails with store.ErrWebSessionOver if this browser was logged
// out, or the password changed, while it was being checked.
func (s *Service) WebConfirm(password string, c WebClient) (store.WebProof, error) {
	user, hash, found, err := s.store.WebAdmin()
	if err != nil {
		return store.WebProof{}, err
	}
	if found && len(password) <= maxWebPasswordLen {
		ok, err := auth.CheckPassword(hash, password)
		if err != nil {
			return store.WebProof{}, err
		}
		if ok {
			proof := store.WebProof{Session: auth.Fingerprint(c.Session), Hash: hash}
			return proof, s.WebProofHolds(proof)
		}
	}
	if err := s.store.RecordLogin(store.LoginEvent{At: s.store.Now(), Username: user, Address: c.Address,
		How: store.HowConfirm, Outcome: store.LoginFailed}); err != nil {
		return store.WebProof{}, err
	}
	return store.WebProof{}, store.ErrBadLogin
}

// WebLinkProof is the proof of a browser that a one-time link has just let in,
// while no password is set (WebFreshLink). It holds for as long as that is so.
func (s *Service) WebLinkProof(session string) store.WebProof {
	return store.WebProof{Session: auth.Fingerprint(session), LinkLife: WebLinkLife}
}

// WebProofHolds fails with store.ErrWebSessionOver if what a change was
// confirmed with does not hold any more.
func (s *Service) WebProofHolds(p store.WebProof) error { return s.store.WebProofHolds(p) }

// WebConfirmLocked records a password that the lockout refused unchecked.
func (s *Service) WebConfirmLocked(c WebClient) error {
	user, _, _, err := s.store.WebAdmin()
	if err != nil {
		return err
	}
	return s.store.RecordLogin(store.LoginEvent{At: s.store.Now(), Username: user, Address: c.Address,
		How: store.HowConfirm, Outcome: store.LoginLocked})
}

// CheckWebChange says what is wrong with a new name or password, or nil.
func CheckWebChange(name, password string) error {
	if err := CheckWebName(name); err != nil {
		return err
	}
	return CheckWebPassword(password)
}

// WebChangePassword sets or changes the web page's name and password from the
// web page itself, with the proof from WebConfirm (or WebLinkProof) that this is
// the person. This browser gets a new session; every other one is logged out, and
// every one-time link not opened yet stops working, as with "fipni web password".
// It fails with store.ErrWebSessionOver if the proof does not hold any more.
func (s *Service) WebChangePassword(name, password string, proof store.WebProof, c WebClient) (session string, expires time.Time, err error) {
	if err := CheckWebChange(name, password); err != nil {
		return "", time.Time{}, err
	}
	now, found, err := s.WebSession(c.Session)
	if err == nil && !found {
		err = store.ErrWebSessionOver
	}
	if err != nil {
		return "", time.Time{}, err
	}
	session = auth.NewSession()
	started := c.session(session, now.How, s.store.Now())
	if err := s.store.ChangeWebAdmin(name, auth.HashPassword(password), proof, started); err != nil {
		return "", time.Time{}, err
	}
	return session, started.Expires, nil
}

// WebFreshLink says until when a session stands in for the web password while
// none is set: one that a one-time link from "fipni web" started, for as long as
// such a link lasts. Only the user Fipni runs as can make a link, so a new one is
// as good a proof that this is the person as the password would be. fresh is
// false for any other session.
func (s *Service) WebFreshLink(session string) (until time.Time, fresh bool, err error) {
	w, found, err := s.WebSession(session)
	if err != nil || !found || !w.FreshLink(WebLinkLife, s.store.Now()) {
		return time.Time{}, false, err
	}
	return w.Created.Add(WebLinkLife), true, nil
}

// WebLoginEvents are the recent tries to log in to the web page, newest
// first, for the health page.
func (s *Service) WebLoginEvents() ([]store.LoginEvent, error) { return s.store.LoginEvents() }

// WebSession returns a browser's session, if its token is a live one.
func (s *Service) WebSession(session string) (store.WebSession, bool, error) {
	if !auth.LooksLikeSession(session) {
		return store.WebSession{}, false, nil
	}
	return s.store.WebSession(auth.Fingerprint(session))
}

// WebSessions are the browsers logged in now, for the list of signed-in
// devices.
func (s *Service) WebSessions() ([]store.WebSession, error) { return s.store.WebSessions() }

// WebEndSession ends one browser's session, by its number in the list of
// signed-in devices. found is false if there was none.
func (s *Service) WebEndSession(id int64) (found bool, err error) { return s.store.EndSessionByID(id) }

// WebLogoutAll ends every browser's session, this one's too.
func (s *Service) WebLogoutAll() (ended int64, err error) { return s.store.EndAllSessions() }

// WebLogout ends a browser session, so replaying its cookie no longer opens
// the web page. A value that is not a session is ignored.
func (s *Service) WebLogout(session string) error {
	if !auth.LooksLikeSession(session) {
		return nil
	}
	return s.store.EndSession(auth.Fingerprint(session))
}

// PersonLog writes in the activity log what the person did on the web page. No
// agent door leads here.
func (s *Service) PersonLog(action, detail string) error {
	return s.store.Log(store.Entry{Agent: store.Person, Action: action, Detail: detail})
}

// TrustedProxies are the reverse proxies whose word the web page takes for a
// browser's address (trusted_proxies in config.json).
func (s *Service) TrustedProxies() []netip.Prefix { return s.live.Load().proxies }
