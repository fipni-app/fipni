package cli

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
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

	// PowerShell can put a byte order mark in front: it is not part of the
	// password.
	if code, _, errs = in.fipniInput("\ufeff"+goodPassword+"\r\n", "en", "web", "password"); code != exitOK {
		t.Fatalf("with a byte order mark: exit %d: %s", code, errs)
	}
	if !in.logsIn("me", goodPassword) {
		t.Fatal("the byte order mark was kept as part of the password")
	}
	// It says, apart from what it prints, that it waits for a line. At a
	// terminal it asks instead.
	contains(t, "waiting", errs, "Reading the new password from one line of standard input")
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
		{"\ufeff\n", "en", "No password was given"},
		{goodPassword + " \r\n", "en", "starts or ends with a space"}, // echo secret | fipni ..., in cmd
		{" " + goodPassword + "\n", "es", "empieza o termina con un espacio"},
		{"\ufeff\t" + goodPassword, "en", "starts or ends with a space"},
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
	terminal = func(any) (int, bool) { return 7, true }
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
	if code != exitOK || strings.Contains(out+errs, goodPassword) || errs != "" {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	if !in.logsIn("me", goodPassword) {
		t.Fatal("the password typed does not log in")
	}
}

// While no password is set, "fipni serve" in a terminal shows a one-time
// link to the setup page, for an hour; run as a service (no terminal), it
// only says how to set one, and makes no code, since its output goes to a
// log an agent may read. With a password set it says nothing about it.
func TestServeOffersTheSetupPage(t *testing.T) {
	in := newInstall(t)
	old := terminal
	t.Cleanup(func() { terminal = old })
	say := func(lang string, isTerminal bool) string {
		terminal = func(any) (int, bool) { return 1, isTerminal }
		var out bytes.Buffer
		e := env{getenv: func(string) string { return "" }, text: i18n.New(lang), stdin: strings.NewReader(""), stdout: &out, stderr: &out}
		if err := e.sayWebSetup(in.store.Access, "127.0.0.1:8765", places{others: []string{"10.0.0.5:8766"}}); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	out := say("en", false)
	contains(t, "service", out, "The web page has no password yet: run fipni web password --user NAME")
	if strings.Contains(out, "code=") {
		t.Fatalf("a service printed a setup code:\n%s", out)
	}
	contains(t, "service es", say("es", false), "La página web aún no tiene contraseña: ejecuta fipni web password --user NOMBRE")

	out = say("en", true)
	links := regexp.MustCompile(`(?m)^    (\S+)/web/setup\?code=(fipni_login_[0-9a-f]{40})$`).FindAllStringSubmatch(out, -1)
	if len(links) != 2 || links[0][1] != "http://127.0.0.1:8765" || links[1][1] != "https://10.0.0.5:8766" || links[0][2] != links[1][2] {
		t.Fatalf("links: %q\n%s", links, out)
	}
	contains(t, "terminal", out, "To choose its name and password, open this link once", "From another computer")
	if ok, err := in.service.WebSetupCode(links[0][2]); err != nil || !ok {
		t.Fatalf("the printed setup code does not open the setup page: %v %v", ok, err)
	}

	if _, err := core.SetWebPassword(in.store.Access, "me", goodPassword); err != nil {
		t.Fatal(err)
	}
	for _, isTerminal := range []bool{true, false} {
		if out := say("en", isTerminal); out != "" {
			t.Errorf("with a password set (terminal %v): %q", isTerminal, out)
		}
	}
}

// "fipni web" also offers the setup page while no password is set, with the
// same code; not once one is.
func TestWebLinkOffersSetupWithoutAPassword(t *testing.T) {
	in := newInstall(t)
	code, out, errs := in.fipni("en", "web")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	login := regexp.MustCompile(`/web/login\?code=(fipni_login_[0-9a-f]{40})`).FindStringSubmatch(out)
	setup := regexp.MustCompile(`(?m)^    http://127.0.0.1:8765/web/setup\?code=(fipni_login_[0-9a-f]{40})$`).FindStringSubmatch(out)
	if login == nil || setup == nil || login[1] != setup[1] {
		t.Fatalf("login %q, setup %q:\n%s", login, setup, out)
	}
	contains(t, "web", out, "only one of the two works")
	if _, err := core.SetWebPassword(in.store.Access, "me", goodPassword); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := in.fipni("es", "web"); strings.Contains(out, "/web/setup") {
		t.Errorf("a setup link with a password set:\n%s", out)
	}
}
