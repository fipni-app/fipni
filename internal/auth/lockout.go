package auth

import (
	"sync"
	"time"
)

// Lockout stops guessing the web password. After Max wrong tries within
// Window, from one address or for one name, that address or name is locked
// for Lock: every try is refused unchecked, even with the right password.
// An address counts as Limiter's does (an IPv6 network as one); a name is
// the one typed. A try that works clears both.
//
// A try is counted before its password is checked (Try), and Clear takes the
// count back if it was right. Checking takes a while, so counting only after
// it would let every try made at the same moment through.
//
// Per name, anyone who can reach the login page can lock the person out for
// a while; the one-time link from "fipni web" still works then, as wrong
// passwords and links are counted apart. It is kept in memory: a restart clears it, and only a person
// restarts Fipni.
type Lockout struct {
	Max    int
	Window time.Duration
	Lock   time.Duration

	mu      sync.Mutex
	entries map[string]*lockEntry
}

type lockEntry struct {
	failures []time.Time // tries counted within Window, the oldest first
	until    time.Time   // locked until then; zero if not locked
}

// maxLockName is the most of a typed name that is remembered.
const maxLockName = 256

// pruneAt is how many entries are kept before old ones are forgotten.
const pruneAt = 1000

func lockKeys(remote, name string) [2]string {
	if len(name) > maxLockName {
		name = name[:maxLockName]
	}
	return [2]string{"address " + address(remote), "name " + name}
}

// Try says whether a try from remote for name may be made, and if so counts it
// as a wrong one, in one step. If not, it is locked: the try must be refused
// unchecked, and is not counted. The try that reaches Max within Window locks,
// though it may itself be made. After one that works, call Clear. remote is the
// browser's address with a port, as Limiter takes it.
func (l *Lockout) Try(remote, name string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range lockKeys(remote, name) {
		if e := l.entries[key]; e != nil && now.Before(e.until) {
			return false
		}
	}
	if l.entries == nil {
		l.entries = map[string]*lockEntry{}
	}
	if len(l.entries) >= pruneAt {
		l.prune(now)
	}
	for _, key := range lockKeys(remote, name) {
		e := l.entries[key]
		if e == nil {
			e = &lockEntry{}
			l.entries[key] = e
		}
		e.failures = recent(e.failures, now, l.Window)
		e.failures = append(e.failures, now)
		if len(e.failures) >= l.Max {
			e.until = now.Add(l.Lock)
			e.failures = nil
		}
	}
	return true
}

// Clear forgets the tries counted from remote and for name, and unlocks both,
// after a try that worked.
func (l *Lockout) Clear(remote, name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range lockKeys(remote, name) {
		delete(l.entries, key)
	}
}

// prune forgets entries with no recent try and no lock.
func (l *Lockout) prune(now time.Time) {
	for key, e := range l.entries {
		e.failures = recent(e.failures, now, l.Window)
		if len(e.failures) == 0 && !now.Before(e.until) {
			delete(l.entries, key)
		}
	}
}

func recent(failures []time.Time, now time.Time, window time.Duration) []time.Time {
	for len(failures) > 0 && now.Sub(failures[0]) >= window {
		failures = failures[1:]
	}
	return failures
}
