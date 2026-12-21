// Package secrets locks and unlocks secret values with age
// (filippo.io/age), a small, well-reviewed encryption tool. Fipni invents no
// encryption of its own: this package only chooses who a value is locked to.
//
// Two words used throughout:
//   - an identity is an age private key: it unlocks;
//   - a recipient is its public half: a value is locked to it.
//
// One value can be locked to several recipients; any one of their identities
// unlocks it. Every key here is age's classic kind (X25519), never mixed with
// another kind, which age refuses.
package secrets

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"

	"github.com/fipni-app/fipni/internal/i18n"
)

// MaxValueBytes is the largest secret value Fipni keeps.
const MaxValueBytes = 64 << 10

// UnlockFile is the name, inside the data folder, of the key Fipni uses to
// unlock agents' identities. It is never put in a backup.
const UnlockFile = "secrets.key"

// waitingKeyPrefix starts the name of a new unlock key while it waits for the
// database to expect it. Only a cut-off "fipni secrets init" or "recover"
// leaves one behind.
const waitingKeyPrefix = ".fipni-new-" + UnlockFile + "-"

// ErrCannotUnlock means none of the given identities can unlock a value.
var ErrCannotUnlock = i18n.Err("err_cannot_unlock")

// NewIdentity makes a new identity and returns it with its recipient, both as
// text.
func NewIdentity() (identity, recipient string, err error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", "", err
	}
	return id.String(), id.Recipient().String(), nil
}

// RecipientOf returns the recipient of an identity, or an error if the text is
// not an identity.
func RecipientOf(identity string) (string, error) {
	id, err := age.ParseX25519Identity(strings.TrimSpace(identity))
	if err != nil {
		return "", i18n.Err("err_not_age_key")
	}
	return id.Recipient().String(), nil
}

// Lock locks a value to every recipient given.
func Lock(value []byte, recipients ...string) ([]byte, error) {
	if len(recipients) == 0 {
		return nil, errors.New("a value must be locked to at least one recipient")
	}
	var to []age.Recipient
	for _, r := range recipients {
		parsed, err := age.ParseX25519Recipient(r)
		if err != nil {
			return nil, fmt.Errorf("a recipient cannot be read: %w", err)
		}
		to = append(to, parsed)
	}
	var out bytes.Buffer
	w, err := age.Encrypt(&out, to...)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(value); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Unlock unlocks a value with one identity.
func Unlock(locked []byte, identity string) ([]byte, error) {
	id, err := age.ParseX25519Identity(identity)
	if err != nil {
		return nil, errors.New("an identity cannot be read")
	}
	r, err := age.Decrypt(bytes.NewReader(locked), id)
	var noMatch *age.NoIdentityMatchError
	if errors.As(err, &noMatch) {
		return nil, ErrCannotUnlock
	}
	if err != nil {
		return nil, err
	}
	// A locked value is at most a little larger than the value itself.
	value, err := io.ReadAll(io.LimitReader(r, MaxValueBytes+1))
	if err != nil {
		return nil, err
	}
	if len(value) > MaxValueBytes {
		return nil, errors.New("the unlocked value is larger than any Fipni keeps")
	}
	return value, nil
}

// LoadUnlockKey reads the unlock key from a data folder. It returns
// os.ErrNotExist, wrapped, if there is none.
func LoadUnlockKey(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, UnlockFile))
	if err != nil {
		return "", err
	}
	identity := strings.TrimSpace(string(data))
	if _, err := RecipientOf(identity); err != nil {
		return "", i18n.Err("err_cannot_read", UnlockFile, err)
	}
	return identity, nil
}

// SaveUnlockKey writes a new unlock key into a data folder, readable only by
// Fipni's user. It writes a temporary file, then calls commit, which records
// the key's recipient in the database; only if that works does the file take
// its name. So the database decides: two commands at once, or a crash, never
// leave a key file the database does not expect, and a key in use is only
// replaced when commit says so.
func SaveUnlockKey(dir, identity string, commit func(recipient string) error) error {
	recipient, err := RecipientOf(identity)
	if err != nil {
		return err
	}
	random := make([]byte, 8)
	rand.Read(random) // never fails: Go stops the program if randomness is unavailable
	// Not ".fipni-tmp-": every start removes those, and a start could come
	// between the database expecting this key and the file taking its name.
	temp := filepath.Join(dir, waitingKeyPrefix+hex.EncodeToString(random))
	f, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(temp) // does nothing once renamed
	if _, err := f.WriteString(identity + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := commit(recipient); err != nil {
		return err
	}
	if err := os.Rename(temp, filepath.Join(dir, UnlockFile)); err != nil {
		return i18n.Err("err_unlock_key_unsaved", err)
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync() // on Windows a folder cannot be forced to disk; nothing to do
		d.Close()
	}
	return nil
}
