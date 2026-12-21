package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/secrets"
)

// secretsInstall is an install with secrets set up, and one secret made by
// alice for each name.
func secretsInstall(t *testing.T, names ...string) install {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	in := newInstall(t)
	if code, _, errs := in.fipni("en", "secrets", "init"); code != exitOK {
		t.Fatalf("init: exit %d: %s", code, errs)
	}
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	for _, name := range names {
		if _, err := in.service.CreateSecret("alice", name, "fake-value-of-"+strings.ToLower(name)); err != nil {
			t.Fatal(err)
		}
	}
	return in
}

// allowRun types y at "fipni secrets allow-run NAME".
func (in install) allowRun(name string) {
	in.t.Helper()
	if code, out, errs := in.fipniInput("y\n", "en", "secrets", "allow-run", name); code != exitOK {
		in.t.Fatalf("allow-run %s: exit %d: %s %s", name, code, out, errs)
	}
}

// runTouching has fipni run start a program that leaves a file behind, and
// reports whether it did.
func (in install) runTouching(names ...string) (ran bool, code int, stderr string) {
	in.t.Helper()
	marker := filepath.Join(in.t.TempDir(), "ran")
	args := []string{"run"}
	for _, name := range names {
		args = append(args, "--secret", name)
	}
	code, _, stderr = in.fipni("en", append(args, "--", "sh", "-c", "touch "+marker)...)
	_, err := os.Stat(marker)
	return err == nil, code, stderr
}

// fipni run hands a program only the secrets the person has allowed for it,
// each one once, with "fipni secrets allow-run NAME". For any other secret it
// starts nothing, logs nothing as handed out, and names that command.
func TestRunHandsOutOnlySecretsThePersonAllowed(t *testing.T) {
	in := secretsInstall(t, "DEPLOY_TOKEN", "OTHER_TOKEN")

	ran, code, errs := in.runTouching("DEPLOY_TOKEN")
	if ran || code != exitFailed || !strings.Contains(errs, "fipni secrets allow-run DEPLOY_TOKEN") {
		t.Errorf("never allowed: ran %v, exit %d, %q", ran, code, errs)
	}

	// One of two allowed: still nothing starts, and only the other is named.
	in.allowRun("DEPLOY_TOKEN")
	ran, code, errs = in.runTouching("DEPLOY_TOKEN", "OTHER_TOKEN")
	if ran || code != exitFailed || !strings.Contains(errs, "fipni secrets allow-run OTHER_TOKEN") ||
		strings.Contains(errs, "allow-run DEPLOY_TOKEN") {
		t.Errorf("one of two allowed: ran %v, exit %d, %q", ran, code, errs)
	}
	_, log, _ := in.fipni("en", "log")
	if strings.Contains(log, "run_secret") {
		t.Errorf("the log says a secret was handed out:\n%s", log)
	}
	contains(t, "log", log, `person       run_allow "DEPLOY_TOKEN"`)

	// Each allowed: the program starts, and each handing out is logged.
	if ran, code, errs := in.runTouching("DEPLOY_TOKEN"); !ran || code != exitOK {
		t.Errorf("allowed: ran %v, exit %d, %q", ran, code, errs)
	}
	in.allowRun("OTHER_TOKEN")
	if ran, code, errs := in.runTouching("DEPLOY_TOKEN", "OTHER_TOKEN"); !ran || code != exitOK {
		t.Errorf("both allowed: ran %v, exit %d, %q", ran, code, errs)
	}
	_, log, _ = in.fipni("en", "log")
	contains(t, "log", log, `person       run_allow "OTHER_TOKEN"`, `person       run_secret "OTHER_TOKEN" ("sh")`)
}

// "fipni secrets allow-run NAME" shows the secret, then asks. Only y allows
// it: any other answer, or none, changes nothing, and no option skips the
// question.
func TestAllowRunShowsTheSecretAndAsksFirst(t *testing.T) {
	in := secretsInstall(t, "DEPLOY_TOKEN")
	notAllowed := func(what string) {
		t.Helper()
		_, list, _ := in.fipni("en", "secrets")
		_, log, _ := in.fipni("en", "log")
		if ran, _, _ := in.runTouching("DEPLOY_TOKEN"); ran || !strings.Contains(list, "fipni run: not allowed") ||
			strings.Contains(log, "run_allow") {
			t.Errorf("%s: allowed all the same (ran %v):\n%s", what, ran, list)
		}
	}

	for _, typed := range []string{"n\n", "no\n", "\n", " \n", "yy\n", "yes please\n", "x\ny\n"} {
		code, out, errs := in.fipniInput(typed, "en", "secrets", "allow-run", "DEPLOY_TOKEN")
		if code != exitOK || !strings.Contains(out, "Secret DEPLOY_TOKEN: made by alice") ||
			!strings.Contains(errs, "Type y and press Enter") || !strings.Contains(out, "Nothing changed") {
			t.Errorf("typed %q: exit %d\n%s\n%s", typed, code, out, errs)
		}
		notAllowed("typed " + typed)
	}
	// Nothing typed at all, as when no terminal is there to ask.
	code, _, errs := in.fipniInput("", "en", "secrets", "allow-run", "DEPLOY_TOKEN")
	if code != exitFailed || !strings.Contains(errs, "no answer was typed") {
		t.Errorf("nothing typed: exit %d %q", code, errs)
	}
	notAllowed("nothing typed")
	// No option answers for the person.
	for _, option := range []string{"--yes", "-y", "--force"} {
		if code, _, _ := in.fipniInput("", "en", "secrets", "allow-run", option, "DEPLOY_TOKEN"); code == exitOK {
			t.Errorf("%s was accepted", option)
		}
		notAllowed(option)
	}

	for _, typed := range []string{"y\n", "Y\n", " yes \n"} {
		in := secretsInstall(t, "DEPLOY_TOKEN")
		code, out, errs := in.fipniInput(typed, "en", "secrets", "allow-run", "DEPLOY_TOKEN")
		if code != exitOK || !strings.Contains(out, "DEPLOY_TOKEN is allowed") {
			t.Errorf("typed %q: exit %d\n%s\n%s", typed, code, out, errs)
		}
		_, list, _ := in.fipni("en", "secrets")
		contains(t, "the list", list, "fipni run: allowed since")
		// Asked again, it says so and asks nothing.
		code, out, errs = in.fipniInput("", "en", "secrets", "allow-run", "DEPLOY_TOKEN")
		if code != exitOK || !strings.Contains(out, "already allowed") || strings.Contains(errs, "Type y") {
			t.Errorf("a second time: exit %d\n%s\n%s", code, out, errs)
		}
	}

	if code, _, errs := in.fipniInput("y\n", "en", "secrets", "allow-run", "NO_SUCH"); code != exitFailed || !strings.Contains(errs, "no such secret") {
		t.Errorf("a secret that is not there: exit %d %q", code, errs)
	}
	if code, _, _ := in.fipniInput("y\n", "en", "secrets", "allow-run", "bad-name"); code != exitFailed {
		t.Errorf("a name no secret can have: exit %d", code)
	}
	for _, args := range [][]string{{"secrets", "allow-run"}, {"secrets", "allow-run", "DEPLOY_TOKEN", "OTHER_TOKEN"}} {
		if code, _, _ := in.fipniInput("y\n", "en", args...); code != exitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

// In Spanish the answer is s (y works too), and the words are Spanish.
func TestAllowRunInSpanish(t *testing.T) {
	for _, typed := range []string{"s\n", "S\n", "sí\n", "si\n", "y\n"} {
		in := secretsInstall(t, "DEPLOY_TOKEN")
		code, out, errs := in.fipniInput(typed, "es", "secrets", "allow-run", "DEPLOY_TOKEN")
		if code != exitOK || !strings.Contains(errs, "Escribe s y pulsa Intro") || !strings.Contains(out, "DEPLOY_TOKEN está permitido") {
			t.Errorf("typed %q: exit %d\n%s\n%s", typed, code, out, errs)
		}
	}
	in := secretsInstall(t, "DEPLOY_TOKEN")
	code, out, _ := in.fipniInput("n\n", "es", "secrets", "allow-run", "DEPLOY_TOKEN")
	if code != exitOK || !strings.Contains(out, "No se ha cambiado nada") {
		t.Errorf("typed n: exit %d\n%s", code, out)
	}
	if ran, _, _ := in.runTouching("DEPLOY_TOKEN"); ran {
		t.Error("allowed by the answer n")
	}
}

// The allowance belongs to that one secret. It ends when the secret is
// removed, and a new secret under the same name has to be allowed again. A
// change of its value, which the person approves, leaves it in place.
func TestAllowRunBelongsToThatOneSecret(t *testing.T) {
	in := secretsInstall(t, "DEPLOY_TOKEN", "LATER_TOKEN")
	in.allowRun("DEPLOY_TOKEN")

	// A new value, asked for by its maker and approved by the person.
	request := waits(t, in.service.ChangeSecret("alice", "DEPLOY_TOKEN", "fake-second-value"))
	if code, _, errs := in.fipniInput("y\n", "en", "approve", "1"); code != exitOK || request != 1 {
		t.Fatalf("approve: exit %d: %s", code, errs)
	}
	if ran, code, errs := in.runTouching("DEPLOY_TOKEN"); !ran || code != exitOK {
		t.Errorf("after a change of value: ran %v, exit %d, %q", ran, code, errs)
	}
	// A secret whose value changed before it was ever allowed is allowed
	// like any other: it is still the same secret.
	waits(t, in.service.ChangeSecret("alice", "LATER_TOKEN", "fake-later-second-value"))
	if code, _, errs := in.fipniInput("y\n", "en", "approve", "2"); code != exitOK {
		t.Fatalf("approve: exit %d: %s", code, errs)
	}
	in.allowRun("LATER_TOKEN")
	if ran, code, errs := in.runTouching("LATER_TOKEN"); !ran || code != exitOK {
		t.Errorf("allowed after a change of value: ran %v, exit %d, %q", ran, code, errs)
	}

	// Removed, and made again under the same name.
	if code, _, errs := in.fipni("en", "secrets", "remove", "DEPLOY_TOKEN"); code != exitOK {
		t.Fatalf("remove: exit %d: %s", code, errs)
	}
	if _, err := in.service.CreateSecret("bob", "DEPLOY_TOKEN", "fake-third-value"); err != nil {
		t.Fatal(err)
	}
	ran, code, errs := in.runTouching("DEPLOY_TOKEN")
	if ran || code != exitFailed || !strings.Contains(errs, "fipni secrets allow-run DEPLOY_TOKEN") {
		t.Errorf("a new secret under the old name: ran %v, exit %d, %q", ran, code, errs)
	}
	_, list, _ := in.fipni("en", "secrets")
	contains(t, "the list", list, "made by bob", "fipni run: not allowed")
	in.allowRun("DEPLOY_TOKEN")
	if ran, _, _ := in.runTouching("DEPLOY_TOKEN"); !ran {
		t.Error("allowed again, and still refused")
	}
}

// When a secret has the name of a variable that programs obey, the person is
// told so before the question. It is a hint: the answer is still theirs. A
// name of the secret's own, such as DEPLOY_TOKEN, gets no hint.
func TestAllowRunHintsAtNamesProgramsObey(t *testing.T) {
	obeyed := []string{"PATH", "LD_PRELOAD", "LD_LIBRARY_PATH", "BASH_ENV", "ENV", "IFS", "HOME", "PYTHONPATH", "NODE_OPTIONS",
		"GIT_SSH_COMMAND", "HTTPS_PROXY", "EDITOR", "JAVA_TOOL_OPTIONS", "DYLD_INSERT_LIBRARIES"}
	own := []string{"DEPLOY_TOKEN", "GITHUB_TOKEN", "API_KEY", "DB_PASSWORD", "PATHFINDER_KEY", "LDAP_PASSWORD", "HOMELAB_TOKEN",
		"NODE_AUTH_TOKEN", "RUBYGEMS_API_KEY", "SSH_PRIVATE_KEY", "AWS_SECRET_ACCESS_KEY", "NPM_TOKEN", "DOCKER_PASSWORD", "GIT_TOKEN"}
	in := secretsInstall(t, append(obeyed, own...)...)
	for _, name := range obeyed {
		code, out, _ := in.fipniInput("n\n", "en", "secrets", "allow-run", name)
		if code != exitOK || !strings.Contains(out, "NOTE: "+name+" looks like a variable that programs obey") {
			t.Errorf("%s: no hint (exit %d):\n%s", name, code, out)
		}
	}
	for _, name := range own {
		code, out, _ := in.fipniInput("n\n", "en", "secrets", "allow-run", name)
		if code != exitOK || strings.Contains(out, "programs obey") {
			t.Errorf("%s: a hint (exit %d):\n%s", name, code, out)
		}
	}
	// A hint refuses nothing.
	in.allowRun("PATH")
	_, list, _ := in.fipni("en", "secrets")
	if !strings.Contains(list, "fipni run: allowed since") {
		t.Errorf("PATH could not be allowed:\n%s", list)
	}
	_, out, _ := in.fipniInput("n\n", "es", "secrets", "allow-run", "LD_PRELOAD")
	contains(t, "in Spanish", out, "Nota: LD_PRELOAD parece una variable a la que los programas obedecen")
}

// For a name that programs obey, what steers a program is the secret's value.
// So the hint also says that a later change of the value keeps the allowance,
// and that fipni show never shows the new value (the maintainer's word, 2026-12-10).
// A name of the secret's own gets none of it.
func TestAllowRunHintSaysALaterValueKeepsTheAllowance(t *testing.T) {
	in := secretsInstall(t, "LD_PRELOAD", "DEPLOY_TOKEN")
	const en = "For a name like this, what steers a program is the value: changing the value later keeps this allowance, " +
		"and fipni show never shows the new value, so you would approve that change without seeing it."
	const es = "Con un nombre así, lo que dirige a un programa es el valor: cambiar el valor más adelante mantiene este permiso, " +
		"y fipni show nunca muestra el valor nuevo, así que aprobarías ese cambio sin verlo."
	_, out, _ := in.fipniInput("n\n", "en", "secrets", "allow-run", "LD_PRELOAD")
	contains(t, "the hint", out, en, "Allow LD_PRELOAD only if you know why a program needs it from Fipni.")
	_, out, _ = in.fipniInput("n\n", "es", "secrets", "allow-run", "LD_PRELOAD")
	contains(t, "the hint in Spanish", out, es, "Permite LD_PRELOAD solo si sabes por qué un programa lo necesita de Fipni.")
	for _, lang := range []string{"en", "es"} {
		if _, out, _ := in.fipniInput("n\n", lang, "secrets", "allow-run", "DEPLOY_TOKEN"); strings.Contains(out, "fipni show") {
			t.Errorf("DEPLOY_TOKEN (%s): the sentence about a later value, without the hint:\n%s", lang, out)
		}
	}
}
