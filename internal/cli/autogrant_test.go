package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

// The person's whole round, while the server runs: name an agent, look, take
// it back. Each command that is suggested is then typed, and works.
func TestAutoGrantCommands(t *testing.T) {
	in := newInstall(t)
	run := func(lang string, args ...string) string {
		t.Helper()
		code, out, errs := in.fipni(lang, append([]string{"secrets"}, args...)...)
		if code != exitOK || errs != "" {
			t.Fatalf("fipni secrets %v: exit %d %q", args, code, errs)
		}
		if strings.Contains(out, "fake-cli-value") {
			t.Errorf("fipni secrets %v shows a value", args)
		}
		return out
	}
	same := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\n%s\nwant\n%s", what, got, want)
		}
	}
	create := func(who, name string) {
		t.Helper()
		if _, err := in.service.CreateSecret(who, name, "fake-cli-value"); err != nil {
			t.Fatal(err)
		}
	}
	reads := func(name string, want bool) {
		t.Helper()
		if _, err := in.service.ReadSecret("bob", name); (err == nil) != want {
			t.Errorf("bob reads %s: %v", name, err)
		}
	}
	run("en", "init")
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	if out := run("en"); strings.Contains(out, "new secret") {
		t.Errorf("with no agent named:\n%s", out)
	}
	create("bob", "BOBS")
	create("alice", "OLD_ONE")
	create("alice", "OLD_TWO")

	same("auto-grant", run("en", "auto-grant", "bob"), `bob can read every secret made from now on, by any agent, from the moment it is saved.
To stop this: fipni secrets auto-ungrant bob
Secrets that exist already stay as they are. bob cannot read these; to let it read one:
  fipni secrets grant OLD_ONE bob
  fipni secrets grant OLD_TWO bob
`)
	run("en", "grant", "OLD_ONE", "bob")
	same("auto-grant again", run("es", "auto-grant", "bob"), `bob ya podía leer cada secreto nuevo. No ha cambiado nada.
Los secretos que ya existen se quedan como están. bob no puede leer estos; para que lea uno:
  fipni secrets grant OLD_TWO bob
`)
	create("alice", "NEW_ONE")
	reads("NEW_ONE", true)
	reads("OLD_TWO", false)
	contains(t, "list", run("en"), "Every new secret can also be read by bob (since ", "NEW_ONE                  made by alice; may also read: bob; version 1")
	contains(t, "lista", run("es"), "Cada secreto nuevo lo puede leer también bob (desde el ")

	same("auto-ungrant", run("en", "auto-ungrant", "bob"), `Secrets made from now on are no longer opened to bob.
bob can still read these, and what it read before it may still know. To take one back:
  fipni secrets ungrant NEW_ONE bob
  fipni secrets ungrant OLD_ONE bob
`)
	create("alice", "NEW_TWO")
	reads("NEW_TWO", false)
	reads("NEW_ONE", true)
	run("en", "ungrant", "NEW_ONE", "bob")
	reads("NEW_ONE", false)
	if out := run("en"); strings.Contains(out, "new secret") {
		t.Errorf("after auto-ungrant:\n%s", out)
	}
	if code, out, errs := in.fipni("en", "secrets", "auto-ungrant", "bob"); code != exitFailed || out != "" ||
		!strings.Contains(errs, "bob: new secrets are not opened to that agent automatically") {
		t.Errorf("twice: exit %d %q %q", code, out, errs)
	}
}

// fipni secrets says when an agent on the list gets nothing now, and why.
func TestSecretsSaysWhenAutomaticAccessIsIdle(t *testing.T) {
	in := newInstall(t)
	if code, _, errs := in.fipni("en", "secrets", "auto-grant", "bob"); code != exitOK {
		t.Fatal(errs)
	}
	code, _, err := core.Invite(in.store.Access, store.Person, "bob", time.Hour, true, []string{core.RightSecretNames})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := in.service.Join(code); err != nil {
		t.Fatal(err)
	}
	_, out, _ := in.fipni("en", "secrets")
	contains(t, "no right", out, "New secrets are NOT opened to bob", "its key does not have the secret-read right")
	if err := in.store.RevokeAllKeys(); err != nil { // as a restore does
		t.Fatal(err)
	}
	_, out, _ = in.fipni("en", "secrets")
	contains(t, "no key", out, "New secrets are NOT opened to bob", "it has no key now")
	// It can be taken back in that state too.
	if code, _, errs := in.fipni("en", "secrets", "auto-ungrant", "bob"); code != exitOK {
		t.Error(errs)
	}
}

func TestAutoGrantRefusals(t *testing.T) {
	in := newInstall(t)
	for _, args := range [][]string{{"auto-grant"}, {"auto-ungrant"}, {"auto-grant", "bob", "alice"}, {"auto-ungrant", "bob", "alice"}} {
		if code, out, errs := in.fipni("en", append([]string{"secrets"}, args...)...); code != exitUsage || out != "" || !strings.Contains(errs, "auto-grant AGENT") {
			t.Errorf("%v: exit %d %q %q", args, code, out, errs)
		}
	}
	if code, out, errs := in.fipni("en", "secrets", "auto-grant", "nobody"); code != exitFailed || out != "" || !strings.Contains(errs, `there is no agent called "nobody" with a key`) {
		t.Errorf("nobody: exit %d %q %q", code, out, errs)
	}
}
