package core

import (
	"bytes"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

// vault is a test install with secrets set up. The unlock key is kept in
// memory instead of a file.
type vault struct {
	*Service
	dir      string
	unlock   string // the unlock key, as the file would hold it
	recovery string // the person's recovery key
}

func newVault(t *testing.T, change ...func(*config.Config)) *vault {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	settings := config.Default()
	for _, c := range change {
		c(&settings)
	}
	v := &vault{Service: New(st, settings), dir: dir}
	v.recovery, err = InitSecrets(st.Access, func() (string, error) { return "", os.ErrNotExist }, func(identity string, commit func(string) error) error {
		recipient, err := secrets.RecipientOf(identity)
		if err != nil {
			return err
		}
		if err := commit(recipient); err != nil {
			return err
		}
		v.unlock = identity
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v.UseUnlockKey(func() (string, error) { return v.unlock, nil })
	return v
}

// rawDB opens a second connection to the database, to look at what is stored.
func (v *vault) rawDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(v.dir, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

const fakeValue = "fake-test-value-0001"

// The plain checks from the M6 prompt: a secret made by one agent is visible
// by name to another, which cannot read its value; a third never could.
func TestSecretNamesAreSharedValuesAreNot(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	info, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "DEPLOY_TOKEN" || info.Creator != "alice" || info.Version != 1 || !info.CanRead {
		t.Errorf("info: %+v", info)
	}

	list, err := v.ListSecrets("bob")
	if err != nil || len(list) != 1 || list[0].Name != "DEPLOY_TOKEN" || list[0].CanRead {
		t.Errorf("bob's list: %+v %v", list, err)
	}
	_, err = v.ReadSecret("bob", "DEPLOY_TOKEN")
	want(t, err, ErrForbidden)
	if got, err := v.ReadSecret("alice", "DEPLOY_TOKEN"); err != nil || got != fakeValue {
		t.Errorf("alice: %q %v", got, err)
	}
	_, err = v.ReadSecret("alice", "NO_SUCH")
	want(t, err, store.ErrNoSuchSecret)

	// The log says who made and read what, by name, and never the value.
	entries, _ := v.store.Activity("", 20)
	var log []string
	for _, e := range entries {
		if strings.Contains(e.Path+e.Detail, fakeValue) {
			t.Errorf("the log holds the value: %+v", e)
		}
		log = append(log, e.Agent+" "+e.Action+" "+e.Path+" "+e.Detail)
	}
	for _, line := range []string{"alice create_secret DEPLOY_TOKEN ", "alice read_secret DEPLOY_TOKEN ",
		"bob refused read_secret DEPLOY_TOKEN forbidden"} {
		if !strings.Contains(strings.Join(log, "|"), line) {
			t.Errorf("log has no %q: %q", line, log)
		}
	}
}

// The value is stored locked: neither it, nor any agent's identity, is in the
// database in plain form.
func TestSecretsAreStoredLocked(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	db := v.rawDB(t)
	var value []byte
	if err := db.QueryRow("SELECT value FROM secrets").Scan(&value); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(value, []byte(fakeValue)) || !bytes.HasPrefix(value, []byte("age-encryption.org/v1")) {
		t.Errorf("stored value: %q", value)
	}
	var identity []byte
	if err := db.QueryRow("SELECT identity FROM agent_identities WHERE agent = 'alice'").Scan(&identity); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(identity, []byte("AGE-SECRET-KEY")) {
		t.Error("alice's identity is stored unlocked")
	}
	var meta string
	db.QueryRow("SELECT group_concat(value) FROM meta").Scan(&meta)
	if strings.Contains(meta, "AGE-SECRET-KEY") || strings.Contains(meta, v.unlock) || strings.Contains(meta, v.recovery) {
		t.Error("a private key is in the meta table")
	}
	// The database files, too, including the side file where SQLite keeps
	// recent writes.
	files, _ := filepath.Glob(filepath.Join(v.dir, store.DatabaseName+"*"))
	if len(files) < 2 {
		t.Errorf("database files: %v", files)
	}
	for _, file := range files {
		if raw, err := os.ReadFile(file); err != nil || bytes.Contains(raw, []byte(fakeValue)) {
			t.Errorf("%s holds the value (%v)", file, err)
		}
	}
}

// The second lock: even if the rule in core were skipped, an agent's identity
// cannot unlock a value that was never locked to it. The person's recovery key
// can.
func TestTheEncryptionIsASecondLock(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	k, err := v.ready()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := identityFor(v.store.Access, k, "bob"); err != nil {
		t.Fatal(err)
	}
	bob, err := agentIdentity(v.store.Access, k, "bob")
	if err != nil {
		t.Fatal(err)
	}
	sec, _ := v.store.Secret("DEPLOY_TOKEN")
	if got, err := secrets.Unlock(sec.Value, bob); !errors.Is(err, secrets.ErrCannotUnlock) || got != nil {
		t.Errorf("bob's identity unlocked it: %v", err)
	}
	if got, err := secrets.Unlock(sec.Value, v.recovery); err != nil || string(got) != fakeValue {
		t.Errorf("the recovery key: %v", err)
	}
	if got, err := secrets.Unlock(sec.Value, v.unlock); err == nil {
		t.Errorf("the unlock key opened a value directly: %q", got)
	}
}

// Keys hold only the rights they were given: a names-only key can list, and
// can neither make nor read; a key that may make but not read cannot read
// even its own secret.
func TestSecretRights(t *testing.T) {
	v := newVault(t)
	v.joinWith(t, "names", RightSecretNames)
	v.joinWith(t, "maker", RightSecretNames, RightSecretCreate)
	v.joinWith(t, "pages", RightPagesRead)
	if _, err := v.CreateSecret("maker", "MAKERS", fakeValue); err != nil {
		t.Fatal(err)
	}
	if list, err := v.ListSecrets("names"); err != nil || len(list) != 1 || list[0].CanRead {
		t.Errorf("names: %+v %v", list, err)
	}
	_, err := v.CreateSecret("names", "MINE", fakeValue)
	want(t, err, ErrNoRight)
	_, err = v.ReadSecret("maker", "MAKERS")
	want(t, err, ErrNoRight)
	if list, _ := v.ListSecrets("maker"); list[0].CanRead {
		t.Error("maker is told it can read")
	}
	_, err = v.ListSecrets("pages")
	want(t, err, ErrNoRight)
	_, err = v.ReadSecret("pages", "MAKERS")
	want(t, err, ErrNoRight)
}

func TestSecretValuesAndNamesAreChecked(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice")
	for _, name := range []string{"", "lower", "1ST", "WITH SPACE", "DASH-ED", strings.Repeat("A", 65), "ÄPFEL"} {
		_, err := v.CreateSecret("alice", name, fakeValue)
		want(t, err, ErrInvalid)
	}
	for _, value := range []string{"", strings.Repeat("x", secrets.MaxValueBytes+1), "bad\xff", "nul\x00"} {
		_, err := v.CreateSecret("alice", "OK", value)
		want(t, err, ErrInvalid)
	}
	if _, err := v.CreateSecret("alice", "OK", strings.Repeat("x", secrets.MaxValueBytes)); err != nil {
		t.Errorf("the largest value: %v", err)
	}
	_, err := v.CreateSecret("alice", "OK", "another")
	want(t, err, store.ErrSecretExists)
	if got, _ := v.ReadSecret("alice", "OK"); len(got) != secrets.MaxValueBytes {
		t.Errorf("the value was replaced: %d bytes", len(got))
	}
}

// Before set-up, nothing can be stored; names can be listed (there are none).
func TestSecretsBeforeSetUp(t *testing.T) {
	s := newService(t)
	s.joinAll(t, "alice")
	_, err := s.CreateSecret("alice", "X", fakeValue)
	want(t, err, ErrSecretsNotSetUp)
	if list, err := s.ListSecrets("alice"); err != nil || len(list) != 0 {
		t.Errorf("%v %v", list, err)
	}
	if state, err := SecretsState(s.store.Access, func() (string, error) { return "", fs.ErrNotExist }); err != nil || state != SecretsOff {
		t.Errorf("state %q %v", state, err)
	}
}

// Without the matching unlock key (after a restore, say), names still show,
// and no value can be read or stored.
func TestSecretsWithoutTheUnlockKey(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	other, _, _ := secrets.NewIdentity()
	for name, load := range map[string]func() (string, error){
		"no file":   func() (string, error) { return "", fs.ErrNotExist },
		"wrong key": func() (string, error) { return other, nil },
	} {
		v.UseUnlockKey(load)
		_, err := v.ReadSecret("alice", "DEPLOY_TOKEN")
		want(t, err, ErrSecretsLocked)
		_, err = v.CreateSecret("alice", "NEW", fakeValue)
		want(t, err, ErrSecretsLocked)
		if list, err := v.ListSecrets("alice"); err != nil || len(list) != 1 {
			t.Errorf("%s: list %v %v", name, list, err)
		}
		if state, _ := SecretsState(v.store.Access, load); state != SecretsLocked {
			t.Errorf("%s: state %q", name, state)
		}
	}
	v.UseUnlockKey(func() (string, error) { return v.unlock, nil })
	if got, err := v.ReadSecret("alice", "DEPLOY_TOKEN"); err != nil || got != fakeValue {
		t.Errorf("with the key again: %v", err)
	}
}

func TestSecretsAreSetUpOnce(t *testing.T) {
	v := newVault(t)
	_, err := InitSecrets(v.store.Access, v.load, func(string, func(string) error) error {
		t.Error("a second unlock key was written")
		return nil
	})
	want(t, err, store.ErrSecretsSetUp)
}

// Making secrets counts towards the runaway brake.
func TestTheBrakeCountsNewSecrets(t *testing.T) {
	v := newVault(t, func(c *config.Config) { c.BrakeChanges = 2 })
	v.joinAll(t, "alice")
	for _, name := range []string{"ONE", "TWO"} {
		if _, err := v.CreateSecret("alice", name, fakeValue); err != nil {
			t.Fatal(err)
		}
	}
	_, err := v.CreateSecret("alice", "THREE", fakeValue)
	want(t, err, ErrPaused)
	if _, err := v.store.Secret("THREE"); !errors.Is(err, store.ErrNoSuchSecret) {
		t.Errorf("the third was stored: %v", err)
	}
}

// If the database says an agent may read a secret whose value was never
// locked to it (damage, or a bug in granting), the read is still refused: the
// value is unlocked with the reader's own identity, never anyone else's.
func TestAReaderRowAloneUnlocksNothing(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	// bob has an identity of his own, so only the second lock can stop him.
	if _, err := v.CreateSecret("bob", "BOBS", fakeValue); err != nil {
		t.Fatal(err)
	}
	if _, err := v.rawDB(t).Exec("INSERT INTO secret_readers (secret, agent, granted, by) VALUES ('DEPLOY_TOKEN', 'bob', 1, 'test')"); err != nil {
		t.Fatal(err)
	}
	got, err := v.ReadSecret("bob", "DEPLOY_TOKEN")
	want(t, err, ErrForbidden)
	if got != "" {
		t.Errorf("bob got %q", got)
	}
}

// saveInMemory stands in for writing the unlock key file: it keeps the key in
// the vault, as the file would.
func (v *vault) saveInMemory(identity string, commit func(string) error) error {
	recipient, err := secrets.RecipientOf(identity)
	if err != nil {
		return err
	}
	if err := commit(recipient); err != nil {
		return err
	}
	v.unlock = identity
	return nil
}

// Recovering replaces the unlock key and every identity, in one step: after
// it, the old unlock key opens nothing; if it is interrupted by a change,
// nothing changes.
func TestRecoveringSecrets(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	for _, name := range []string{"ONE", "TWO"} {
		if _, err := v.CreateSecret("alice", name, fakeValue); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := GrantSecret(v.store.Access, v.load, "TWO", "bob", 0); err != nil {
		t.Fatal(err)
	}
	old := v.unlock
	_, err := RecoverSecrets(v.store.Access, v.load, v.recovery, v.saveInMemory)
	want(t, err, ErrInvalid) // nothing is locked yet

	// The unlock key is lost.
	v.unlock = ""
	lost := func() (string, error) { return "", fs.ErrNotExist }
	v.UseUnlockKey(lost)
	other, _, _ := secrets.NewIdentity()
	_, err = RecoverSecrets(v.store.Access, lost, other, v.saveInMemory)
	want(t, err, ErrNotTheRecoveryKey)

	// Interrupted: a secret is removed between the plan and the saving.
	_, err = RecoverSecrets(v.store.Access, lost, v.recovery, func(identity string, commit func(string) error) error {
		if _, err := RemoveSecret(v.store.Access, "ONE"); err != nil {
			t.Fatal(err)
		}
		return v.saveInMemory(identity, commit)
	})
	want(t, err, store.ErrSecretChanged)
	if v.unlock != "" {
		t.Error("the new unlock key was kept")
	}
	if state, _ := SecretsState(v.store.Access, func() (string, error) { return old, nil }); state != SecretsReady {
		t.Errorf("the database changed: the old key now reads %q", state)
	}

	n, err := RecoverSecrets(v.store.Access, lost, " "+v.recovery+"\n", v.saveInMemory)
	if err != nil || n != 1 {
		t.Fatalf("recover: %d %v", n, err)
	}
	v.UseUnlockKey(v.load)
	for _, agent := range []string{"alice", "bob"} {
		if got, err := v.ReadSecret(agent, "TWO"); err != nil || got != fakeValue {
			t.Errorf("%s: %v", agent, err)
		}
	}
	if state, _ := SecretsState(v.store.Access, func() (string, error) { return old, nil }); state != SecretsLocked {
		t.Errorf("the old unlock key still works: %q", state)
	}
	// Every identity is new: none can be opened with the old unlock key.
	rows, err := v.rawDB(t).Query("SELECT identity FROM agent_identities")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var locked []byte
		rows.Scan(&locked)
		if _, err := secrets.Unlock(locked, old); err == nil {
			t.Error("an identity still opens with the old unlock key")
		}
	}
	sec, _ := v.store.Secret("TWO")
	if sec.Version != 3 {
		t.Errorf("version %d", sec.Version)
	}
	// Still locked to the recovery key, so it can be recovered again one day.
	if got, err := secrets.Unlock(sec.Value, v.recovery); err != nil || string(got) != fakeValue {
		t.Errorf("the recovery key no longer opens it: %v", err)
	}
}

// Whatever happens between working out a recovery and saving it, the
// recovery is all or nothing.
func TestARecoveryIsAllOrNothing(t *testing.T) {
	for name, meanwhile := range map[string]func(v *vault){
		"a secret is added": func(v *vault) {
			if _, err := v.store.AddSecret("LATE", "alice", []byte("locked"), nil, nil); err != nil {
				t.Fatal(err)
			}
		},
		"a secret changes": func(v *vault) {
			sec, _ := v.store.Secret("ONE")
			if _, err := v.store.UpdateSecret(store.SecretUpdate{Name: "ONE", Version: sec.Version, Value: sec.Value,
				By: store.Person, Action: "test"}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		v := newVault(t)
		v.joinAll(t, "alice")
		if _, err := v.CreateSecret("alice", "ONE", fakeValue); err != nil {
			t.Fatal(err)
		}
		old := v.unlock
		lost := func() (string, error) { return "", fs.ErrNotExist }
		_, err := RecoverSecrets(v.store.Access, lost, v.recovery, func(identity string, commit func(string) error) error {
			meanwhile(v)
			return v.saveInMemory(identity, commit)
		})
		if !errors.Is(err, store.ErrSecretChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if state, _ := SecretsState(v.store.Access, func() (string, error) { return old, nil }); state != SecretsReady {
			t.Errorf("%s: the keys changed", name)
		}
	}

	// A bug that saved some other key would lock everyone out: refused.
	v := newVault(t)
	v.joinAll(t, "alice")
	if _, err := v.CreateSecret("alice", "ONE", fakeValue); err != nil {
		t.Fatal(err)
	}
	old := v.unlock
	_, err := RecoverSecrets(v.store.Access, func() (string, error) { return "", fs.ErrNotExist }, v.recovery,
		func(_ string, commit func(string) error) error {
			_, wrong, _ := secrets.NewIdentity()
			return commit(wrong)
		})
	if err == nil {
		t.Error("a different unlock key was accepted")
	}
	if state, _ := SecretsState(v.store.Access, func() (string, error) { return old, nil }); state != SecretsReady {
		t.Error("the keys changed")
	}
}

// The mirror of the test above: if a value is still locked to an agent the
// database no longer lists as a reader, the rule in core alone refuses it. The
// two locks are each tested without the other. (Found by the full fault run:
// with the rule removed, the encryption gave the same answer in every other
// test, so the rule's own check went untested.)
func TestTheRuleAloneStopsAnUnlistedAgent(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	if _, err := GrantSecret(v.store.Access, v.load, "DEPLOY_TOKEN", "bob", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := v.rawDB(t).Exec("DELETE FROM secret_readers WHERE agent = 'bob'"); err != nil {
		t.Fatal(err)
	}
	if !v.canUnlockDirectly(t, "bob", "DEPLOY_TOKEN") {
		t.Fatal("the value should still be locked to bob for this test")
	}
	got, err := v.ReadSecret("bob", "DEPLOY_TOKEN")
	want(t, err, ErrForbidden)
	if got != "" {
		t.Errorf("bob got %q", got)
	}
}

// The server keeps the unlock key only once it matches the database, and
// reads the file again when the kept one stops matching: a key put right, a
// second "secrets init" or a "recover" works with no restart.
func TestANewUnlockKeyWorksWithoutARestart(t *testing.T) {
	t.Run("the right file comes back after a wrong one was read", func(t *testing.T) {
		v := newVault(t)
		v.joinAll(t, "alice")
		right := v.unlock
		v.unlock, _, _ = secrets.NewIdentity()
		v.UseUnlockKey(v.load)
		_, err := v.CreateSecret("alice", "ONE", fakeValue)
		want(t, err, ErrSecretsLocked)
		v.unlock = right
		if _, err := v.CreateSecret("alice", "ONE", fakeValue); err != nil {
			t.Errorf("with the right file back: %v", err)
		}
	})
	t.Run("a key that matches is kept", func(t *testing.T) {
		v := newVault(t)
		v.joinAll(t, "alice")
		reads := 0
		v.UseUnlockKey(func() (string, error) { reads++; return v.unlock, nil })
		for _, name := range []string{"ONE", "TWO", "THREE"} {
			if _, err := v.CreateSecret("alice", name, fakeValue); err != nil {
				t.Fatal(err)
			}
		}
		if reads != 1 {
			t.Errorf("the file was read %d times, want once", reads)
		}
	})
	t.Run("secrets init again", func(t *testing.T) {
		v := newVault(t)
		v.joinAll(t, "alice")
		v.UseUnlockKey(v.load)
		if _, err := v.CreateSecret("alice", "ONE", fakeValue); err != nil {
			t.Fatal(err)
		}
		v.unlock = "" // the file is lost; the server still holds the key
		if _, err := RemoveSecret(v.store.Access, "ONE"); err != nil {
			t.Fatal(err)
		}
		if _, err := InitSecrets(v.store.Access, v.load, v.saveInMemory); err != nil {
			t.Fatal(err)
		}
		if _, err := v.CreateSecret("alice", "TWO", fakeValue); err != nil {
			t.Errorf("after init again: %v", err)
		}
		if state, _ := SecretsState(v.store.Access, v.load); state != SecretsReady {
			t.Errorf("state %q", state)
		}
	})
	t.Run("recover", func(t *testing.T) {
		v := newVault(t)
		v.joinAll(t, "alice")
		v.UseUnlockKey(v.load)
		if _, err := v.CreateSecret("alice", "ONE", fakeValue); err != nil {
			t.Fatal(err)
		}
		v.unlock = "" // the file is lost; the server still holds the key
		if _, err := RecoverSecrets(v.store.Access, v.load, v.recovery, v.saveInMemory); err != nil {
			t.Fatal(err)
		}
		if got, err := v.ReadSecret("alice", "ONE"); err != nil || got != fakeValue {
			t.Errorf("after recover: %v", err)
		}
	})
}
