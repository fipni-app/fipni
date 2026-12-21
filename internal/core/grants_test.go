package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

func (v *vault) load() (string, error) { return v.unlock, nil }

// canUnlockDirectly tries an agent's own identity on a secret's stored value,
// skipping every rule: it shows who the value is really locked to.
func (v *vault) canUnlockDirectly(t *testing.T, agent, name string) bool {
	t.Helper()
	k, err := v.ready()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := identityFor(v.store.Access, k, agent); err != nil {
		t.Fatal(err)
	}
	identity, err := agentIdentity(v.store.Access, k, agent)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := v.store.Secret(name)
	if err != nil {
		t.Fatal(err)
	}
	_, err = secrets.Unlock(sec.Value, identity)
	return err == nil
}

// The plain checks from the M6 prompt: after a person approves a grant, the
// second agent can read the value; after it is revoked, it cannot; a third,
// never-approved agent cannot at any point. The encryption follows the rule
// at every step.
func TestGrantAndRevokeThroughApproval(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob", "carol")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	carolCannot := func(when string) {
		t.Helper()
		if _, err := v.ReadSecret("carol", "DEPLOY_TOKEN"); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: carol: %v", when, err)
		}
		if v.canUnlockDirectly(t, "carol", "DEPLOY_TOKEN") {
			t.Errorf("%s: the value is locked to carol", when)
		}
	}
	carolCannot("at first")

	err := v.AskSecretAccess("bob", "DEPLOY_TOKEN")
	request := waiting(t, err)
	if request.Action != ActionGrantSecret || request.Path != "DEPLOY_TOKEN" || request.Reason != ReasonSecret {
		t.Errorf("request: %+v", request)
	}
	if _, err := v.ReadSecret("bob", "DEPLOY_TOKEN"); !errors.Is(err, ErrForbidden) {
		t.Errorf("before approval: %v", err)
	}
	// Asking again gives the same request, not a second one.
	if again := waiting(t, v.AskSecretAccess("bob", "DEPLOY_TOKEN")); again.ID != request.ID {
		t.Errorf("a second request: %d", again.ID)
	}
	// The agent cannot carry it out itself.
	_, err = v.ApplyApproval("bob", request.ID)
	want(t, err, store.ErrNotApproved)
	carolCannot("while waiting")

	sec, err := ApplySecretRequest(v.store.Access, v.load, request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sec.Version != 2 || strings.Join(sec.Readers, ",") != "bob" {
		t.Errorf("after: %+v", sec)
	}
	if got, err := v.ReadSecret("bob", "DEPLOY_TOKEN"); err != nil || got != fakeValue {
		t.Errorf("bob after approval: %q %v", got, err)
	}
	if !v.canUnlockDirectly(t, "bob", "DEPLOY_TOKEN") {
		t.Error("the value was not locked to bob")
	}
	if p, _ := v.store.Approval(request.ID); p.State != store.ApprovalApplied || p.Change != "" {
		t.Errorf("request after: %+v", p)
	}
	_, err = ApplySecretRequest(v.store.Access, v.load, request.ID)
	want(t, err, store.ErrNotWaiting)
	carolCannot("after the grant")

	if _, err := UngrantSecret(v.store.Access, v.load, "DEPLOY_TOKEN", "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.ReadSecret("bob", "DEPLOY_TOKEN"); !errors.Is(err, ErrForbidden) {
		t.Errorf("bob after revoking: %v", err)
	}
	if v.canUnlockDirectly(t, "bob", "DEPLOY_TOKEN") {
		t.Error("the value is still locked to bob")
	}
	if got, err := v.ReadSecret("alice", "DEPLOY_TOKEN"); err != nil || got != fakeValue {
		t.Errorf("alice: %v", err)
	}
	carolCannot("after revoking")

	entries, _ := v.store.Activity("", 30)
	var log []string
	for _, e := range entries {
		if strings.Contains(e.Path+e.Detail, fakeValue) {
			t.Errorf("the log holds the value: %+v", e)
		}
		log = append(log, strings.TrimSpace(e.Agent+" "+e.Action+" "+e.Path+" "+e.Detail))
	}
	for _, line := range []string{"bob ask_approval DEPLOY_TOKEN", "person approve DEPLOY_TOKEN", "person grant_secret DEPLOY_TOKEN bob",
		"person ungrant_secret DEPLOY_TOKEN bob", "carol refused read_secret DEPLOY_TOKEN forbidden"} {
		if !strings.Contains(strings.Join(log, "|"), line) {
			t.Errorf("log has no %q:\n%q", line, log)
		}
	}
}

// Changing a value always waits for a person, whatever the page settings
// say; only the creator may ask; the new value is never stored unlocked.
func TestChangingASecretNeedsApproval(t *testing.T) {
	v := newVault(t, approvalsOff)
	v.joinAll(t, "alice", "bob")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	if _, err := GrantSecret(v.store.Access, v.load, "DEPLOY_TOKEN", "bob", 0); err != nil {
		t.Fatal(err)
	}
	newValue := "fake-test-value-0002"

	want(t, v.ChangeSecret("bob", "DEPLOY_TOKEN", newValue), ErrForbidden)
	request := waiting(t, v.ChangeSecret("alice", "DEPLOY_TOKEN", newValue))
	if got, _ := v.ReadSecret("alice", "DEPLOY_TOKEN"); got != fakeValue {
		t.Errorf("changed before approval: %q", got)
	}
	var change string
	if err := v.rawDB(t).QueryRow("SELECT change FROM approvals WHERE id = ?", request.ID).Scan(&change); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(change, newValue) || !strings.Contains(change, `"secret_bytes":20`) {
		t.Errorf("stored request: %s", change)
	}
	_, err := v.ApplyApproval("alice", request.ID)
	want(t, err, store.ErrNotApproved)

	sec, err := ApplySecretRequest(v.store.Access, v.load, request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sec.Version != 3 {
		t.Errorf("version %d", sec.Version)
	}
	for _, agent := range []string{"alice", "bob"} {
		if got, err := v.ReadSecret(agent, "DEPLOY_TOKEN"); err != nil || got != newValue {
			t.Errorf("%s: %q %v", agent, got, err)
		}
	}
	if got, err := secrets.Unlock(sec.Value, v.recovery); err != nil || string(got) != newValue {
		t.Errorf("the recovery key: %v", err)
	}
	for _, bad := range []string{"", strings.Repeat("x", secrets.MaxValueBytes+1)} {
		want(t, v.ChangeSecret("alice", "DEPLOY_TOKEN", bad), ErrInvalid)
	}
}

// A request made before the secret changed cannot be carried out: the person
// would be approving something about an older secret.
func TestAStaleSecretRequestIsRefused(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	asked := waiting(t, v.AskSecretAccess("bob", "DEPLOY_TOKEN"))
	changed := waiting(t, v.ChangeSecret("alice", "DEPLOY_TOKEN", "fake-test-value-0003"))
	if _, err := ApplySecretRequest(v.store.Access, v.load, changed.ID); err != nil {
		t.Fatal(err)
	}
	_, err := ApplySecretRequest(v.store.Access, v.load, asked.ID)
	want(t, err, store.ErrSecretChanged)
	if _, err := v.ReadSecret("bob", "DEPLOY_TOKEN"); !errors.Is(err, ErrForbidden) {
		t.Errorf("bob: %v", err)
	}
	if p, _ := v.store.Approval(asked.ID); p.State != store.ApprovalPending {
		t.Errorf("the stale request is %s", p.State)
	}
}

func TestDeniedSecretRequest(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	request := waiting(t, v.AskSecretAccess("bob", "DEPLOY_TOKEN"))
	v.decide(t, request.ID, false)
	_, err := ApplySecretRequest(v.store.Access, v.load, request.ID)
	want(t, err, store.ErrNotWaiting)
	if _, err := v.ReadSecret("bob", "DEPLOY_TOKEN"); !errors.Is(err, ErrForbidden) {
		t.Errorf("bob: %v", err)
	}
}

// A request carried out by the person must be the agent's own: a request to
// read for someone else is refused even if it got into the database.
func TestASecretRequestMustBeForItsAgent(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob", "carol")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	forged, err := v.store.RequestApproval(store.Approval{Agent: "bob", Action: ActionGrantSecret, Path: "DEPLOY_TOKEN",
		Revision: 1, Change: `{"reader":"carol"}`, Reason: ReasonSecret}, ApprovalLife, MaxWaiting)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ApplySecretRequest(v.store.Access, v.load, forged.ID)
	want(t, err, ErrInvalid)
	// And a change asked by someone other than the creator.
	forged, err = v.store.RequestApproval(store.Approval{Agent: "bob", Action: ActionChangeSecret, Path: "DEPLOY_TOKEN",
		Revision: 1, Change: `{"secret_bytes":1}`, Reason: ReasonSecret}, ApprovalLife, MaxWaiting)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ApplySecretRequest(v.store.Access, v.load, forged.ID)
	want(t, err, ErrForbidden)
	if got, _ := v.ReadSecret("alice", "DEPLOY_TOKEN"); got != fakeValue {
		t.Errorf("the value changed: %q", got)
	}
}

func TestGrantsAreChecked(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	v.joinWith(t, "names", RightSecretNames)
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"alice", "names", "nobody"} {
		_, err := GrantSecret(v.store.Access, v.load, "DEPLOY_TOKEN", agent, 0)
		want(t, err, ErrInvalid)
	}
	_, err := GrantSecret(v.store.Access, v.load, "NO_SUCH", "bob", 0)
	want(t, err, store.ErrNoSuchSecret)
	if _, err := GrantSecret(v.store.Access, v.load, "DEPLOY_TOKEN", "bob", 0); err != nil {
		t.Fatal(err)
	}
	_, err = GrantSecret(v.store.Access, v.load, "DEPLOY_TOKEN", "bob", 0)
	want(t, err, ErrInvalid)
	_, err = UngrantSecret(v.store.Access, v.load, "DEPLOY_TOKEN", "alice")
	want(t, err, ErrInvalid)

	want(t, v.AskSecretAccess("bob", "DEPLOY_TOKEN"), ErrInvalid) // bob can already read it
	want(t, v.AskSecretAccess("names", "DEPLOY_TOKEN"), ErrNoRight)
	want(t, v.AskSecretAccess("bob", "NO_SUCH"), store.ErrNoSuchSecret)

	// Without the unlock key, nothing can be granted.
	_, err = GrantSecret(v.store.Access, func() (string, error) { return "", errors.New("no file") }, "DEPLOY_TOKEN", "carol", 0)
	if err == nil {
		t.Error("granted without the unlock key")
	}
}

func TestRemovingASecret(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	if _, err := GrantSecret(v.store.Access, v.load, "DEPLOY_TOKEN", "bob", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveSecret(v.store.Access, "DEPLOY_TOKEN"); err != nil {
		t.Fatal(err)
	}
	_, err := v.ReadSecret("bob", "DEPLOY_TOKEN")
	want(t, err, store.ErrNoSuchSecret)
	_, err = RemoveSecret(v.store.Access, "DEPLOY_TOKEN")
	want(t, err, store.ErrNoSuchSecret)
	var readers int
	v.rawDB(t).QueryRow("SELECT COUNT(*) FROM secret_readers").Scan(&readers)
	if readers != 0 {
		t.Errorf("%d readers left", readers)
	}
	// A new secret with the same name starts with no readers.
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	if _, err := v.ReadSecret("bob", "DEPLOY_TOKEN"); !errors.Is(err, ErrForbidden) {
		t.Errorf("bob: %v", err)
	}
}

// A secret request marked approved the page way (never by Fipni itself, which
// carries it out at once) still cannot be applied by the agent.
func TestAnAgentNeverAppliesASecretRequest(t *testing.T) {
	v := newVault(t)
	v.joinAll(t, "alice", "bob")
	if _, err := v.CreateSecret("alice", "DEPLOY_TOKEN", fakeValue); err != nil {
		t.Fatal(err)
	}
	for _, request := range []store.Approval{
		waiting(t, v.AskSecretAccess("bob", "DEPLOY_TOKEN")),
		waiting(t, v.ChangeSecret("alice", "DEPLOY_TOKEN", "fake-test-value-0004")),
	} {
		v.decide(t, request.ID, true)
		_, err := v.ApplyApproval(request.Agent, request.ID)
		want(t, err, store.ErrNotApproved)
		if ErrorCode(err) != "not_approved" {
			t.Errorf("%s: code %q", request.Action, ErrorCode(err))
		}
	}
	if got, _ := v.ReadSecret("alice", "DEPLOY_TOKEN"); got != fakeValue {
		t.Errorf("the value changed: %q", got)
	}
	_, err := v.ReadSecret("bob", "DEPLOY_TOKEN")
	want(t, err, ErrForbidden)
}
