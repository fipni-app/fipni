package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/secrets"
)

var recoveryKey = regexp.MustCompile(`AGE-SECRET-KEY-1[0-9A-Z]+`)

func TestSecretsInitAndList(t *testing.T) {
	in := newInstall(t)
	_, out, _ := in.fipni("en", "secrets")
	contains(t, "before", out, "Secrets: not set up. To set them up, once: fipni secrets init")

	code, out, errs := in.fipni("en", "secrets", "init")
	if code != exitOK {
		t.Fatalf("init: exit %d, %s", code, errs)
	}
	contains(t, "init", out, "RECOVERY KEY", "shown only this once", "password manager")
	recovery := recoveryKey.FindString(out)
	if recovery == "" {
		t.Fatal("no recovery key shown")
	}
	unlock, err := secrets.LoadUnlockKey(in.dir)
	if err != nil {
		t.Fatal(err)
	}
	if unlock == recovery {
		t.Error("the unlock key is the recovery key")
	}
	info, err := os.Stat(filepath.Join(in.dir, secrets.UnlockFile))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("unlock key permissions: %v", info.Mode().Perm())
	}

	// The server, started before init, picks the key up without a restart.
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	if _, err := in.service.CreateSecret("alice", "DEPLOY_TOKEN", "fake-cli-value"); err != nil {
		t.Fatal(err)
	}

	code, out, errs = in.fipni("en", "secrets", "init")
	if code != exitFailed || !strings.Contains(errs, "already set up") || recoveryKey.MatchString(out) {
		t.Errorf("second init: exit %d, %q %q", code, out, errs)
	}
	if again, _ := secrets.LoadUnlockKey(in.dir); again != unlock {
		t.Error("the unlock key was replaced")
	}

	_, out, _ = in.fipni("en", "secrets")
	contains(t, "list", out, "Secrets: set up and unlocked.", "DEPLOY_TOKEN", "made by alice; may also read: nobody else; version 1")
	if strings.Contains(out, "fake-cli-value") {
		t.Error("the list shows a value")
	}
	_, out, _ = in.fipni("es", "secrets")
	contains(t, "lista", out, "Secretos: configurados y desbloqueados.", "creado por alice; también puede leerlo: nadie más")

	// Without the unlock key, the person is told plainly.
	if err := os.Rename(filepath.Join(in.dir, secrets.UnlockFile), filepath.Join(in.dir, "moved-away")); err != nil {
		t.Fatal(err)
	}
	_, out, _ = in.fipni("en", "secrets")
	contains(t, "locked", out, "Secrets: LOCKED", "fipni secrets recover")

	if code, _, _ := in.fipni("en", "secrets", "nonsense"); code != exitUsage {
		t.Errorf("unknown word: exit %d", code)
	}
}

// A person's side of secret requests: show never shows a value, approve
// carries the request out at once, and grant, ungrant and remove do what
// they say.
func TestSecretRequestsAndGrants(t *testing.T) {
	in := newInstall(t)
	if code, _, _ := in.fipni("en", "secrets", "init"); code != exitOK {
		t.Fatal("init failed")
	}
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	if _, err := in.service.CreateSecret("alice", "DEPLOY_TOKEN", "fake-cli-value"); err != nil {
		t.Fatal(err)
	}
	asked := waits(t, in.service.AskSecretAccess("bob", "DEPLOY_TOKEN"))
	changed := waits(t, in.service.ChangeSecret("alice", "DEPLOY_TOKEN", "fake-cli-value-2"))

	_, out, _ := in.fipni("en", "approvals")
	contains(t, "approvals", out, `bob wants to read the value of the secret "DEPLOY_TOKEN" (version 1)`,
		`alice wants to change the value of the secret "DEPLOY_TOKEN" (version 1)`)
	_, out, _ = in.fipni("en", "show", strconv.FormatInt(asked, 10))
	contains(t, "show grant", out, "What it asks:\n  bob wants to be able to read the value of the secret DEPLOY_TOKEN, made by alice",
		"Who else may read it now: nobody else", "always needs your approval", "fipni approve")
	_, out, _ = in.fipni("en", "show", strconv.FormatInt(changed, 10))
	contains(t, "show change", out, "A new value for the secret DEPLOY_TOKEN (it was at version 1). The new value is 16 bytes long. It is not shown")
	if strings.Contains(out, "fake-cli-value") || strings.Contains(out, "age-encryption") {
		t.Errorf("show shows a value, even locked:\n%s", out)
	}

	code, out, errs := in.fipniInput("y\n", "en", "approve", strconv.FormatInt(changed, 10))
	if code != exitOK {
		t.Fatalf("approve: %d %s", code, errs)
	}
	contains(t, "approve change", out, "approved and done: DEPLOY_TOKEN has its new value (version 2)")
	// bob asked before the change, so his request is stale now.
	_, out, _ = in.fipni("en", "show", strconv.FormatInt(asked, 10))
	contains(t, "stale", out, "the secret has changed since the agent asked")
	code, _, errs = in.fipniInput("y\n", "en", "approve", strconv.FormatInt(asked, 10))
	if code != exitFailed || !strings.Contains(errs, "changed") {
		t.Errorf("stale approve: %d %q", code, errs)
	}
	in.fipni("en", "deny", strconv.FormatInt(asked, 10))

	asked = waits(t, in.service.AskSecretAccess("bob", "DEPLOY_TOKEN"))
	_, out, _ = in.fipniInput("s\n", "es", "approve", strconv.FormatInt(asked, 10))
	contains(t, "aprobar", out, "aprobada y hecha: bob ya puede leer DEPLOY_TOKEN")
	if got, err := in.service.ReadSecret("bob", "DEPLOY_TOKEN"); err != nil || got != "fake-cli-value-2" {
		t.Errorf("bob: %v", err)
	}

	_, out, _ = in.fipni("en", "secrets", "ungrant", "DEPLOY_TOKEN", "bob")
	contains(t, "ungrant", out, "bob can no longer read DEPLOY_TOKEN", "change the value where it comes from")
	if _, err := in.service.ReadSecret("bob", "DEPLOY_TOKEN"); err == nil {
		t.Error("bob can still read")
	}
	_, out, _ = in.fipni("en", "secrets", "--data", in.dir, "grant", "DEPLOY_TOKEN", "bob")
	contains(t, "grant", out, "bob can now read DEPLOY_TOKEN")
	_, out, _ = in.fipni("en", "secrets")
	contains(t, "list", out, "may also read: bob")

	_, out, _ = in.fipni("en", "secrets", "remove", "DEPLOY_TOKEN")
	contains(t, "remove", out, "Secret DEPLOY_TOKEN removed")
	for _, bad := range [][]string{{"secrets", "grant", "DEPLOY_TOKEN"}, {"secrets", "grant", "A", "B", "C"}, {"secrets", "remove"}} {
		if code, _, _ := in.fipni("en", bad...); code != exitUsage {
			t.Errorf("%v: exit %d", bad, code)
		}
	}
	if code, _, _ := in.fipni("en", "secrets", "remove", "DEPLOY_TOKEN"); code != exitFailed {
		t.Errorf("removing twice: exit %d", code)
	}
	for _, shown := range []string{out} {
		if strings.Contains(shown, "fake-cli-value") {
			t.Errorf("a value was shown")
		}
	}
}
