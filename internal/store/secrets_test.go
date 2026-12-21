package store

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The store guards these itself too, in one transaction, in case two
// commands race past the checks in core.
func TestSecretsAreSetUpOnlyOnce(t *testing.T) {
	s := open(t, t.TempDir())
	if err := s.SetUpSecrets("unlock-1", "recovery-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUpSecrets("unlock-2", "recovery-2"); !errors.Is(err, ErrSecretsSetUp) {
		t.Errorf("second: %v", err)
	}
	if unlock, recovery, err := s.SecretsSetup(); err != nil || unlock != "unlock-1" || recovery != "recovery-1" {
		t.Errorf("%q %q %v", unlock, recovery, err)
	}
}

func TestASecretIsNeverOverwrittenByAdding(t *testing.T) {
	s := open(t, t.TempDir())
	if _, err := s.AddSecret("X", "alice", []byte("first"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSecret("X", "bob", []byte("second"), nil, nil); !errors.Is(err, ErrSecretExists) {
		t.Errorf("second: %v", err)
	}
	got, err := s.Secret("X")
	if err != nil || got.Creator != "alice" || !bytes.Equal(got.Value, []byte("first")) {
		t.Errorf("%+v %v", got, err)
	}
}

// Two processes making an agent's identity at once end up with the same one.
func TestTheFirstAgentIdentityStays(t *testing.T) {
	s := open(t, t.TempDir())
	first, err := s.AddAgentIdentity(AgentIdentity{"alice", "r1", []byte("i1")})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.AddAgentIdentity(AgentIdentity{"alice", "r2", []byte("i2")})
	if err != nil || second.Recipient != "r1" || first.Recipient != "r1" {
		t.Errorf("%+v %+v %v", first, second, err)
	}
}

// The store checks the version and the request itself, in the same step as
// the change, so two commands at once cannot both succeed.
func TestUpdateSecretChecksVersionAndRequest(t *testing.T) {
	s := open(t, t.TempDir())
	if _, err := s.AddSecret("X", "alice", []byte("v1"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSecret(SecretUpdate{Name: "X", Version: 1, Value: []byte("v2"), By: Person, Action: "t"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSecret(SecretUpdate{Name: "X", Version: 1, Value: []byte("late"), By: Person, Action: "t"}); !errors.Is(err, ErrSecretChanged) {
		t.Errorf("an old version: %v", err)
	}
	if _, err := s.UpdateSecret(SecretUpdate{Name: "Y", Version: 1, Value: []byte("x"), By: Person, Action: "t"}); !errors.Is(err, ErrNoSuchSecret) {
		t.Errorf("no such secret: %v", err)
	}
	p, err := s.RequestApproval(Approval{Agent: "bob", Action: "grant_secret", Path: "X", Revision: 2, Change: `{"reader":"bob"}`}, time.Hour, 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(p.ID, false); err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateSecret(SecretUpdate{Name: "X", Version: 2, Value: []byte("v3"), AddReader: "bob", By: Person, Action: "t", Approval: p.ID})
	if !errors.Is(err, ErrNotWaiting) {
		t.Errorf("a denied request: %v", err)
	}
	if got, _ := s.Secret("X"); got.Version != 2 || len(got.Readers) != 0 || !bytes.Equal(got.Value, []byte("v2")) {
		t.Errorf("something changed: %+v", got)
	}
}

// A fresh start is only for a data folder with no secrets left.
func TestAFreshStartNeedsNoSecretsLeft(t *testing.T) {
	s := open(t, t.TempDir())
	if err := s.SetUpSecrets("unlock-1", "recovery-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSecret("X", "alice", []byte("locked"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.ResetSecrets("unlock-2", "recovery-2"); !errors.Is(err, ErrSecretsSetUp) {
		t.Errorf("with a secret left: %v", err)
	}
	if unlock, _, _ := s.SecretsSetup(); unlock != "unlock-1" {
		t.Errorf("the keys changed: %q", unlock)
	}
	if _, err := s.RemoveSecret("X"); err != nil {
		t.Fatal(err)
	}
	if err := s.ResetSecrets("unlock-2", "recovery-2"); err != nil {
		t.Fatal(err)
	}
	if unlock, recovery, _ := s.SecretsSetup(); unlock != "unlock-2" || recovery != "recovery-2" {
		t.Errorf("%q %q", unlock, recovery)
	}
}

// A person allows "fipni run" to hand out a secret, once. The allowance is
// that one secret's own: it is given to the secret the person was shown and
// no other, it stays through a change of value, and it ends with the secret,
// so a new secret under the same name starts without it.
func TestTheRunAllowanceIsTheSecretsOwn(t *testing.T) {
	s := open(t, t.TempDir())
	clock := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	made := must[Secret](t)(s.AddSecret("X", "alice", []byte("v1"), nil, nil))
	if !made.RunAllowed.IsZero() {
		t.Errorf("a new secret is allowed: %v", made.RunAllowed)
	}

	if _, err := s.AllowRun("NO_SUCH", made.Created); !errors.Is(err, ErrNoSuchSecret) {
		t.Errorf("a secret that is not there: %v", err)
	}
	// The person was shown a secret made at another moment: not this one.
	if _, err := s.AllowRun("X", made.Created.Add(time.Nanosecond)); !errors.Is(err, ErrSecretChanged) {
		t.Errorf("another secret than the one shown: %v", err)
	}
	if got := must[Secret](t)(s.Secret("X")); !got.RunAllowed.IsZero() {
		t.Errorf("allowed by a refused call: %v", got.RunAllowed)
	}

	if already, err := s.AllowRun("X", made.Created); err != nil || already {
		t.Fatalf("allowing: %v %v", already, err)
	}
	allowed := must[Secret](t)(s.Secret("X")).RunAllowed
	if allowed.IsZero() {
		t.Fatal("not allowed after allowing")
	}
	if already, err := s.AllowRun("X", made.Created); err != nil || !already {
		t.Errorf("a second time: %v %v", already, err)
	}
	if got := must[Secret](t)(s.Secret("X")).RunAllowed; !got.Equal(allowed) {
		t.Errorf("the second time moved the date: %v, was %v", got, allowed)
	}
	logged := 0
	for _, e := range must[[]Entry](t)(s.Activity(Person, 20)) {
		if e.Action == "run_allow" && e.Path == "X" {
			logged++
		}
	}
	if logged != 1 {
		t.Errorf("logged %d times", logged)
	}

	// A new value keeps it, and the list shows it.
	must[Secret](t)(s.UpdateSecret(SecretUpdate{Name: "X", Version: 1, Value: []byte("v2"), By: Person, Action: "t"}))
	if list := must[[]Secret](t)(s.Secrets()); len(list) != 1 || !list[0].RunAllowed.Equal(allowed) {
		t.Errorf("after a change of value: %+v", list)
	}

	// Removed and made again: the new secret starts without it, and what was
	// shown of the old one no longer fits.
	if _, err := s.RemoveSecret("X"); err != nil {
		t.Fatal(err)
	}
	again := must[Secret](t)(s.AddSecret("X", "bob", []byte("v3"), nil, nil))
	if !again.RunAllowed.IsZero() {
		t.Errorf("a new secret under the old name is allowed: %v", again.RunAllowed)
	}
	if _, err := s.AllowRun("X", made.Created); !errors.Is(err, ErrSecretChanged) {
		t.Errorf("the old secret's allowance was given to the new one: %v", err)
	}
	if got := must[Secret](t)(s.Secret("X")); !got.RunAllowed.IsZero() {
		t.Errorf("allowed by a refused call: %v", got.RunAllowed)
	}
}

// A data folder from before M13 gets the new column with no secret allowed,
// and keeps a copy of its database from before the upgrade, the way back.
func TestUpgradeAddsTheRunAllowance(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	must[Secret](t)(s.AddSecret("X", "alice", []byte("v1"), nil, nil))
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE ai_chunks; ALTER TABLE secrets DROP COLUMN run_allowed; PRAGMA user_version = 16")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	got := must[Secret](t)(s.Secret("X"))
	if !got.RunAllowed.IsZero() || got.Creator != "alice" || !bytes.Equal(got.Value, []byte("v1")) {
		t.Errorf("the secret after the upgrade: %+v", got)
	}
	if already, err := s.AllowRun("X", got.Created); err != nil || already {
		t.Errorf("allowing after the upgrade: %v %v", already, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "fipni.db.before-upgrade-from-16")); err != nil {
		t.Errorf("no copy from before the upgrade: %v", err)
	}
}
