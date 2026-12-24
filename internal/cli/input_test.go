package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/secrets"
)

// Windows' own PowerShell put a mark before a right invite code, and it was called "wrong, used
// or expired". An agent there can only pipe its code: nobody types for it.
func TestAMarkBeforeAnInviteCode(t *testing.T) {
	in := newInstall(t)
	for _, command := range []string{"connect", "join"} {
		s := newStandIn(t, false)
		save := filepath.Join(t.TempDir(), "agent.key")
		code, _, errs := in.fipniInput(mark+fakeCode+"\r\n", "en", command, "--url", s.url, "--save", save)
		if code != exitOK {
			t.Errorf("%s: exit %d: %s", command, code, errs)
		}
		if key, err := os.ReadFile(save); err != nil || strings.TrimSpace(string(key)) != s.key {
			t.Errorf("%s: the key is not in its file: %v", command, err)
		}
		// Nothing but one mark in front is left out, and nothing at all is still no code.
		for typed, want := range map[string]string{mark + "\r\n": "no invite code", mark + mark + fakeCode + "\n": "the invite code is wrong", "x" + mark + fakeCode + "\n": "the invite code is wrong"} {
			before := len(s.requests())
			other := filepath.Join(t.TempDir(), "other.key")
			if code, _, errs := in.fipniInput(typed, "en", command, "--url", s.url, "--save", other); code != exitFailed || !strings.Contains(errs, want) {
				t.Errorf("%s, %+q: exit %d: %s", command, strings.ReplaceAll(typed, fakeCode, "CODE"), code, errs)
			}
			for _, r := range s.requests()[before:] {
				if strings.HasSuffix(r, "/join") {
					t.Errorf("%s, %+q: it was sent", command, strings.ReplaceAll(typed, fakeCode, "CODE"))
				}
			}
		}
	}
}

// With the mark, the right recovery key was called "not the recovery key for these secrets".
func TestAMarkBeforeTheRecoveryKey(t *testing.T) {
	in := newInstall(t)
	_, out, _ := in.fipni("en", "secrets", "init")
	recovery := regexp.MustCompile(`(?m)^    (\S+)$`).FindStringSubmatch(out)
	if recovery == nil {
		t.Fatal("no recovery key")
	}
	if err := os.Remove(filepath.Join(in.dir, "secrets.key")); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := in.fipniInput(mark+recovery[1]+"\r\n", "en", "secrets", "recover"); code != exitOK {
		t.Errorf("exit %d: %s", code, errs)
	}
}

// A question for yes or no takes the same answers with the mark as without, and no other.
func TestAMarkBeforeAnAnswer(t *testing.T) {
	in := newInstall(t)
	if code, _, errs := in.fipni("en", "secrets", "init"); code != exitOK {
		t.Fatal(errs)
	}
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	if _, err := in.service.CreateSecret("alice", "DEPLOY_TOKEN", "fake-value-1"); err != nil {
		t.Fatal(err)
	}
	allowed := func() bool {
		s, err := in.store.Secret("DEPLOY_TOKEN")
		if err != nil {
			t.Fatal(err)
		}
		return !s.RunAllowed.IsZero()
	}
	for _, typed := range []string{mark + "n\r\n", mark + "\r\n", mark, mark + mark + "y\n"} {
		if in.fipniInput(typed, "en", "secrets", "allow-run", "DEPLOY_TOKEN"); allowed() {
			t.Fatalf("%+q was taken for a yes", typed)
		}
	}
	if code, _, errs := in.fipniInput(mark+"y\r\n", "en", "secrets", "allow-run", "DEPLOY_TOKEN"); code != exitOK || !allowed() {
		t.Errorf("a yes was not taken: exit %d: %s", code, errs)
	}
}

// A pack or template that is piped in is saved without the mark: a template with it lost its
// description and tags. One that is just too big is still refused, not cut short.
func TestAMarkBeforeAWholeText(t *testing.T) {
	in := newInstall(t)
	for _, c := range []struct {
		command, text string
		most          int
		saved         func() string
	}{
		{"rules", "# House rules\n", core.MaxRulePackBytes, func() string { p, _ := in.store.RulePack("mine"); return p.Text }},
		{"templates", "---\ntags: [meeting]\n---\n# Outline\n", core.MaxTemplateBytes, func() string { p, _ := in.store.Template("mine"); return p.Text }},
	} {
		full := c.text + strings.Repeat("x", c.most-len(c.text))
		for _, typed := range []string{full, mark + full, mark + c.text} {
			if code, _, errs := in.fipniInput(typed, "en", c.command, "set", "mine"); code != exitOK {
				t.Errorf("%s of %d bytes: exit %d: %s", c.command, len(typed), code, errs)
			}
			if c.saved() != strings.TrimPrefix(typed, mark) {
				t.Errorf("%s of %d bytes: not saved as it was", c.command, len(typed))
			}
		}
		for _, typed := range []string{full + "x", mark + full + "x"} {
			if code, _, errs := in.fipniInput(typed, "en", c.command, "set", "mine"); code != exitFailed || !strings.Contains(errs, "at most 32 KiB") {
				t.Errorf("%s of %d bytes: exit %d: %s", c.command, len(typed), code, errs)
			}
		}
		if c.saved() != c.text {
			t.Errorf("%s: a refused text was saved", c.command)
		}
	}
}
