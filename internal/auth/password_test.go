package auth

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

// A password checks against its own hash, and nothing else does: not a
// password one letter off, a longer one, or an empty one.
func TestPasswordHashChecks(t *testing.T) {
	const password = "correct horse battery"
	hash := HashPassword(password)
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=47104,t=1,p=1$") {
		t.Fatalf("hash %q: not Argon2id with the chosen settings", hash)
	}
	if strings.Contains(hash, password) {
		t.Fatal("the hash holds the password")
	}
	if ok, err := CheckPassword(hash, password); err != nil || !ok {
		t.Fatalf("the right password: %v, %v", ok, err)
	}
	for _, wrong := range []string{"correct horse batterz", "Correct horse battery", password + " ", "", "correct horse"} {
		if ok, err := CheckPassword(hash, wrong); err != nil || ok {
			t.Errorf("%q: %v, %v", wrong, ok, err)
		}
	}
}

// Each hash gets its own salt: the same password twice gives two hashes, so a
// copy of the database does not show that two passwords are the same.
func TestPasswordHashSalted(t *testing.T) {
	one, two := HashPassword("the same password"), HashPassword("the same password")
	if one == two {
		t.Fatal("the same password gave the same hash twice")
	}
	saltOf := func(h string) string { return strings.Split(h, "$")[4] }
	if saltOf(one) == saltOf(two) {
		t.Fatal("the same salt twice")
	}
	if n, _ := base64.RawStdEncoding.DecodeString(saltOf(one)); len(n) != argonSalt {
		t.Fatalf("salt of %d bytes", len(n))
	}
}

// A hash made elsewhere with Argon2id is checked with the settings written
// in it. The vector is the reference implementation's, as in golang.org/x/crypto's
// own tests ("password", salt "somesalt", t=3, m=256 KiB, p=2): it also shows
// that the hash really is Argon2id, not Argon2i or Argon2d.
func TestPasswordKnownAnswer(t *testing.T) {
	key, err := hex.DecodeString("4668d30ac4187e6878eedeacf0fd83c5a0a30db2cc16ef0b")
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawStdEncoding
	hash := "$argon2id$v=19$m=256,t=3,p=2$" + b64.EncodeToString([]byte("somesalt")) + "$" + b64.EncodeToString(key)
	if ok, err := CheckPassword(hash, "password"); err != nil || !ok {
		t.Fatalf("the reference vector does not check: %v, %v", ok, err)
	}
	if ok, _ := CheckPassword(hash, "passwore"); ok {
		t.Fatal("a wrong password checks against the reference vector")
	}
	// The same key with other settings written in front is another hash.
	other := strings.Replace(hash, "t=3", "t=2", 1)
	if ok, _ := CheckPassword(other, "password"); ok {
		t.Fatal("the settings written in the hash are not used")
	}
}

// A damaged or foreign hash is an error, never a match, and never makes
// Fipni use more memory or time than the limits.
func TestPasswordBadHash(t *testing.T) {
	good := HashPassword("a good password")
	parts := strings.Split(good, "$")
	for name, hash := range map[string]string{
		"empty":         "",
		"plain text":    "a good password",
		"argon2i":       strings.Replace(good, "$argon2id$", "$argon2i$", 1),
		"old version":   strings.Replace(good, "$v=19$", "$v=16$", 1),
		"too much RAM":  strings.Replace(good, "m=47104", "m=999999999", 1),
		"too long":      strings.Replace(good, "t=1,", "t=99,", 1),
		"no threads":    strings.Replace(good, "p=1", "p=0", 1),
		"extra":         good + "$more",
		"short key":     strings.Join(append(parts[:5:5], "AAAA"), "$"),
		"bad base64":    strings.Join(append(parts[:5:5], "!!!!"), "$"),
		"settings junk": strings.Replace(good, "p=1$", "p=1x$", 1),
	} {
		if ok, err := CheckPassword(hash, "a good password"); ok || !errors.Is(err, ErrBadHash) {
			t.Errorf("%s: %v, %v", name, ok, err)
		}
	}
}

// With no password to check against, the answer is always no.
func TestCheckNoPassword(t *testing.T) {
	CheckNoPassword("anything at all") // only must not panic, and takes a hash's time
	if ok, err := CheckPassword(dummyHash(), "anything at all"); ok || err != nil {
		t.Fatalf("the stand-in hash: %v, %v", ok, err)
	}
}
