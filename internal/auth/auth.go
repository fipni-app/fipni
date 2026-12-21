// Package auth makes and recognizes keys and invite codes, and carries the
// name of the calling agent through a request.
//
// Keys and codes are long random strings. Only their SHA-256 fingerprints are
// stored. A slow password hash is not needed: there are too many possible
// values to guess.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	keyPrefix     = "fipni_key_"
	invitePrefix  = "fipni_invite_"
	loginPrefix   = "fipni_login_"   // the person's one-time link to the web page
	sessionPrefix = "fipni_session_" // a browser's session on the web page
	keyBytes      = 32
	inviteBytes   = 20
	loginBytes    = 20
	sessionBytes  = 32
)

// oldKeyPrefix starts the keys made before the program was renamed from Fifi.
// They still work, so agents need no new key; new keys never use it.
const oldKeyPrefix = "fifi_key_"

func random(prefix string, n int) string {
	b := make([]byte, n)
	rand.Read(b) // never fails: Go stops the program if randomness is unavailable
	return prefix + hex.EncodeToString(b)
}

// NewKey makes an agent key.
func NewKey() string { return random(keyPrefix, keyBytes) }

// NewInviteCode makes a one-time invite code.
func NewInviteCode() string { return random(invitePrefix, inviteBytes) }

// NewLoginCode makes a one-time code for the person's web page link.
func NewLoginCode() string { return random(loginPrefix, loginBytes) }

// NewSession makes a browser's session for the web page.
func NewSession() string { return random(sessionPrefix, sessionBytes) }

// Fingerprint is what gets stored in place of a key or code.
func Fingerprint(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func shaped(value, prefix string, n int) bool {
	rest, ok := strings.CutPrefix(value, prefix)
	return ok && len(rest) == 2*n && strings.Trim(rest, "0123456789abcdef") == ""
}

// LooksLikeKey reports whether a value has the form of a key, new or old.
func LooksLikeKey(value string) bool {
	return shaped(value, keyPrefix, keyBytes) || shaped(value, oldKeyPrefix, keyBytes)
}

// LooksLikeInviteCode reports whether a value has the form of an invite code.
func LooksLikeInviteCode(value string) bool { return shaped(value, invitePrefix, inviteBytes) }

// LooksLikeLoginCode reports whether a value has the form of a web page login code.
func LooksLikeLoginCode(value string) bool { return shaped(value, loginPrefix, loginBytes) }

// LooksLikeSession reports whether a value has the form of a web page session.
func LooksLikeSession(value string) bool { return shaped(value, sessionPrefix, sessionBytes) }

type contextKey struct{}

// WithAgent records who a request comes from. Only the front door
// (internal/server) calls it, after checking the key.
func WithAgent(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, contextKey{}, name)
}

// Agent returns who a request comes from, or "".
func Agent(ctx context.Context) string {
	name, _ := ctx.Value(contextKey{}).(string)
	return name
}

// Limiter counts recent failures, to slow down guessing where no key is
// needed yet: joining, and logging in to the web page. Codes are far too long
// to guess; this keeps a flood from filling the log and the processor.
//
// Each address has a count of its own, so one that keeps failing does not make
// the others wait. A ceiling for all of them together stops a flood from many
// addresses, and bounds how many failures are remembered.
type Limiter struct {
	Max    int // failures allowed in each Window, for one address
	MaxAll int // the same, for all addresses together
	Window time.Duration

	mu       sync.Mutex
	failures []failure // the oldest first
}

type failure struct {
	at   time.Time
	from string
}

// Allowed reports whether another try may be made now. remote is where the
// connection comes from: http.Request.RemoteAddr, never a header, which can
// claim anything.
//
// Asking and counting (Record) are two steps, so tries made at the same moment
// can all be let through. Where that matters, as for passwords, use Try.
func (l *Limiter) Allowed(remote string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.allowed(address(remote))
}

// Try asks and counts in one step: if another try may be made now, it counts
// it at once, before anyone knows whether it works. So of many tries made at
// the same moment, no more get through than of as many made one by one. A try
// that is refused is not counted. remote is as for Allowed.
func (l *Limiter) Try(remote string) bool {
	from := address(remote)
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.allowed(from) {
		return false
	}
	l.failures = append(l.failures, failure{time.Now(), from})
	return true
}

// Worked takes back the count of one try from remote (the newest), after a
// try that Try let through has worked: only failures slow an address down.
func (l *Limiter) Worked(remote string) {
	from := address(remote)
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, f := range slices.Backward(l.failures) {
		if f.from == from {
			l.failures = slices.Delete(l.failures, i, i+1)
			return
		}
	}
}

// allowed forgets failures older than the window, and says whether from may
// try. l.mu is held.
func (l *Limiter) allowed(from string) bool {
	for len(l.failures) > 0 && time.Since(l.failures[0].at) > l.Window {
		l.failures = l.failures[1:]
	}
	if len(l.failures) >= l.MaxAll {
		return false
	}
	count := 0
	for _, f := range l.failures {
		if f.from == from {
			count++
		}
	}
	return count < l.Max
}

// Record counts a try that failed; one that worked is not counted.
func (l *Limiter) Record(remote string, ok bool) {
	if ok {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failures = append(l.failures, failure{time.Now(), address(remote)})
}

// address is what counts as one address: an IPv4 address itself, and an IPv6
// address's network, its first half, since one device can use any number of
// addresses within it. What is not an address at all counts as one together.
func address(remote string) string {
	at, err := netip.ParseAddrPort(remote)
	if err != nil {
		return ""
	}
	ip := at.Addr().Unmap() // an IPv4 address can be written as an IPv6 one
	if ip.Is4() {
		return ip.String()
	}
	network, err := ip.Prefix(64)
	if err != nil {
		return ""
	}
	return network.String()
}
