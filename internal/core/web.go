package core

import (
	"time"

	"github.com/fipni-app/fipni/internal/auth"
	"github.com/fipni-app/fipni/internal/store"
)

// The person's read-only web page logs in with a one-time link that only a
// person can make, with "fipni web" on Fipni's computer (the maintainer's
// decision for M9). Agents that run commands as the person's own user cannot
// open Fipni's data, so they cannot make one; and an agent key never opens the
// web page.
const (
	WebLinkLife    = 10 * time.Minute // how long a login link works, once
	WebSessionLife = 12 * time.Hour   // how long a browser stays logged in
)

// NewWebLink makes a one-time login code for the web page. Only the
// person's command calls it: there is no route to it in REST or MCP.
func NewWebLink(a *store.Access, now time.Time) (code string, expires time.Time, err error) {
	code, expires = auth.NewLoginCode(), now.Add(WebLinkLife)
	return code, expires, a.SaveLoginCode(auth.Fingerprint(code), expires)
}

// WebLogin trades a login code for a browser session. It fails with
// store.ErrBadLogin for a code that is wrong, used or expired.
func (s *Service) WebLogin(code string) (session string, expires time.Time, err error) {
	if !auth.LooksLikeLoginCode(code) {
		return "", time.Time{}, store.ErrBadLogin
	}
	session, expires = auth.NewSession(), s.store.Now().Add(WebSessionLife)
	if err := s.store.UseLoginCode(auth.Fingerprint(code), auth.Fingerprint(session), expires); err != nil {
		return "", time.Time{}, err
	}
	return session, expires, nil
}

// WebSession reports whether a browser's session lets it see the web page.
func (s *Service) WebSession(session string) (bool, error) {
	if !auth.LooksLikeSession(session) {
		return false, nil
	}
	return s.store.ValidSession(auth.Fingerprint(session))
}

// WebLogout ends a browser session, so replaying its cookie no longer opens
// the web page. A value that is not a session is ignored.
func (s *Service) WebLogout(session string) error {
	if !auth.LooksLikeSession(session) {
		return nil
	}
	return s.store.EndSession(auth.Fingerprint(session))
}
