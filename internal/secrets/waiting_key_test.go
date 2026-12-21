package secrets

import (
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// A start of the server can come while a new unlock key waits for the
// database to expect it (a person's "secrets init" or "recover" runs without
// the data folder's lock). The start must leave the waiting file alone, or
// the database would expect a key that no file holds.
func TestAStartLeavesTheWaitingUnlockKeyAlone(t *testing.T) {
	dir := t.TempDir()
	id, recipient := identity(t)
	err := SaveUnlockKey(dir, id, func(got string) error {
		if got != recipient {
			t.Errorf("recipient %q", got)
		}
		s, err := store.Open(dir) // a start, in the gap
		if err != nil {
			return err
		}
		return s.Close()
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if got, err := LoadUnlockKey(dir); err != nil || got != id {
		t.Errorf("the key was not saved: %v", err)
	}
}
