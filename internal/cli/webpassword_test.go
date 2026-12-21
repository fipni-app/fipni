package cli

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

const goodPassword = "a good long password"

func (in install) logsIn(name, password string) bool {
	in.t.Helper()
	_, _, err := in.service.WebPasswordLogin(name, password, core.WebClient{})
	if err != nil && !errors.Is(err, store.ErrBadLogin) {
		in.t.Fatal(err)
	}
	return err == nil
}

// "fipni web password" from a script: the password on one line of standard
// input. It sets the name and password, never shows the password, and says
// so in both languages.
func TestWebPasswordFromStandardInput(t *testing.T) {
	in := newInstall(t)
	code, out, errs := in.fipniInput(goodPassword+"\n", "en", "web", "password", "--user", "me")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "en", out, "log in as me at /web/login", "Only an Argon2id hash", "Browsers logged out: 0.")
	if strings.Contains(out+errs, goodPassword) {
		t.Fatal("the password was shown")
	}
	if !in.logsIn("me", goodPassword) {
		t.Fatal("the password set does not log in")
	}

	// A line from Windows ends in \r\n; the name may come after the word.
	code, out, errs = in.fipniInput("another long password\r\n", "es", "web", "--user", "me", "password")
	if code != exitOK {
		t.Fatalf("es: exit %d: %s", code, errs)
	}
	contains(t, "es", out, "entra como me en /web/login", "Navegadores con la sesión cerrada: 1.") // the one logsIn started
	if !in.logsIn("me", "another long password") || in.logsIn("me", goodPassword) {
		t.Fatal("the \\r was kept, or the old password still works")
	}
}

// Without --user, the name set before is kept; with none set, it asks for
// one and changes nothing. Changing the password logs every browser out.
func TestWebPasswordKeepsTheNameAndLogsOut(t *testing.T) {
	in := newInstall(t)
	for _, lang := range []string{"en", "es"} {
		code, out, errs := in.fipniInput(goodPassword+"\n", lang, "web", "password")
		if code != exitUsage || !strings.Contains(errs, "--user") {
			t.Fatalf("%s, with no name set: exit %d\n%s\n%s", lang, code, out, errs)
		}
	}
	if set, _ := in.service.WebPasswordSet(); set {
		t.Fatal("a password was set without a name")
	}
	if code, _, errs := in.fipniInput(goodPassword+"\n", "en", "web", "password", "--user", "me"); code != exitOK {
		t.Fatal(errs)
	}
	session, _, err := in.service.WebPasswordLogin("me", goodPassword, core.WebClient{})
	if err != nil {
		t.Fatal(err)
	}
	code, out, errs := in.fipniInput("a newer long password\n", "en", "web", "password")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "change", out, "log in as me", "Browsers logged out: 1.")
	if _, ok, _ := in.service.WebSession(session); ok {
		t.Error("a browser is still logged in after the password changed")
	}
	if !in.logsIn("me", "a newer long password") {
		t.Error("the new password does not log in")
	}
}

// A password that breaks the rules, or none at all, changes nothing.
func TestWebPasswordRefused(t *testing.T) {
	in := newInstall(t)
	for _, c := range []struct{ typed, lang, want string }{
		{"short\n", "en", "at least 10 characters"},
		{"corta\n", "es", "al menos 10 caracteres"},
		{"", "en", "No password was given"},
		{"\n", "es", "No se ha dado ninguna contraseña"},
		{strings.Repeat("x", 300) + "\n", "en", "at most 256 characters"},
	} {
		code, out, errs := in.fipniInput(c.typed, c.lang, "web", "password", "--user", "me")
		if code != exitFailed || !strings.Contains(errs, c.want) {
			t.Errorf("%q: exit %d\n%s\n%s", c.typed, code, out, errs)
		}
	}
	code, _, errs := in.fipniInput(goodPassword+"\n", "en", "web", "password", "--user", " me")
	if code != exitFailed || !strings.Contains(errs, "no spaces at either end") {
		t.Errorf("a bad name: exit %d: %s", code, errs)
	}
	if set, _ := in.service.WebPasswordSet(); set {
		t.Fatal("a refused password was set")
	}
	for _, args := range [][]string{{"web", "--user", "me"}, {"web", "password", "extra"}, {"web", "passwd"}} {
		if code, _, errs := in.fipni("en", args...); code != exitUsage || !strings.Contains(errs, "fipni web [password [--user NAME]]") {
			t.Errorf("%q: exit %d: %s", args, code, errs)
		}
	}
}

// At a terminal, the password is asked for twice and not shown. Two that
// differ, or a short one, change nothing; a short one is refused before the
// second question.
func TestWebPasswordAtATerminal(t *testing.T) {
	in := newInstall(t)
	oldTerminal, oldRead := terminal, readHidden
	t.Cleanup(func() { terminal, readHidden = oldTerminal, oldRead })
	terminal = func(io.Reader) (int, bool) { return 7, true }
	typing := func(lines ...string) {
		readHidden = func(fd int) ([]byte, error) {
			if fd != 7 {
				t.Fatalf("read from %d", fd)
			}
			if len(lines) == 0 {
				return nil, io.EOF
			}
			line := lines[0]
			lines = lines[1:]
			return []byte(line), nil
		}
	}

	typing(goodPassword, "a good long passwore")
	code, out, errs := in.fipni("en", "web", "password", "--user", "me")
	if code != exitFailed || !strings.Contains(errs, "not the same") {
		t.Fatalf("two that differ: exit %d\n%s\n%s", code, out, errs)
	}
	contains(t, "prompts", out, "New web password for me (at least 10 characters; not shown as you type)", "The same password again")

	typing("short", "short")
	code, out, errs = in.fipni("es", "web", "password", "--user", "me")
	if code != exitFailed || !strings.Contains(errs, "al menos 10") || strings.Contains(out, "otra vez") {
		t.Fatalf("a short one: exit %d\n%s\n%s", code, out, errs)
	}
	if set, _ := in.service.WebPasswordSet(); set {
		t.Fatal("a refused password was set")
	}

	typing(goodPassword, goodPassword)
	code, out, errs = in.fipni("en", "web", "password", "--user", "me")
	if code != exitOK || strings.Contains(out+errs, goodPassword) {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	if !in.logsIn("me", goodPassword) {
		t.Fatal("the password typed does not log in")
	}
}
