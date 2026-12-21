package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"

	"github.com/fipni-app/fipni/internal/i18n"
)

// The person's web password is the one secret here that a person chooses, so
// unlike keys it can be short enough to guess. It is stored only as an
// Argon2id hash: a slow hash that also needs a lot of memory, so each guess
// costs an attacker time and memory even with a copy of the database.
//
// The settings are the first ones OWASP recommends for Argon2id (46 MiB, one
// pass, one thread). They are written into each hash, so a hash made with
// other settings still checks.
const (
	argonMemory  = 46 * 1024 // in KiB
	argonTime    = 1
	argonThreads = 1
	argonSalt    = 16
	argonKey     = 32
)

// The most a stored hash may ask for. A hash is only ever read from Fipni's
// own database, but a damaged one must not make Fipni use all the memory.
const (
	maxArgonMemory  = 256 * 1024
	maxArgonTime    = 10
	maxArgonThreads = 16
)

// ErrBadHash means a stored password hash cannot be read.
var ErrBadHash = i18n.Err("err_bad_password_hash")

// hashing lets one hash run at a time: each takes 46 MiB, and many logins at
// once must not add up to more.
var hashing sync.Mutex

type argonParams struct {
	memory  uint32
	time    uint32
	threads uint8
}

var defaultParams = argonParams{argonMemory, argonTime, argonThreads}

// HashPassword returns the Argon2id hash of a password, with a new random salt,
// in the usual text form:
//
//	$argon2id$v=19$m=47104,t=1,p=1$SALT$HASH
func HashPassword(password string) string {
	return hashWith(password, defaultParams)
}

func hashWith(password string, p argonParams) string {
	salt := make([]byte, argonSalt)
	rand.Read(salt) // never fails: Go stops the program if randomness is unavailable
	key := derive(password, salt, p, argonKey)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.memory, p.time, p.threads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

func derive(password string, salt []byte, p argonParams, n uint32) []byte {
	hashing.Lock()
	defer hashing.Unlock()
	return argon2.IDKey([]byte(password), salt, p.time, p.memory, p.threads, n)
}

// CheckPassword reports whether password matches a hash from HashPassword.
// The comparison takes the same time however much of it matches.
func CheckPassword(hash, password string) (bool, error) {
	p, salt, want, err := parseHash(hash)
	if err != nil {
		return false, err
	}
	got := derive(password, salt, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// dummyHash is checked when no password is set, or the name is wrong, so
// that a wrong name takes as long to refuse as a wrong password: the time
// does not tell which was wrong.
var dummyHash = sync.OnceValue(func() string { return HashPassword("fipni-no-such-password") })

// CheckNoPassword takes as long as CheckPassword, and always says no.
func CheckNoPassword(password string) {
	CheckPassword(dummyHash(), password)
}

func parseHash(hash string) (p argonParams, salt, key []byte, err error) {
	parts := strings.Split(hash, "$")
	// "", "argon2id", "v=19", "m=...,t=...,p=...", salt, hash
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return p, nil, nil, ErrBadHash
	}
	var memory, time, threads uint64
	if n, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil || n != 3 ||
		parts[3] != fmt.Sprintf("m=%d,t=%d,p=%d", memory, time, threads) {
		return p, nil, nil, ErrBadHash
	}
	if memory < 8 || memory > maxArgonMemory || time < 1 || time > maxArgonTime || threads < 1 || threads > maxArgonThreads {
		return p, nil, nil, ErrBadHash
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	key, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(salt) < 8 || len(key) < 16 {
		return p, nil, nil, ErrBadHash
	}
	return argonParams{uint32(memory), uint32(time), uint8(threads)}, salt, key, nil
}
