package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

func (v *vault) mustAutoGrant(t *testing.T, agent string) (closed []string) {
	t.Helper()
	changed, closed, err := AutoGrant(v.store.Access, agent)
	if err != nil || !changed {
		t.Fatalf("auto-grant %s: %v %v", agent, changed, err)
	}
	return closed
}

func (v *vault) mustCreate(t *testing.T, who, name string) {
	t.Helper()
	if _, err := v.CreateSecret(who, name, fakeValue); err != nil {
		t.Fatalf("%s creates %s: %v", who, name, err)
	}
}

// reads checks both locks at once: the rule, and what the value is locked to.
func (v *vault) reads(t *testing.T, agent, name string, want bool) {
	t.Helper()
	got, err := v.ReadSecret(agent, name)
	if want && (err != nil || got != fakeValue) {
		t.Errorf("%s cannot read %s: %v", agent, name, err)
	}
	if !want && (!errors.Is(err, ErrForbidden) || got != "") {
		t.Errorf("%s reads %s: %v", agent, name, err)
	}
	if locked := v.canUnlockDirectly(t, agent, name); locked != want {
		t.Errorf("%s locked to %s: %v, want %v", name, agent, locked, want)
	}
}

// rejoin gives an agent a new key with these rights.
func (v *vault) rejoin(t *testing.T, agent string, rights ...string) {
	t.Helper()
	code, _, err := Invite(v.store.Access, store.Person, agent, time.Hour, true, rights)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.Join(code); err != nil {
		t.Fatal(err)
	}
}

// readersInDB reads who may read a secret straight from the database.
func (v *vault) readersInDB(t *testing.T, name string) string {
	t.Helper()
	sec, err := v.store.Secret(name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(sec.Readers, ",")
}

// The trusted agent reads each secret made from the moment a person names it
// until they take that back. Nobody else does, and what was there before stays
// closed.
func TestAutomaticAccessToNewSecrets(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob", "carol")
	v.mustCreate(t, "alice", "BEFORE")
	v.mustCreate(t, "bob", "BOBS_OWN")

	if closed := v.mustAutoGrant(t, "bob"); strings.Join(closed, ",") != "BEFORE" {
		t.Errorf("still closed: %v", closed)
	}
	if changed, closed, err := AutoGrant(v.store.Access, "bob"); changed || err != nil || len(closed) != 1 {
		t.Errorf("a second time: %v %v %v", changed, closed, err)
	}
	v.mustCreate(t, "alice", "DURING")
	v.mustCreate(t, "carol", "CAROLS")
	v.mustCreate(t, "bob", "BOBS_NEW") // the creator is no reader of its own secret
	if got := v.readersInDB(t, "BOBS_NEW"); got != "" {
		t.Errorf("readers of bob's own: %q", got)
	}
	sec, _ := v.store.Secret("DURING")
	if sec.Version != 1 || !sec.RunAllowed.IsZero() || strings.Join(sec.Readers, ",") != "bob" {
		t.Errorf("DURING: %+v", sec)
	}
	if got, err := secrets.Unlock(sec.Value, v.recovery); err != nil || string(got) != fakeValue {
		t.Errorf("the recovery key: %v", err)
	}

	open, err := AutoUngrant(v.store.Access, "bob")
	if err != nil || strings.Join(open, ",") != "CAROLS,DURING" {
		t.Errorf("still open: %v %v", open, err)
	}
	if _, err := AutoUngrant(v.store.Access, "bob"); !errors.Is(err, store.ErrNotAutoReader) {
		t.Errorf("taking it back twice: %v", err)
	}
	v.mustCreate(t, "alice", "AFTER")

	for name, want := range map[string]bool{"BEFORE": false, "DURING": true, "CAROLS": true, "AFTER": false} {
		v.reads(t, "bob", name, want)
	}
	for _, name := range []string{"BEFORE", "DURING", "AFTER", "BOBS_NEW"} {
		v.reads(t, "carol", name, false)
	}
	v.reads(t, "alice", "DURING", true)

	// One of them can be taken back, like any other, and only that one.
	if _, err := UngrantSecret(v.store.Access, v.load, "DURING", "bob"); err != nil {
		t.Fatal(err)
	}
	v.reads(t, "bob", "DURING", false)
	v.reads(t, "bob", "CAROLS", true)

	// The log names the person and the agent for each step, and no value.
	entries, err := v.store.Activity("", 100)
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	for _, e := range entries {
		line := strings.Join(strings.Fields(e.Agent+" "+e.Action+" "+e.Path+" "+e.Detail), " ")
		if strings.Contains(line, fakeValue) {
			t.Errorf("the log holds the value: %s", line)
		}
		if strings.Contains(line, "auto_") || strings.Contains(line, "create_secret") {
			log = append([]string{line}, log...)
		}
	}
	want := "alice create_secret BEFORE|bob create_secret BOBS_OWN|person auto_grant_on bob|" +
		"alice create_secret DURING|person auto_grant_secret DURING bob|carol create_secret CAROLS|person auto_grant_secret CAROLS bob|" +
		"bob create_secret BOBS_NEW|person auto_grant_off bob|alice create_secret AFTER"
	if got := strings.Join(log, "|"); got != want {
		t.Errorf("log:\n%s\nwant\n%s", got, want)
	}
}

// A change of value approved later is locked to the trusted agent too.
func TestAChangedValueStaysWithTheTrustedAgent(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	v.mustAutoGrant(t, "bob")
	v.mustCreate(t, "alice", "ONE")
	request := waiting(t, v.ChangeSecret("alice", "ONE", "fake-test-value-0002"))
	if _, err := ApplySecretRequest(v.store.Access, v.load, request.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := v.ReadSecret("bob", "ONE"); err != nil || got != "fake-test-value-0002" {
		t.Errorf("bob: %q %v", got, err)
	}
}

// Only an agent with a key that may read secrets is accepted, and it gets new
// secrets only while that is so.
func TestAutomaticAccessNeedsTheRight(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob", "gone")
	if _, err := v.store.Revoke("gone"); err != nil {
		t.Fatal(err)
	}
	v.rejoin(t, "bob", RightSecretNames, RightSecretCreate)
	for _, agent := range []string{"nobody", "gone", "bob", store.Person, ""} {
		if changed, _, err := AutoGrant(v.store.Access, agent); changed || !errors.Is(err, ErrInvalid) {
			t.Errorf("auto-grant %q: %v %v", agent, changed, err)
		}
	}
	if all, err := v.store.AutoReaders(); err != nil || len(all) != 0 {
		t.Fatalf("on the list: %+v %v", all, err)
	}

	now := func(want bool) {
		t.Helper()
		all, err := v.store.AutoReaders()
		if err != nil || len(all) != 1 || ReadsNewSecrets(all[0]) != want {
			t.Errorf("%+v %v, want %v", all, err, want)
		}
	}
	v.rejoin(t, "bob", RightSecretNames, RightSecretRead)
	v.mustAutoGrant(t, "bob")
	now(true)
	// Losing the right stops it, though bob stays on the list.
	v.rejoin(t, "bob", RightSecretNames, RightSecretCreate)
	now(false)
	v.mustCreate(t, "alice", "NO_RIGHT")
	// So does having no key, as after a restore.
	v.rejoin(t, "bob", RightSecretNames, RightSecretRead)
	if err := v.store.RevokeAllKeys(); err != nil {
		t.Fatal(err)
	}
	now(false)
	v.rejoin(t, "alice", AllRights...)
	v.mustCreate(t, "alice", "NO_KEY")
	// With both again, it goes on.
	v.rejoin(t, "bob", RightSecretNames, RightSecretRead)
	now(true)
	v.mustCreate(t, "alice", "AGAIN")
	v.reads(t, "bob", "NO_RIGHT", false)
	v.reads(t, "bob", "NO_KEY", false)
	v.reads(t, "bob", "AGAIN", true)
}

// Revoking an agent takes it off the list, and only it. So does auto-ungrant.
func TestRevokingEndsAutomaticAccess(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob", "carol", "dave")
	for _, agent := range []string{"bob", "carol", "dave"} {
		v.mustAutoGrant(t, agent)
	}
	if _, err := AutoUngrant(v.store.Access, "dave"); err != nil {
		t.Fatal(err)
	}
	if all, _ := v.store.AutoReaders(); len(all) != 2 || all[0].Agent != "bob" || all[1].Agent != "carol" {
		t.Errorf("after auto-ungrant: %+v", all)
	}
	if _, err := v.store.Revoke("bob"); err != nil {
		t.Fatal(err)
	}
	if all, _ := v.store.AutoReaders(); len(all) != 1 || all[0].Agent != "carol" {
		t.Errorf("on the list: %+v", all)
	}
	v.mustCreate(t, "alice", "ONE")
	if got := v.readersInDB(t, "ONE"); got != "carol" {
		t.Errorf("readers: %q", got)
	}
}

// Whatever happens to the list between locking a value and saving it, nothing
// is saved, and the agent can try again. The database makes the change itself,
// when bob gets his identity: after the list was read, before the save.
func TestAListChangedMidwaySavesNothing(t *testing.T) {
	for name, meanwhile := range map[string]string{
		"taken back":        "DELETE FROM auto_readers WHERE agent = 'bob'",
		"another one added": "INSERT INTO auto_readers (agent, since) VALUES ('carol', 1)",
		"right lost":        "UPDATE agents SET rights = 'secret-names' WHERE name = 'bob'",
		"revoked":           "UPDATE agents SET revoked = 1 WHERE name = 'bob'",
		"key gone":          "UPDATE agents SET key_hash = '' WHERE name = 'bob'",
	} {
		t.Run(name, func(t *testing.T) {
			v := newVault(t)
			v.joinAll(t, "alice", "bob", "carol")
			v.mustAutoGrant(t, "bob")
			db := v.rawDB(t)
			if _, err := db.Exec("CREATE TRIGGER midway AFTER INSERT ON agent_identities WHEN NEW.agent = 'bob' BEGIN " + meanwhile + "; END"); err != nil {
				t.Fatal(err)
			}
			_, err := v.CreateSecret("alice", "ONE", fakeValue)
			want(t, err, store.ErrAutoReadersChanged)
			if code := ErrorCode(err); code != "secret_changed" {
				t.Errorf("code %s", code)
			}
			if err != nil && strings.Contains(err.Error(), fakeValue) {
				t.Error("the error holds the value")
			}
			if _, err := v.store.Secret("ONE"); !errors.Is(err, store.ErrNoSuchSecret) {
				t.Errorf("it was saved: %v", err)
			}
			var left int
			if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM secret_readers) +
				(SELECT COUNT(*) FROM activity WHERE action IN ('create_secret', 'auto_grant_secret'))`).Scan(&left); err != nil || left != 0 {
				t.Errorf("left behind: %d %v", left, err)
			}
			if _, err := db.Exec("DROP TRIGGER midway"); err != nil {
				t.Fatal(err)
			}
			v.mustCreate(t, "alice", "ONE")
			wanted := map[string]string{"another one added": "bob,carol"}[name]
			if got := v.readersInDB(t, "ONE"); got != wanted {
				t.Errorf("readers after trying again: %q, want %q", got, wanted)
			}
		})
	}
}
