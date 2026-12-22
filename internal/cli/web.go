package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
	"github.com/fipni-app/fipni/internal/web"
)

// web is "fipni web" (a one-time link to the web page) and "fipni web
// password" (set or change the web page's name and password). Only someone
// who can open Fipni's data can do either, so run them as the user Fipni runs
// as.
func (e env) web(args []string) int {
	// The word may come before or after the options, as in
	// "fipni web password --user me" or "fipni web --user me password".
	var options, words []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			words = append(words, args[i])
			continue
		}
		options = append(options, args[i])
		switch strings.TrimLeft(args[i], "-") {
		case "data", "user":
			if i+1 < len(args) {
				options = append(options, args[i+1])
				i++
			}
		}
	}
	var user typed
	dir, words, ok := e.parse("web", append(options, words...), len(words), func(f *flag.FlagSet) { f.Var(&user, "user", "") })
	if !ok {
		return exitUsage
	}
	switch {
	case len(words) == 0 && !user.given:
		return e.webLink(dir)
	case len(words) == 1 && words[0] == "password":
		return e.webPassword(dir, user)
	}
	fmt.Fprintln(e.stderr, e.text.T("web_usage"))
	return exitUsage
}

// webLink is "fipni web": a one-time link to the person's web page. It works
// only while the server runs: with none running, another program could be
// answering at Fipni's address.
func (e env) webLink(dir string) int {
	settings, err := config.Load(dir)
	if err != nil {
		return e.failed(err)
	}
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	// Only a running Fipni can take the link. While none runs, another program
	// could be listening at its address, and would receive the code.
	if running, err := store.Running(dir); err != nil {
		return e.failed(err)
	} else if !running {
		fmt.Fprintln(e.stderr, e.text.T("web_not_running", settings.Listen))
		return exitFailed
	}
	login, expires, err := core.NewWebLink(a, time.Now())
	if err != nil {
		return e.failed(err)
	}
	// Like an invite code, the link is a secret Fipni shows once: the person
	// has to open it. It works once and expires.
	e.say("web_link_made", e.when(expires))
	_, port, _ := net.SplitHostPort(settings.NetworkListen)
	at := networkPlaces(settings, port)
	e.oneTimeLinks("web_link_network", settings.Listen, at, web.LoginPath, login)
	e.say("web_link_next")
	// While no password is set, the same code opens the setup page too.
	if _, _, set, err := a.WebAdmin(); err != nil {
		return e.failed(err)
	} else if !set {
		e.say("web_link_setup")
		e.oneTimeLinks("serve_web_setup_network", settings.Listen, at, web.SetupPath, login)
	}
	return exitOK
}

// oneTimeLinks shows a one-time link for each place where Fipni is found: listen,
// its address for this computer; the encrypted places that are this computer too;
// and those for other computers, after the message called network, or another
// when there are several. It is the same code each time, so only the first one
// used works.
func (e env) oneTimeLinks(network, listen string, at places, path, code string) {
	fmt.Fprintf(e.stdout, "\n    http://%s%s?code=%s\n\n", listen, path, code)
	encrypted := func(message string, places []string) {
		if len(places) == 0 {
			return
		}
		e.say(message)
		fmt.Fprintln(e.stdout)
		for _, place := range places {
			fmt.Fprintf(e.stdout, "    https://%s%s?code=%s\n\n", place, path, code)
		}
	}
	encrypted("web_link_here", at.here)
	if len(at.others) > 1 {
		network = "web_link_several"
	}
	encrypted(network, at.others)
}

// sayWebSetup is what "fipni serve" says while the web page has no password.
// In a terminal, it shows a one-time link to the setup page, as the person is
// there to read it. Run as a service, its output goes to the system log,
// which an agent running as the person may be able to read, and could then
// set the password first: so it only says how to set one (the maintainer's
// choice, 2026-12-21). listen is the address for this computer, at the encrypted
// ones (networkPlaces).
func (e env) sayWebSetup(a *store.Access, listen string, at places) error {
	_, _, set, err := a.WebAdmin()
	if err != nil || set {
		return err
	}
	if _, ok := terminal(e.stdout); !ok {
		e.say("serve_web_no_password")
		return nil
	}
	code, expires, err := core.NewWebSetupLink(a, time.Now())
	if err != nil {
		return err
	}
	e.say("serve_web_setup", e.when(expires))
	e.oneTimeLinks("serve_web_setup_network", listen, at, web.SetupPath, code)
	return nil
}

// terminal says whether stdin or stdout is a terminal a person types at or
// reads, and its number for reading without showing what is typed. Tests
// replace it and readHidden.
var terminal = func(stream any) (fd int, ok bool) {
	f, isFile := stream.(*os.File)
	if !isFile {
		return 0, false
	}
	fd = int(f.Fd())
	return fd, term.IsTerminal(fd)
}

// readHidden reads one line from a terminal without showing it.
var readHidden = term.ReadPassword

// maxPasswordLine is the most read for a password sent on standard input.
const maxPasswordLine = 4 << 10

// webPassword is "fipni web password": set or change the web page's name and
// password. The name is --user, or the one set before. The password is typed
// twice, not shown, when a person types at a terminal; a script sends it on
// one line to standard input. A shell can add to that line without a word: a
// byte order mark in front (PowerShell), which is dropped, or a space at the
// end (cmd), which is refused, since the login would fail with the password
// the person knows. The password is never shown, logged or kept except as an
// Argon2id hash. Every browser is logged out. It works while the server runs.
func (e env) webPassword(dir string, user typed) int {
	a, code := e.access(dir)
	if a == nil {
		return code
	}
	defer a.Close()
	name := user.text
	if !user.given {
		was, _, found, err := a.WebAdmin()
		if err != nil {
			return e.failed(err)
		}
		if !found {
			fmt.Fprintln(e.stderr, e.text.T("web_name_needed"))
			return exitUsage
		}
		name = was
	}
	if err := core.CheckWebName(name); err != nil {
		return e.failed(err)
	}

	var password string
	if fd, ok := terminal(e.stdin); ok {
		fmt.Fprint(e.stdout, e.text.T("web_password_prompt", name, core.MinWebPassword))
		first, err := readHidden(fd)
		fmt.Fprintln(e.stdout)
		if err != nil {
			return e.failed(err)
		}
		// Checked before asking again, so a short one is caught at once.
		if err := core.CheckWebPassword(string(first)); err != nil {
			return e.failed(err)
		}
		fmt.Fprint(e.stdout, e.text.T("web_password_again"))
		second, err := readHidden(fd)
		fmt.Fprintln(e.stdout)
		if err != nil {
			return e.failed(err)
		}
		if string(first) != string(second) {
			fmt.Fprintln(e.stderr, e.text.T("web_password_mismatch"))
			return exitFailed
		}
		password = string(first)
	} else {
		// Some terminals look like a pipe to a program, such as Git Bash's on
		// Windows: without this line the command would just sit there.
		fmt.Fprintln(e.stderr, e.text.T("web_password_reading"))
		line, err := bufio.NewReader(io.LimitReader(e.stdin, maxPasswordLine)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return e.failed(err)
		}
		password = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		password = strings.TrimPrefix(password, "\ufeff")
		if password == "" {
			fmt.Fprintln(e.stderr, e.text.T("web_password_none"))
			return exitFailed
		}
		if strings.TrimSpace(password) != password {
			fmt.Fprintln(e.stderr, e.text.T("web_password_spaces"))
			return exitFailed
		}
	}
	ended, err := core.SetWebPassword(a, name, password)
	if err != nil {
		return e.failed(err)
	}
	e.say("web_password_done", name, web.LoginPath)
	e.say("web_password_ended", ended)
	return exitOK
}
