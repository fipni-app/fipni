//go:build unix

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fipni run starts a program as the user running fipni and hands it secrets, so
// the program has to be one that nobody else can put another in place of. A
// program in a folder that others may write to, or that others may write to
// itself, is not started, and nothing is logged as handed out. Nor is a link
// in such a folder, whatever it leads to: a link can be pointed elsewhere.
func TestRunRefusesAProgramOthersCouldReplace(t *testing.T) {
	in := secretsInstall(t, "DEPLOY_TOKEN")
	in.allowRun("DEPLOY_TOKEN")
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(tmp, "ran")
	script := "#!/bin/sh\ntouch " + marker + "\n"

	// In a folder anyone may write to.
	open := filepath.Join(tmp, "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	inOpen := filepath.Join(open, "deploy.sh")
	if err := os.WriteFile(inOpen, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	// A link in that folder to a program of the system's own.
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(open, "my-sh")
	if err := os.Symlink(sh, linked); err != nil {
		t.Fatal(err)
	}
	// A file anyone may write to.
	closed := filepath.Join(tmp, "closed")
	if err := os.Mkdir(closed, 0o755); err != nil {
		t.Fatal(err)
	}
	writable := filepath.Join(closed, "deploy.sh")
	if err := os.WriteFile(writable, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(writable, 0o777); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct{ program, named string }{
		"a folder others may write to":           {inOpen, open},
		"a file others may write to":             {writable, writable},
		"a link in a folder others may write to": {linked, open},
	} {
		// The refusal repeats the command, so it is the words after the
		// path that say which file or folder is the one at fault.
		code, _, errs := in.fipni("en", "run", "--secret", "DEPLOY_TOKEN", "--", c.program, "-c", "touch "+marker)
		if code != exitFailed || !strings.Contains(errs, strconv.Quote(c.named)+" can be changed by someone other than the administrator") {
			t.Errorf("%s: exit %d: %s", name, code, errs)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("%s: the program was started", name)
		}
	}
	_, log, _ := in.fipni("en", "log")
	if strings.Contains(log, "run_secret") {
		t.Errorf("the log says a secret was handed out:\n%s", log)
	}

	// A program of the system's own is started, by its name or by its path,
	// and is told the name it was called by.
	for _, program := range []string{"sh", "/bin/sh"} {
		if code, out, errs := in.fipni("en", "run", "--secret", "DEPLOY_TOKEN", "--", program, "-c", "echo started as $0"); code != exitOK || out != "started as "+program+"\n" {
			t.Errorf("%s: exit %d: %q %q", program, code, out, errs)
		}
	}
}
