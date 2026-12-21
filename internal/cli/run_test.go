package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/secrets"
)

// fipni run hands a secret the person allowed for it to a program it starts,
// and never shows it; an agent asking Fipni for the same value is still refused.
func TestRunHandsASecretToAProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	in := newInstall(t)
	value := "fake-run-value-31"
	if code, _, _ := in.fipni("en", "secrets", "init"); code != exitOK {
		t.Fatal("init failed")
	}
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	if _, err := in.service.CreateSecret("alice", "DEPLOY_TOKEN", value); err != nil {
		t.Fatal(err)
	}
	if _, err := in.service.CreateSecret("alice", "OTHER_TOKEN", "fake-run-other"); err != nil {
		t.Fatal(err)
	}
	in.allowRun("DEPLOY_TOKEN")
	in.allowRun("OTHER_TOKEN")
	// A variable of the same name outside is replaced, not kept; any other
	// variable is passed on, so the program runs as it would without Fipni.
	t.Setenv("DEPLOY_TOKEN", "from-outside")
	t.Setenv("FIPNI_TEST_KEPT", "kept")

	code, out, errs := in.fipni("en", "run", "--secret", "DEPLOY_TOKEN", "--secret", "OTHER_TOKEN", "--",
		"sh", "-c", `test "$DEPLOY_TOKEN" = "`+value+`" && test "$OTHER_TOKEN" = fake-run-other && test "$FIPNI_TEST_KEPT" = kept && echo match`)
	if code != exitOK || out != "match\n" {
		t.Errorf("run: exit %d, %q %q", code, out, errs)
	}
	if strings.Contains(out+errs, value) {
		t.Error("the value was shown")
	}
	if code, _, _ := in.fipni("en", "run", "--secret", "DEPLOY_TOKEN", "--", "sh", "-c", "exit 7"); code != 7 {
		t.Errorf("the program's exit code was not passed on: %d", code)
	}

	// The agent path still does not give the value to an agent never allowed.
	_, err := in.service.ReadSecret("bob", "DEPLOY_TOKEN")
	if core.ErrorCode(err) != "forbidden" {
		t.Errorf("bob: %v", err)
	}

	_, out, _ = in.fipni("en", "log")
	contains(t, "log", out, `person       run_secret "DEPLOY_TOKEN" ("sh")`, `person       run_secret "OTHER_TOKEN" ("sh")`)

	// Nothing starts when a secret cannot be had.
	marker := filepath.Join(t.TempDir(), "ran")
	if code, _, _ := in.fipni("en", "run", "--secret", "NO_SUCH", "--", "sh", "-c", "touch "+marker); code != exitFailed {
		t.Errorf("unknown secret: exit %d", code)
	}
	if err := os.Rename(filepath.Join(in.dir, secrets.UnlockFile), filepath.Join(in.dir, "away")); err != nil {
		t.Fatal(err)
	}
	code, _, errs = in.fipni("en", "run", "--secret", "DEPLOY_TOKEN", "--", "sh", "-c", "touch "+marker)
	if code != exitFailed || !strings.Contains(errs, "locked") {
		t.Errorf("without the unlock key: exit %d %q", code, errs)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the program ran without its secret")
	}

	if code, _, _ := in.fipni("en", "run", "--secret", "OTHER_TOKEN", "--", "no-such-program-here"); code != exitFailed {
		t.Errorf("no such program: exit %d", code)
	}
	for _, bad := range [][]string{{"run", "--", "true"}, {"run", "--secret", "DEPLOY_TOKEN"}, {"run", "--secret", "bad-name", "--", "true"}} {
		if code, _, _ := in.fipni("en", bad...); code != exitUsage {
			t.Errorf("%v: exit %d", bad, code)
		}
	}
}
