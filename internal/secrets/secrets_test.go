package secrets

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func identity(t *testing.T) (string, string) {
	t.Helper()
	id, recipient, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id, recipient
}

// A value locked to several recipients opens with any of their identities,
// and with no other.
func TestLockAndUnlock(t *testing.T) {
	aliceID, alice := identity(t)
	bobID, bob := identity(t)
	carolID, _ := identity(t)
	value := []byte("fake value for a test")

	locked, err := Lock(value, alice, bob)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(locked, value) {
		t.Fatal("the locked value holds the plain one")
	}
	for _, id := range []string{aliceID, bobID} {
		if got, err := Unlock(locked, id); err != nil || !bytes.Equal(got, value) {
			t.Errorf("unlock: %q %v", got, err)
		}
	}
	if got, err := Unlock(locked, carolID); !errors.Is(err, ErrCannotUnlock) || got != nil {
		t.Errorf("a stranger: %q %v", got, err)
	}
	if _, err := Unlock(locked, "not a key"); err == nil {
		t.Error("a broken identity was used")
	}
	if _, err := Lock(value); err == nil {
		t.Error("a value was locked to nobody")
	}
	if _, err := Lock(value, "age1notarecipient"); err == nil {
		t.Error("a broken recipient was used")
	}
	// Changing one byte of a locked value is noticed, not passed on.
	locked[len(locked)-1] ^= 1
	if _, err := Unlock(locked, aliceID); err == nil {
		t.Error("a damaged value was unlocked")
	}
}

func TestRecipientOf(t *testing.T) {
	id, recipient := identity(t)
	if got, err := RecipientOf(id); err != nil || got != recipient {
		t.Errorf("%q %v", got, err)
	}
	if got, err := RecipientOf(" " + id + "\n"); err != nil || got != recipient {
		t.Errorf("with spaces: %q %v", got, err)
	}
	if _, err := RecipientOf(recipient); err == nil {
		t.Error("a recipient was taken for an identity")
	}
}

// The unlock key file is only written if the database step works, and only
// Fipni's user can read it.
func TestUnlockKeyFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadUnlockKey(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no file: %v", err)
	}
	id, recipient := identity(t)

	refused := errors.New("the database said no")
	if err := SaveUnlockKey(dir, id, func(string) error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("commit failed: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("files were left behind: %v", entries)
	}

	var committed string
	if err := SaveUnlockKey(dir, id, func(r string) error { committed = r; return nil }); err != nil {
		t.Fatal(err)
	}
	if committed != recipient {
		t.Errorf("committed %q, want %q", committed, recipient)
	}
	if got, err := LoadUnlockKey(dir); err != nil || got != id {
		t.Errorf("load: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, UnlockFile))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("permissions %v", info.Mode().Perm())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("files: %v", entries)
	}

	if err := os.WriteFile(filepath.Join(dir, UnlockFile), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadUnlockKey(dir); err == nil || strings.Contains(err.Error(), "damaged") {
		t.Errorf("a damaged file: %v", err)
	}
}
