package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/service"
)

// fakeService plays one kind of service and writes down what it is told to do.
type fakeService struct {
	where    service.Places
	state    service.State
	stateErr error
	done     service.Done
	err      error // of whatever is done
	kept     string
	messages []string
	did      []string
}

func (f *fakeService) Where() service.Places                        { return f.where }
func (f *fakeService) State(context.Context) (service.State, error) { return f.state, f.stateErr }

func (f *fakeService) Install(_ context.Context, lang, data string, say service.Say) (service.Done, error) {
	f.did = append(f.did, "install "+lang+" ["+data+"]")
	if f.err == nil && !f.done.Same {
		say("service_program_put", f.where.Program)
		say("service_file_put", f.where.File)
	}
	return f.done, f.err
}

func (f *fakeService) Restart(context.Context) ([]string, error) {
	f.did = append(f.did, "restart")
	return []string{"127.0.0.1:8765", "192.168.1.20:8766"}, f.err
}

func (f *fakeService) Stop(context.Context) error {
	f.did = append(f.did, "stop")
	if f.err == nil {
		f.state.Is = service.Stopped
	}
	return f.err
}

func (f *fakeService) Listens(state service.State) []string {
	if state.Is != service.Running {
		return nil
	}
	return []string{"127.0.0.1:8765"}
}

func (f *fakeService) Uninstall(context.Context) (string, error) {
	f.did = append(f.did, "uninstall")
	return f.kept, f.err
}

func (f *fakeService) Messages(context.Context, time.Time) []string { return f.messages }

// services is a computer with both kinds, neither installed, where "fipni
// service" is typed by the administrator or by a person.
type services struct {
	t         *testing.T
	own, mine *fakeService
	lang      string
	data      string // FIPNI_DATA
}

func fakeServices(t *testing.T, root bool) *services {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // its name on Windows
	s := &services{t: t, lang: "en",
		own: &fakeService{where: service.Places{Own: true, Program: "/usr/local/bin/fipni", File: "/etc/systemd/system/fipni.service",
			Home: "/var/lib/fipni", Data: "/var/lib/fipni/.fipni", Commands: service.Commands{AsOwn: "sudo -u fipni",
				Messages: "sudo journalctl -u fipni -n 50", TurnOn: "sudo systemctl enable fipni",
				Delete: "  sudo userdel --remove fipni\n  sudo rm /usr/local/bin/fipni"}}},
		mine: &fakeService{where: service.Places{Program: "/home/me/.local/bin/fipni", File: "/home/me/.config/systemd/user/fipni.service",
			Data: filepath.Join(home, ".fipni"), Commands: service.Commands{Messages: "journalctl --user -u fipni -n 50",
				TurnOn: "systemctl --user enable fipni", Always: "loginctl enable-linger"}}},
	}
	for _, f := range []*fakeService{s.own, s.mine} {
		f.state = service.State{Is: service.Stopped, Starts: service.Never}
		f.done = service.Done{New: true, Listens: []string{"127.0.0.1:8765"}}
	}
	oldOwn, oldMine, oldID, oldAsk := ownService, justMeService, geteuid, administrator
	t.Cleanup(func() { ownService, justMeService, geteuid, administrator = oldOwn, oldMine, oldID, oldAsk })
	administrator = func() bool { return root }
	ownService = func() (service.Service, error) { return s.own, nil }
	justMeService = func(func(string) string) (service.Service, error) { return s.mine, nil }
	geteuid = func() int {
		if root {
			return 0
		}
		return 1000
	}
	return s
}

func (f *fakeService) install() {
	f.state = service.State{Installed: true, Is: service.Running, Starts: service.WithComputer, Since: time.Date(2026, 12, 22, 16, 18, 0, 0, time.Local)}
	f.done.New = false
}

func (s *services) run(args ...string) (code int, stdout, stderr string) {
	s.t.Helper()
	getenv := func(key string) string {
		switch key {
		case "FIPNI_LANG":
			return s.lang
		case "FIPNI_DATA":
			return s.data
		}
		return ""
	}
	var out, errs bytes.Buffer
	code = Run(context.Background(), append([]string{"service"}, args...), getenv, strings.NewReader(""), &out, &errs)
	return code, out.String(), errs.String()
}

// Only "fipni service" gets past the refusal of the administrator, whatever
// commands there are: the list is read from the code.
func TestOnlyServiceRunsAsTheAdministrator(t *testing.T) {
	fakeServices(t, true)
	source, err := os.ReadFile("cli.go")
	if err != nil {
		t.Fatal(err)
	}
	_, dispatch, _ := strings.Cut(strings.ReplaceAll(string(source), "\r\n", "\n"), "switch command {\n\tcase \"serve\"")
	var commands []string
	for _, line := range regexp.MustCompile(`(?m)^\tcase ([^:]+):$`).FindAllStringSubmatch("\tcase \"serve\""+dispatch, -1) {
		for _, name := range strings.Split(line[1], ",") {
			commands = append(commands, strings.Trim(strings.TrimSpace(name), `"`))
		}
	}
	if len(commands) < 30 || !slices.Contains(commands, "service") || !slices.Contains(commands, "approve") {
		t.Fatalf("found %q: the pattern no longer matches the code", commands)
	}
	commands = append(commands, "no-such-command", "Service", "service ")
	allowed := []string{"service", "version", "--version", "help", "--help", "-h"}
	for _, command := range commands {
		var out, errs bytes.Buffer
		code := Run(context.Background(), []string{command}, func(string) string { return "" }, strings.NewReader(""), &out, &errs)
		refused := code == exitFailed && strings.Contains(errs.String(), "Do not run fipni as the administrator")
		if refused == slices.Contains(allowed, command) {
			t.Errorf("fipni %s as the administrator: exit %d, %q", command, code, errs.String())
		}
	}
}

// Which service a command is about, and what is refused before either is
// touched. The administrator never gets a service of their own.
func TestServiceWhose(t *testing.T) {
	const root, person = true, false
	for _, c := range []struct {
		administrator bool
		args          string
		own, mine     bool // which are installed
		code          int
		wantOwn       string // what each was told to do
		wantMine      string
		says          string
	}{
		{root, "install", false, false, exitOK, "install en []", "", "Put the program at"},
		{root, "install", true, false, exitOK, "install en []", "", ""},
		{root, "restart", true, true, exitOK, "restart", "", "takes connections at 127.0.0.1:8765, 192.168.1.20:8766"},
		{root, "uninstall", true, true, exitOK, "uninstall", "", "does not start by itself any more"},
		{root, "status", true, false, exitOK, "", "", "under its own user fipni"},
		{root, "status", false, true, exitFailed, "", "", "ask as that person, without sudo"},
		{root, "install --just-me", false, false, exitFailed, "", "", "run it without sudo"},
		{root, "restart --just-me", false, true, exitFailed, "", "", "run it without sudo"},
		{root, "uninstall --just-me", false, true, exitFailed, "", "", "run it without sudo"},
		{root, "status --just-me", false, true, exitFailed, "", "", "run it without sudo"},
		{root, "install --data /d", false, false, exitFailed, "", "", "--data goes only with --just-me. Under its own user, Fipni keeps its data in /var/lib/fipni"},
		{root, "install --data=", false, false, exitFailed, "", "", "--data goes only with --just-me"},

		{person, "install", false, false, exitFailed, "", "", "There are two ways to install, and nothing was changed yet."},
		{person, "install", true, false, exitFailed, "", "", "this needs the administrator: sudo "},
		{person, "install", false, true, exitOK, "", "install en []", ""},
		{person, "install --just-me", false, false, exitOK, "", "install en []", "WARNING: approvals are not protected."},
		{person, "install --just-me --data /d", false, false, exitOK, "", "install en [/d]", ""},
		{person, "install --just-me --data /d", false, true, exitOK, "", "install en [/d]", ""},
		{person, "install --just-me --data=", false, false, exitFailed, "", "", "--data needs the name of a folder. Nothing was changed"},
		{person, "install --just-me --data=", false, true, exitFailed, "", "", "--data needs the name of a folder"},
		{person, "install --data /d", false, false, exitFailed, "", "", "--data goes only with --just-me"},
		{person, "restart", false, true, exitOK, "", "restart", ""},
		{person, "restart", true, true, exitOK, "", "restart", ""},
		{person, "restart", true, false, exitFailed, "", "", "sudo /usr/local/bin/fipni service restart"},
		{person, "restart", false, false, exitFailed, "", "", "Fipni is not installed as a service"},
		{person, "restart --just-me", true, false, exitFailed, "", "", "Fipni is not installed as a service"},
		{person, "uninstall", false, true, exitOK, "", "uninstall", ""},
		{person, "uninstall", true, false, exitFailed, "", "", "sudo /usr/local/bin/fipni service uninstall"},
		{person, "uninstall", false, false, exitFailed, "", "", "Fipni is not installed as a service"},
		{person, "status", false, false, exitFailed, "", "", "To install it: fipni service install"},
		{person, "status", true, false, exitOK, "", "", "under its own user fipni"},
		{person, "status", false, true, exitOK, "", "", "run as you (--just-me)"},
		{person, "status --just-me", true, false, exitFailed, "", "", "Fipni is not installed as a service"},

		{person, "", false, false, exitUsage, "", "", "Usage: fipni service install"},
		{root, "", false, false, exitUsage, "", "", "Usage: fipni service install"},
		{root, "start", true, false, exitUsage, "", "", "Usage: fipni service install"},
		{root, "--just-me install", true, false, exitUsage, "", "", "Usage: fipni service install"},
		{root, "uninstall now", true, false, exitUsage, "", "", `Unexpected argument: "now"`},
		{root, "uninstall --purge", true, false, exitUsage, "", "", "purge"},
		{root, "uninstall --data /d", true, false, exitUsage, "", "", "data"},
	} {
		s := fakeServices(t, c.administrator)
		if c.own {
			s.own.install()
		}
		if c.mine {
			s.mine.install()
		}
		code, out, errs := s.run(strings.Fields(c.args)...)
		what := "fipni service " + c.args
		if c.administrator {
			what = "sudo " + what
		}
		if code != c.code || !strings.Contains(out+errs, c.says) {
			t.Errorf("%s (own %v, mine %v): exit %d, want %d and %q:\n%s%s", what, c.own, c.mine, code, c.code, c.says, out, errs)
		}
		if got := strings.Join(s.own.did, ", "); got != c.wantOwn {
			t.Errorf("%s (own %v, mine %v): the own one was told %q, want %q", what, c.own, c.mine, got, c.wantOwn)
		}
		if got := strings.Join(s.mine.did, ", "); got != c.wantMine {
			t.Errorf("%s (own %v, mine %v): the person's was told %q, want %q", what, c.own, c.mine, got, c.wantMine)
		}
	}
}

// Someone who comes in over the network may not be able to ask for services of
// their own. That does not hide the one for the whole computer.
func TestServiceWithoutASession(t *testing.T) {
	s := fakeServices(t, false)
	s.mine.stateErr = errors.New("no session here")
	s.own.install()
	if code, out, errs := s.run("status"); code != exitOK || !strings.Contains(out, "under its own user") || errs != "" {
		t.Errorf("status: exit %d, %q, %q", code, out, errs)
	}
	if code, _, errs := s.run("restart"); code != exitFailed || !strings.Contains(errs, "sudo /usr/local/bin/fipni service restart") {
		t.Errorf("restart: exit %d, %q", code, errs)
	}
	s.own.state.Installed = false
	for _, word := range []string{"status", "restart", "uninstall"} {
		if code, _, errs := s.run(word); code != exitFailed || !strings.Contains(errs, "no session here") {
			t.Errorf("%s: exit %d, %q", word, code, errs)
		}
	}
	if s.mine.did != nil || s.own.did != nil {
		t.Errorf("done all the same: %q, %q", s.mine.did, s.own.did)
	}
}

// Nor may it be known where a person's own would be, such as when Windows cannot get into the
// home folder that a program was started with. Whoever only asks how the one for the whole
// computer is, or has to be told to open the administrator's window, needs none of that.
func TestServiceWithoutAHomeFolder(t *testing.T) {
	const root, person = true, false
	for _, c := range []struct {
		administrator bool
		args          string
		own           bool // whether that one is installed
		code          int
		windows       string // what is said there
		linux         string
	}{
		{person, "status", true, exitOK, "under its own user fipni", "under its own user fipni"},
		{person, "restart", true, exitFailed, `type there: & 'C:\Program Files\Fipni\fipni.exe' service restart`, "administrator: sudo /usr/local/bin/fipni service restart"},
		{person, "uninstall", true, exitFailed, `type there: & 'C:\Program Files\Fipni\fipni.exe' service uninstall`, "administrator: sudo /usr/local/bin/fipni service uninstall"},
		{person, "install", true, exitFailed, "type there: " + thisProgram() + " service install", "administrator: sudo " + thisProgram() + " service install"},
		{person, "install", false, exitFailed, "Open a PowerShell window as the administrator", "It asks for the administrator's password"},
		// Here it is about the person's own, and so the reason is told.
		{person, "status", false, exitFailed, "no home folder", "no home folder"},
		{person, "restart", false, exitFailed, "no home folder", "no home folder"},
		{person, "uninstall", false, exitFailed, "no home folder", "no home folder"},
		{person, "status --just-me", true, exitFailed, "no home folder", "no home folder"},
		{person, "install --just-me", false, exitFailed, "no home folder", "no home folder"},
		{person, "install --just-me --data /d", true, exitFailed, "no home folder", "no home folder"},
		{person, "restart --just-me", true, exitFailed, "no home folder", "no home folder"},
		{person, "uninstall --just-me", true, exitFailed, "no home folder", "no home folder"},

		// sudo makes somebody else of a person, and the administrator's window on Windows does not.
		{root, "status --just-me", true, exitFailed, "no home folder", "run it without sudo"},
		{root, "install --just-me", false, exitFailed, "no home folder", "run it without sudo"},
		{root, "restart --just-me", true, exitFailed, "no home folder", "run it without sudo"},
		{root, "uninstall --just-me", true, exitFailed, "no home folder", "run it without sudo"},

		{root, "status", true, exitOK, "under its own user fipni", "under its own user fipni"},
		{root, "install", false, exitOK, "setup questions", "setup questions"},
	} {
		for system, says := range map[string]string{"Windows": c.windows, "Linux": c.linux} {
			s := fakeServices(t, c.administrator)
			if system == "Windows" {
				s = onWindows(t, c.administrator, "en")
			}
			justMeService = func(func(string) string) (service.Service, error) { return nil, errors.New("no home folder") }
			if c.own {
				s.own.install()
			}
			code, out, errs := s.run(strings.Fields(c.args)...)
			if code != c.code || !strings.Contains(out+errs, says) {
				t.Errorf("%s, fipni service %s (administrator %v, own %v): exit %d, want %d and %q:\n%s%s", system, c.args, c.administrator, c.own, code, c.code, says, out, errs)
			}
			if strings.Contains(out+errs, "no home folder") != (says == "no home folder") {
				t.Errorf("%s, fipni service %s (administrator %v, own %v): the reason has nothing to do with it, or is the only one:\n%s%s", system, c.args, c.administrator, c.own, out, errs)
			}
			if (!c.administrator || strings.Contains(c.args, "--just-me")) && s.own.did != nil {
				t.Errorf("%s, fipni service %s: done all the same: %q", system, c.args, s.own.did)
			}
		}
	}
}

func TestServiceInstallSays(t *testing.T) {
	s := fakeServices(t, true)
	s.own.state = service.State{Installed: true, Is: service.Running, Starts: service.WithComputer}
	_, out, _ := s.run("install")
	for _, want := range []string{"Put the program at /usr/local/bin/fipni.\n", "It takes connections at 127.0.0.1:8765.\n", "\nIt starts with the computer.\n",
		"sudo -u fipni /usr/local/bin/fipni setup questions\n", "sudo /usr/local/bin/fipni service restart\n", "sudo -u fipni /usr/local/bin/fipni web password --user admin\n",
		"sudo -u fipni /usr/local/bin/fipni invite NAME\n", "/var/lib/fipni/.fipni."} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Fipni runs as you") || strings.Contains(out, "%!") {
		t.Errorf("under its own user:\n%s", out)
	}
	// A later time needs no first steps.
	s.own.done = service.Done{Listens: []string{"127.0.0.1:8765"}}
	if _, out, _ := s.run("install"); strings.Contains(out, "Next, for the person") || !strings.Contains(out, "Fipni is running.") {
		t.Errorf("a newer program:\n%s", out)
	}
	s.own.done.Same = true
	if _, out, _ := s.run("install"); !strings.Contains(out, "Nothing was changed.") || strings.Contains(out, "Put the program") {
		t.Errorf("the same program:\n%s", out)
	}
	// It came up by itself after an install that had failed: nobody was told these yet.
	s.own.done.New = true
	if _, out, _ := s.run("install"); !strings.Contains(out, "Nothing was changed.") || !strings.Contains(out, "Next, for the person") {
		t.Errorf("the same program, for the first time:\n%s", out)
	}

	s = fakeServices(t, false)
	s.lang = "es"
	s.mine.where.Data = "/mnt/my wiki"
	s.mine.state = service.State{Installed: true, Is: service.Running, Starts: service.AtLogin}
	_, out, _ = s.run("install", "--just-me")
	for _, want := range []string{"AVISO: las aprobaciones no están protegidas.", "loginctl enable-linger", "/home/me/.local/bin/fipni setup questions --data '/mnt/my wiki'\n",
		"web password --data '/mnt/my wiki' --user admin\n", "/home/me/.local/bin/fipni invite --data '/mnt/my wiki' NOMBRE\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "sudo ") || strings.Contains(out, "%!") {
		t.Errorf("for one person:\n%s", out)
	}
}

// FIPNI_DATA is about a person's own Fipni, and only about a new one. It names no
// folder for the one under its own user, nor for one that has its folder already.
func TestServiceFolderFromTheEnvironment(t *testing.T) {
	const root, person = true, false
	for _, c := range []struct {
		administrator bool
		args          string
		installed     bool
		want          string
	}{
		{root, "install", false, "install en []"},
		{root, "install", true, "install en []"},
		{person, "install", true, "install en []"},
		{person, "install --just-me", true, "install en []"},
		{person, "install --just-me", false, "install en [/from/the/environment]"},
		{person, "install --just-me --data /named", false, "install en [/named]"},
		{person, "install --just-me --data /named", true, "install en [/named]"},
		{person, "install --just-me --data=", false, ""},
	} {
		s := fakeServices(t, c.administrator)
		s.data = "/from/the/environment"
		if c.installed {
			s.own.install()
			s.mine.install()
		}
		s.run(strings.Fields(c.args)...)
		if did := strings.Join(append(s.own.did, s.mine.did...), ", "); did != c.want {
			t.Errorf("administrator %v, %s, installed %v: %q, want %q", c.administrator, c.args, c.installed, did, c.want)
		}
	}
	// Its service file was deleted, and it still runs: nobody knows its folder any more.
	gone := func(args ...string) (s *services, code int, said string) {
		s = fakeServices(t, person)
		s.data = "/from/the/environment"
		s.mine.install()
		s.mine.state.NoFile = true
		code, out, errs := s.run(args...)
		return s, code, out + errs
	}
	if s, _, _ := gone("install", "--just-me"); !slices.Equal(s.mine.did, []string{"install en [/from/the/environment]"}) {
		t.Errorf("no service file, install --just-me: %q", s.mine.did)
	}
	if s, code, said := gone("install"); code != exitFailed || s.mine.did != nil || !strings.Contains(said, "There are two ways to install") {
		t.Errorf("no service file, install: exit %d, %q\n%s", code, s.mine.did, said)
	}
	if s, code, said := gone("uninstall"); code != exitOK || !slices.Equal(s.mine.did, []string{"uninstall"}) || !strings.Contains(said, "the data folder: ?,") {
		t.Errorf("no service file, uninstall: exit %d, %q\n%s", code, s.mine.did, said)
	}
	if _, code, said := gone("status"); code != exitOK || !strings.Contains(said, "It is running") || strings.Contains(said, "Its data folder") ||
		!strings.Contains(said, "It does not start by itself. To change that: /home/me/.local/bin/fipni service install --just-me\n") {
		t.Errorf("no service file, status: exit %d\n%s", code, said)
	}
	// Under its own user, the folder is always the same one.
	own := fakeServices(t, root)
	own.own.install()
	own.own.state.NoFile = true
	if _, out, _ := own.run("status"); !strings.Contains(out, "Its data folder: /var/lib/fipni/.fipni") ||
		!strings.Contains(out, "To change that: sudo /usr/local/bin/fipni service install\n") {
		t.Errorf("no service file, status under its own user:\n%s", out)
	}
	// Whether there is one cannot be asked: then nothing is guessed.
	s := fakeServices(t, person)
	s.data = "/from/the/environment"
	s.mine.stateErr = errors.New("no session here")
	if code, _, errs := s.run("install", "--just-me"); code != exitFailed || !strings.Contains(errs, "no session here") || s.mine.did != nil {
		t.Errorf("no session: exit %d, %q, %q", code, errs, s.mine.did)
	}
}

// Under its own user Fipni warns when others can change its program all the same.
func TestServiceWarnsOfAChangeableProgram(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("whose a file is does not count here")
	}
	s := fakeServices(t, true)
	program := filepath.Join(t.TempDir(), "fipni")
	if err := os.WriteFile(program, nil, 0o755); err != nil { // mine, not the administrator's
		t.Fatal(err)
	}
	s.own.where.Program = program
	// The warning names the real file, behind any link: a Mac's folder for tries is reached through one.
	real, err := filepath.EvalSymlinks(program)
	if err != nil {
		t.Fatal(err)
	}
	// Also when it was opened to others later: these are what a person types from then on.
	for _, word := range []string{"install", "restart", "status"} {
		code, out, errs := s.run(word)
		if code != exitOK || errs != "" || !strings.Contains(out, "WARNING: approvals are not protected. Someone other than the administrator can change this") || !strings.Contains(out, ": "+real+"\n") {
			t.Errorf("%s: exit %d, no warning:\n%s%s", word, code, out, errs)
		}
		s.own.install()
	}
	// The administrator's own program can be changed by nobody else.
	s.own.where.Program = "/bin/sh"
	for _, word := range []string{"install", "restart", "status"} {
		if code, out, _ := s.run(word); code != exitOK || strings.Contains(out, "WARNING") {
			t.Errorf("%s: exit %d, a warning for nothing:\n%s", word, code, out)
		}
	}
	// A person's own one can always be changed by that person. Its status says what that
	// means, and a restart says nothing.
	p := fakeServices(t, false)
	p.mine.install()
	p.mine.where.Program = program
	if _, out, _ := p.run("restart", "--just-me"); strings.Contains(out, "WARNING") {
		t.Errorf("a restart with --just-me:\n%s", out)
	}
	if _, out, _ := p.run("status"); strings.Count(out, "WARNING") != 1 || strings.Contains(out, program) {
		t.Errorf("the status of one with --just-me:\n%s", out)
	}
}

// The usual folder needs no --data in the person's commands.
func TestServiceUsualFolder(t *testing.T) {
	s := fakeServices(t, false)
	if _, out, _ := s.run("install", "--just-me"); strings.Contains(out, "--data") || !strings.Contains(out, "fipni invite NAME\n") {
		t.Errorf("%s", out)
	}
}

// A Fipni that does not stay up is a failure, with its own words for why. They
// can hold text from anywhere, so nothing in them reaches the terminal as it is.
func TestServiceFailureShowsWhy(t *testing.T) {
	for _, word := range []string{"install", "restart"} {
		for _, failure := range []error{service.ErrStopped, service.ErrSlow} {
			s := fakeServices(t, true)
			s.own.install()
			s.own.err = failure
			s.own.messages = []string{"config.json: a mistake", "\x1b[2Jgone"}
			code, out, errs := s.run(word)
			if code != exitFailed || !strings.Contains(errs, "\n  config.json: a mistake\n") || !strings.Contains(errs, "sudo journalctl -u fipni") {
				t.Errorf("%s, %v: exit %d, %q", word, failure, code, errs)
			}
			if strings.Contains(errs, "\x1b") || strings.Contains(out, "It takes connections") {
				t.Errorf("%s, %v: %q, %q", word, failure, out, errs)
			}
		}
		// Refused before anything was started: there are no messages to show.
		s := fakeServices(t, true)
		s.own.install()
		s.own.err = errors.New("no such luck")
		s.own.messages = []string{"from before"}
		if code, _, errs := s.run(word); code != exitFailed || errs != "Fipni could not do that: no such luck\n" {
			t.Errorf("%s refused: exit %d, %q", word, code, errs)
		}
	}
}

func TestServiceStatusSays(t *testing.T) {
	for is, want := range map[string]string{
		service.Running:  "  It is running, since 2026-12-22 16:18.\n",
		service.Starting: "  It is starting.\n",
		service.Retrying: "  It is NOT running: it stopped with an error, and the computer tries again",
		service.Failed:   "  It is NOT running: it stopped with an error.\n",
		service.Stopped:  "  It is NOT running.\n",
	} {
		s := fakeServices(t, false)
		s.own.install()
		s.own.state.Is = is
		code, out, errs := s.run("status")
		if (code == exitOK) != (is == service.Running) || !strings.Contains(out, want) || errs != "" {
			t.Errorf("%s: exit %d, %q, %q", is, code, out, errs)
		}
	}
	for starts, want := range map[string][2]string{
		service.WithComputer: {"  It starts with the computer.\n", "  It starts with the computer.\n"},
		service.AtLogin:      {"  It starts when you log in", "  It starts when you log in"},
		service.Never:        {"To change that: sudo systemctl enable fipni\n", "To change that: systemctl --user enable fipni\n"},
	} {
		s := fakeServices(t, false)
		s.own.install()
		s.mine.install()
		s.own.state.Starts, s.mine.state.Starts = starts, starts
		_, out, _ := s.run("status")
		own, mine, both := strings.Cut(out, "\n\n")
		if !both || !strings.Contains(own, "under its own user fipni:") || !strings.Contains(mine, "(--just-me):") {
			t.Fatalf("both kinds:\n%s", out)
		}
		if !strings.Contains(own+"\n", want[0]) || !strings.Contains(mine, want[1]) || strings.Contains(out, "%!") {
			t.Errorf("%s:\n%s", starts, out)
		}
		if strings.Contains(own, "WARNING") || !strings.Contains(mine, "WARNING: approvals are not protected.") {
			t.Errorf("the warning belongs to the second only:\n%s", out)
		}
		if !strings.Contains(own, "Its data folder: /var/lib/fipni/.fipni\n") || !strings.Contains(own, ": sudo journalctl -u fipni -n 50") || !strings.Contains(mine, ": journalctl --user -u fipni -n 50") {
			t.Errorf("the folder or the messages:\n%s", out)
		}
	}
	// A script that asks must hear of one that does not run, whichever it is.
	s := fakeServices(t, false)
	s.own.install()
	s.mine.install()
	s.own.state.Is = service.Failed
	if code, _, _ := s.run("status"); code != exitFailed {
		t.Errorf("one of two does not run: exit %d", code)
	}
	// A changed service file does not say where the data is.
	s.own.where.Data = ""
	if _, out, _ := s.run("status"); strings.Count(out, "Its data folder:") != 1 {
		t.Errorf("a folder that is not known:\n%s", out)
	}
}

func TestServiceStopSays(t *testing.T) {
	for root, on := range map[bool]string{true: "sudo /usr/local/bin/fipni service restart", false: "/home/me/.local/bin/fipni service restart"} {
		s := fakeServices(t, root)
		f := s.mine
		if root {
			f = s.own
		}
		f.install()
		code, out, errs := s.run("stop")
		if code != exitOK || errs != "" || !slices.Equal(f.did, []string{"stop"}) || !strings.HasPrefix(out, "Fipni is off.\nIt starts with the computer.") || !strings.HasSuffix(out, "To turn it on: "+on+"\n") {
			t.Errorf("exit %d, %q\n%s%s", code, f.did, out, errs)
		}
		f.err = errors.New("it does not work")
		if code, out, errs = s.run("stop"); code != exitFailed || out != "" || !strings.Contains(errs, "it does not work") {
			t.Errorf("exit %d, %q, %q", code, out, errs)
		}
	}
	// One that does not stop was not to be removed, so nothing is said of that.
	for lang, want := range map[string]string{"en": "it still runs (process 7)", "es": "sigue en marcha (proceso 7)"} {
		s := fakeServices(t, true)
		s.lang = lang
		s.own.install()
		s.own.err = i18n.Err("err_service_still_running", 7)
		if code, _, errs := s.run("stop"); code != exitFailed || !strings.Contains(errs, want) || strings.Contains(errs, "left in place") || strings.Contains(errs, "se ha dejado en su sitio") {
			t.Errorf("exit %d, %s", code, errs)
		}
	}
	// Without sudo, the one under its own user is not stopped, and it says what to type.
	s := fakeServices(t, false)
	s.own.install()
	if code, _, errs := s.run("stop"); code != exitFailed || len(s.own.did) > 0 || !strings.Contains(errs, "sudo /usr/local/bin/fipni service stop") {
		t.Errorf("exit %d, %q, %q", code, s.own.did, errs)
	}
}

// Another program reads this, so it stays as it is.
func TestServiceStatusForAProgram(t *testing.T) {
	s := fakeServices(t, false)
	if code, out, errs := s.run("status", "--json"); code != exitOK || out != "[]\n" || errs != "" {
		t.Errorf("none: exit %d, %q, %q", code, out, errs)
	}
	s.own.install()
	s.own.state.Since = time.Date(2026, 12, 22, 16, 18, 0, 0, time.UTC)
	own := `{"own":true,"is":"running","since":"2026-12-22T16:18:00Z","starts":"with_computer","listens":["127.0.0.1:8765"]}`
	if code, out, _ := s.run("status", "--json"); code != exitOK || out != "["+own+"]\n" {
		t.Errorf("exit %d, %q", code, out)
	}
	s.mine.install()
	s.mine.state = service.State{Installed: true, Is: service.Failed, Starts: service.AtLogin}
	if code, out, _ := s.run("status", "--json"); code != exitOK || out != "["+own+`,{"own":false,"is":"failed","starts":"at_login"}]`+"\n" {
		t.Errorf("both, and one failed: exit %d, %q", code, out)
	}
	if _, out, _ := s.run("status", "--json", "--just-me"); strings.Contains(out, `"own":true`) || !strings.Contains(out, "failed") {
		t.Errorf("only mine: %q", out)
	}
	// What can be told is told; an answer that is not known is not "none".
	s.own.stateErr = errors.New("nobody answers")
	if code, out, _ := s.run("status", "--json"); code != exitOK || !strings.Contains(out, "failed") {
		t.Errorf("one is not known: exit %d, %q", code, out)
	}
	s.mine.stateErr = s.own.stateErr
	if code, out, errs := s.run("status", "--json"); code != exitFailed || out != "" || !strings.Contains(errs, "nobody answers") {
		t.Errorf("neither is known: exit %d, %q, %q", code, out, errs)
	}
	if code, _, _ := s.run("restart", "--json"); code != exitUsage {
		t.Errorf("--json with restart: exit %d", code)
	}
}

func TestServiceUninstallSays(t *testing.T) {
	s := fakeServices(t, true)
	s.own.install()
	_, out, _ := s.run("uninstall")
	for _, want := range []string{"The service file /etc/systemd/system/fipni.service is removed.\n", "its folder: /var/lib/fipni, with the pages, settings, keys and backups\n",
		"sudo /usr/local/bin/fipni service install\n", "for good:\n  sudo userdel --remove fipni\n  sudo rm /usr/local/bin/fipni\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "it is kept as") {
		t.Errorf("nothing was kept:\n%s", out)
	}
	s.own.kept = "/etc/systemd/system/fipni.service.old"
	if _, out, _ := s.run("uninstall"); !strings.Contains(out, "it is kept as /etc/systemd/system/fipni.service.old.\n") {
		t.Errorf("a changed file:\n%s", out)
	}
	s.own.err = errors.New("it did not stop")
	if code, out, errs := s.run("uninstall"); code != exitFailed || out != "" || !strings.Contains(errs, "it did not stop") {
		t.Errorf("a failure: exit %d, %q, %q", code, out, errs)
	}

	s = fakeServices(t, false)
	s.mine.install()
	s.mine.where.Data = "/mnt/it's mine"
	if _, out, _ := s.run("uninstall"); !strings.Contains(out, `/home/me/.local/bin/fipni service install --just-me --data '/mnt/it'\''s mine'`+"\n") || strings.Contains(out, "sudo") {
		t.Errorf("for one person:\n%s", out)
	}
}

// On a Mac everything that a person is told to type is the Mac's, in both languages.
func TestServiceOnAMac(t *testing.T) {
	mac := func(administrator bool, lang string) *services {
		s := fakeServices(t, administrator)
		s.lang = lang
		s.own.where = service.Places{Own: true, Program: "/Library/Fipni/fipni", File: "/Library/LaunchDaemons/x.plist", Home: "/Library/Fipni/home",
			Data: "/Library/Fipni/home/.fipni", Log: "/Library/Fipni/fipni.log", Top: "/Library/Fipni", Commands: service.Commands{AsOwn: "sudo -H -u fipni",
				Messages: "sudo tail -n 50 /Library/Fipni/fipni.log", TurnOn: "sudo /Library/Fipni/fipni service install",
				Delete: "  sudo dscl . -delete /Users/fipni\n  sudo dscl . -delete /Groups/fipni\n  sudo rm -r /Library/Fipni"}}
		s.mine.where.Commands = service.Commands{Messages: "tail -n 50 ~/Library/Logs/fipni.log", TurnOn: "~/.local/bin/fipni service install"}
		s.own.install()
		s.mine.install()
		return s
	}
	for lang, name := range map[string]string{"en": "NAME", "es": "NOMBRE"} {
		all := ""
		says := func(s *services, args string, want ...string) {
			t.Helper()
			_, out, errs := s.run(strings.Fields(args)...)
			all += out + errs
			for _, w := range want {
				if !strings.Contains(out+errs, w) {
					t.Errorf("%s, %s: no %q in:\n%s%s", lang, args, w, out, errs)
				}
			}
		}
		s := mac(true, lang)
		s.own.done.New = true
		says(s, "install", "sudo -H -u fipni /Library/Fipni/fipni setup questions\n", "sudo /Library/Fipni/fipni service restart\n",
			"sudo -H -u fipni /Library/Fipni/fipni web password --user admin\n", "sudo -H -u fipni /Library/Fipni/fipni invite "+name+"\n", "/Library/Fipni/home/.fipni.")
		says(s, "uninstall", ":\n  sudo dscl . -delete /Users/fipni\n  sudo dscl . -delete /Groups/fipni\n  sudo rm -r /Library/Fipni\n", "sudo /Library/Fipni/fipni service install\n")
		s.own.err = service.ErrStopped
		says(s, "restart", ": sudo tail -n 50 /Library/Fipni/fipni.log\n")

		s = mac(false, lang)
		s.mine.state.Starts = service.AtLogin
		says(s, "status", ": sudo tail -n 50 /Library/Fipni/fipni.log\n", ": tail -n 50 ~/Library/Logs/fipni.log\n")
		says(s, "install")
		s.own.state.Starts, s.mine.state.Starts = service.Never, service.Never
		says(s, "status", ": sudo /Library/Fipni/fipni service install\n", ": ~/.local/bin/fipni service install\n")
		for _, linux := range []string{"systemctl", "journalctl", "loginctl", "userdel", "/usr/local", "/var/lib", "sudo -u", "%!", "other services", "demás servicios"} {
			if strings.Contains(all, linux) {
				t.Errorf("%s: %q in what a Mac says:\n%s", lang, linux, all)
			}
		}
	}
}

// Where there is no such service yet, every form says so, for whoever asks.
func TestServiceOnAnotherSystem(t *testing.T) {
	for _, administrator := range []bool{true, false} {
		// Each in a test of its own: fakeServices sets the home folder to one of the test's, and
		// the real JustMe below has to get this computer's again.
		t.Run(fmt.Sprintf("administrator %v", administrator), func(t *testing.T) {
			s := fakeServices(t, administrator)
			ownService = func() (service.Service, error) { return nil, service.ErrNotHere }
			justMeService = func(func(string) string) (service.Service, error) { return nil, service.ErrNotHere }
			for _, word := range []string{"install", "status", "restart", "uninstall"} {
				if code, out, errs := s.run(word); code != exitFailed || out != "" || !strings.Contains(errs, "works only on Linux, macOS and Windows so far") {
					t.Errorf("%s: exit %d, %q, %q", word, code, out, errs)
				}
			}
		})
	}
	if slices.Contains([]string{"linux", "darwin", "windows"}, runtime.GOOS) {
		if _, err := service.JustMe(os.Getenv); err != nil {
			t.Errorf("the person's own here: %v", err)
		}
		return
	}
	if _, err := service.OwnUser(); !errors.Is(err, service.ErrNotHere) {
		t.Errorf("the real one here: %v", err)
	}
	if _, err := service.JustMe(os.Getenv); !errors.Is(err, service.ErrNotHere) {
		t.Errorf("the real one here: %v", err)
	}
}

// onWindows is a computer with Windows, where an administrator's window is the person's too.
func onWindows(t *testing.T, root bool, lang string) *services {
	t.Helper()
	s := fakeServices(t, root)
	s.lang = lang
	const program, home = `C:\Program Files\Fipni`, `C:\ProgramData\Fipni`
	s.own.where = service.Places{Own: true, Program: program + `\fipni.exe`, File: "fipni", Home: home, Data: home + `\data`, Log: home + `\fipni.log`, Top: program,
		Commands: service.Commands{Messages: "Get-Content fipni.log", TurnOn: `.\fipni service install`, Delete: "  Remove-Item fipni", Firewall: "netsh localport=",
			Warning: "service_agents_windows", Words: "_windows"}}
	const mine = `C:\Users\it's me\AppData\Local\Programs\Fipni`
	s.mine.where = service.Places{Program: mine + `\fipni.exe`, File: "Fipni-S-1-5-21-1", Data: s.mine.where.Data, Log: `C:\fipni.log`, Top: mine,
		Commands: service.Commands{Messages: "Get-Content mine.log", TurnOn: "& 'mine' service install --just-me", Firewall: "netsh mine localport=", Words: "_windows_task", Stays: true}}
	return s
}

// On Windows there is no sudo and no service file. An administrator's window has both kinds
// at hand, and an ordinary one only the person's own.
func TestServiceOnWindows(t *testing.T) {
	const root, person = true, false
	const none, own, mine, both = "", "own", "mine", "own mine"
	for _, c := range []struct {
		administrator bool
		args          string
		installed     string
		code          int
		own, mine     string // what each of them is told to do
		says          string
	}{
		{root, "install", none, exitOK, "install en []", "", "setup questions"},
		{root, "install", own, exitOK, "install en []", "", "WARNING: approvals are protected only from agents that run under an ordinary account."},
		{root, "install", mine, exitOK, "install en []", "", "setup questions"},
		{root, "install --just-me", none, exitOK, "", "install en []", "WARNING: approvals are not protected."},
		{root, "install --just-me", mine, exitOK, "", "install en []", "WARNING: approvals are not protected."},
		{root, "install --just-me --data /d", none, exitOK, "", "install en [/d]", "setup questions"},
		{root, "install --data /d", none, exitFailed, "", "", `Under its own user, Fipni keeps its data in C:\ProgramData\Fipni`},
		{root, "restart", own, exitOK, "restart", "", "takes connections at 127.0.0.1:8765, 192.168.1.20:8766"},
		{root, "restart", mine, exitOK, "", "restart", "takes connections at"},
		{root, "restart", both, exitOK, "restart", "", "takes connections at"},
		{root, "restart --just-me", both, exitOK, "", "restart", "takes connections at"},
		{root, "restart", none, exitFailed, "", "", "not installed as a service"},
		{root, "restart --just-me", own, exitFailed, "", "", "not installed as a service"},
		{root, "uninstall", own, exitOK, "uninstall", "", `The service "fipni" is removed.`},
		{root, "uninstall", mine, exitOK, "", "uninstall", `The task "Fipni-S-1-5-21-1" is removed.`},
		{root, "uninstall", both, exitOK, "uninstall", "", `The service "fipni" is removed.`},
		{root, "uninstall --just-me", both, exitOK, "", "uninstall", `The task "Fipni-S-1-5-21-1" is removed.`},
		{root, "uninstall --just-me", own, exitFailed, "", "", "not installed as a service"},
		{root, "status", own, exitOK, "", "", "under its own user fipni"},
		{root, "status", mine, exitOK, "", "", "run as you (--just-me)"},
		{root, "status --just-me", own, exitFailed, "", "", "To install it: fipni service install"},
		{root, "status", none, exitFailed, "", "", "To install it: fipni service install"},

		{person, "status", own, exitOK, "", "", "under its own user fipni"},
		{person, "status", mine, exitOK, "", "", "run as you (--just-me)"},
		{person, "status", none, exitFailed, "", "", "To install it: fipni service install"},
		{person, "install --just-me", none, exitOK, "", "install en []", "WARNING: approvals are not protected."},
		{person, "install", none, exitFailed, "", "", "There are two ways to install, and nothing was changed yet."},
		{person, "install", mine, exitOK, "", "install en []", "WARNING: approvals are not protected."},
		{person, "install", own, exitFailed, "", "", "so this needs the administrator. Open a PowerShell window as the administrator"},
		{person, "restart", own, exitFailed, "", "", "so this needs the administrator."},
		{person, "restart", mine, exitOK, "", "restart", "takes connections at"},
		{person, "uninstall", own, exitFailed, "", "", "so this needs the administrator."},
		{person, "uninstall", mine, exitOK, "", "uninstall", `The task "Fipni-S-1-5-21-1" is removed.`},
		{person, "uninstall", none, exitFailed, "", "", "not installed as a service"},
		{person, "install --data /d", none, exitFailed, "", "", `Under its own user, Fipni keeps its data in C:\ProgramData\Fipni`},
	} {
		s := onWindows(t, c.administrator, "en")
		if strings.Contains(c.installed, own) {
			s.own.install()
		}
		if strings.Contains(c.installed, mine) {
			s.mine.install()
		}
		code, out, errs := s.run(strings.Fields(c.args)...)
		if code != c.code || !strings.Contains(out+errs, c.says) || strings.Join(s.own.did, ", ") != c.own || strings.Join(s.mine.did, ", ") != c.mine {
			t.Errorf("fipni service %s (administrator %v, installed %q): exit %d, %q, %q:\n%s%s", c.args, c.administrator, c.installed, code, s.own.did, s.mine.did, out, errs)
		}
	}
	// Both are there, and neither hides the other.
	s := onWindows(t, root, "en")
	s.own.install()
	s.mine.install()
	if code, out, _ := s.run("status"); code != exitOK || !strings.Contains(out, "under its own user fipni") || !strings.Contains(out, "run as you (--just-me)") {
		t.Errorf("both: exit %d\n%s", code, out)
	}
	// When it is not known whether the first is there, the second is not taken for it.
	s = onWindows(t, root, "en")
	s.mine.install()
	s.own.stateErr = errors.New("no answer")
	if code, _, errs := s.run("uninstall"); code != exitFailed || !strings.Contains(errs, "no answer") || s.own.did != nil || s.mine.did != nil {
		t.Errorf("no answer about the first: exit %d, %q, %q, %s", code, s.own.did, s.mine.did, errs)
	}

	for _, lang := range []string{"en", "es"} {
		all := ""
		says := func(s *services, args string, want ...string) {
			t.Helper()
			_, out, errs := s.run(strings.Fields(args)...)
			all += out + errs
			for _, w := range want {
				if !strings.Contains(out+errs, w) {
					t.Errorf("%s, %s: no %q in:\n%s%s", lang, args, w, out, errs)
				}
			}
		}
		s := onWindows(t, root, lang)
		says(s, "install", `cd "C:\Program Files\Fipni"`+"\n", ".\\fipni setup questions\n", ".\\fipni service restart\n", ".\\fipni web password --user admin\n", `C:\ProgramData\Fipni\data.`)
		s.own.kept = "x.old"
		says(s, "uninstall --just-me")
		s.own.install()
		says(s, "uninstall", `"fipni"`, " x.old.\n", ".\\fipni service install\n", ":\n  Remove-Item fipni\n", `C:\ProgramData\Fipni,`)
		// Another computer may not get through. Fipni does not change that by itself.
		says(s, "restart", ":\n  netsh localport=8766\n")
		s = onWindows(t, person, lang)
		s.own.install()
		says(s, "uninstall", ": & 'C:\\Program Files\\Fipni\\fipni.exe' service uninstall\n")
		// The program to put there is the one that says this.
		says(s, "install", ": "+thisProgram()+" service install\n")
		says(onWindows(t, person, lang), "install", "\n  "+thisProgram()+" service install\n", "\n  "+thisProgram()+" service install --just-me\n")

		// A person's own, in their own words. Their name can have a quote in it.
		name := map[string]string{"en": "NAME", "es": "NOMBRE"}[lang]
		const program = `& 'C:\Users\it''s me\AppData\Local\Programs\Fipni\fipni.exe'`
		s = onWindows(t, person, lang)
		says(s, "install --just-me", `cd 'C:\Users\it''s me\AppData\Local\Programs\Fipni'`+"\n", ".\\fipni setup questions\n", ".\\fipni service restart\n", ".\\fipni web password --user admin\n", ".\\fipni invite "+name+"\n", `"Fipni-S-1-5-21-1"`)
		s.mine.install()
		says(s, "restart", ":\n  netsh mine localport=8766\n")
		// An administrator's window has both kinds at hand, and means the other one without the word.
		for _, words := range []string{"stop", "stop --just-me"} {
			says(s, words, ": "+program+" service restart --just-me\n")
		}
		s.mine.kept = "y.old"
		says(s, "uninstall", `"Fipni-S-1-5-21-1"`, " y.old.\n", ` C:\Users\it's me\AppData\Local\Programs\Fipni\fipni.exe`+"\n", ": "+program+" service install --just-me\n")
		s.mine.where.Data = `D:\it's mine`
		s.mine.done.New = true
		says(s, "install --just-me", ".\\fipni setup questions --data 'D:\\it''s mine'\n", ".\\fipni invite --data 'D:\\it''s mine' "+name+"\n")
		says(s, "uninstall", ": "+program+" service install --just-me --data 'D:\\it''s mine'\n")
		s.mine.state.Starts, s.mine.state.Is = service.Never, service.Retrying
		says(s, "status", ": & 'mine' service install --just-me\n", ": Get-Content mine.log\n", map[string]string{"en": "tries again every minute", "es": "cada minuto"}[lang])
		s.mine.state.NoFile = true // the task was deleted while Fipni runs
		says(s, "status", ": & 'mine' service install --just-me\n")
		s.mine.err = service.ErrStopped
		says(s, "restart", map[string]string{"en": "goes on trying, every minute", "es": "cada minuto"}[lang])
		s.mine.err = nil
		for _, other := range []string{"sudo", "%!", "journalctl", "service file", "archivo de servicio", "service_", "few seconds", "pocos segundos"} {
			if strings.Contains(all, other) {
				t.Errorf("%s: %q in what Windows says:\n%s", lang, other, all)
			}
		}
	}
	// Only this computer can connect: there is nothing for the firewall to let in.
	s = onWindows(t, root, "en")
	if _, out, _ := s.run("install"); strings.Contains(out, "netsh") {
		t.Errorf("the firewall's command for this computer alone:\n%s", out)
	}
	// Elsewhere nothing is said about it.
	s = fakeServices(t, root)
	if _, out, _ := s.run("restart"); strings.Contains(out, "irewall") || !strings.Contains(out, "192.168.1.20") {
		t.Errorf("the firewall on Linux:\n%s", out)
	}
}

// A program in Windows' shell: in quotes, whatever is in its name, and started.
func TestPowerShell(t *testing.T) {
	for program, want := range map[string]string{
		`C:\Program Files\Fipni\fipni.exe`: `& 'C:\Program Files\Fipni\fipni.exe'`,
		`C:\it's $here\fipni.exe`:          `& 'C:\it''s $here\fipni.exe'`,
		`C:\it’s ‘so‚ ‛fipni.exe`:          `& 'C:\it’’s ‘‘so‚‚ ‛‛fipni.exe'`,
	} {
		if got := powerShell(program); got != want {
			t.Errorf("%s: %s, want %s", program, got, want)
		}
	}
}

// The installed program on Windows has the service's data folder: not the person's own, and
// not the one that a variable names, which an agent may have set.
func TestTheInstalledProgramFindsItsData(t *testing.T) {
	old := installedData
	t.Cleanup(func() { installedData = old })
	service, other, named := t.TempDir(), t.TempDir(), t.TempDir()
	getenv := func(name string) string { return map[string]string{"FIPNI_DATA": other}[name] }
	folder := func(args ...string) string {
		dir, _, ok := env{getenv: getenv, stdout: os.Stdout, stderr: os.Stderr}.parse("approvals", args, 0)
		if !ok {
			t.Error(args)
		}
		return dir
	}
	installedData = func(func(string) string) (string, error) { return service, nil }
	if got := folder(); got != service {
		t.Errorf("the installed program looks in %s", got)
	}
	if got := folder("--data", named); got != named {
		t.Errorf("with --data it looks in %s", got)
	}
	installedData = func(func(string) string) (string, error) { return "", nil }
	if got := folder(); got != other {
		t.Errorf("another program looks in %s", got)
	}

	// When nobody can tell whether this is the installed program, a person has to say which
	// folder they mean.
	installedData = func(func(string) string) (string, error) { return "", errors.New("cannot tell") }
	if got := folder("--data", named); got != named {
		t.Errorf("with --data it looks in %s", got)
	}
	var errs strings.Builder
	if dir, _, ok := (env{getenv: getenv, text: i18n.New("en"), stdout: io.Discard, stderr: &errs}).parse("approvals", nil, 0); ok || dir != "" || !strings.Contains(errs.String(), "cannot tell") {
		t.Errorf("it goes on in %q, and says %q", dir, errs.String())
	}
}

// Before a command does anything in a data folder, it makes sure that it works in that one
// (service.HoldData). "setup" takes --data also after its second word.
func TestEveryCommandHoldsItsFolder(t *testing.T) {
	old := holdData
	t.Cleanup(func() { holdData = old })
	one, two := filepath.Join(t.TempDir(), "one"), filepath.Join(t.TempDir(), "two")
	var asked []string
	holdData = func(dir string) error {
		asked = append(asked, dir)
		if dir == two {
			return errors.New("not this one")
		}
		return nil
	}
	getenv := func(name string) string { return map[string]string{"FIPNI_LANG": "en"}[name] }
	for _, c := range []struct {
		args string
		want []string
	}{
		{"approvals --data " + two, []string{two}},
		{"invite bot --data " + two, nil}, // no option goes after the name
		{"invite --data " + two + " bot", []string{two}},
		{"check --data " + two, []string{two}},
		{"setup --data " + two + " show", []string{two}},
		{"setup --data " + one + " questions --data " + two, []string{one, two}},
		{"setup --data " + one + " show --data " + two, []string{one, two}},
		{"setup --data " + one + " apply --backup-every 12h --data " + two, []string{one, two}},
	} {
		asked = nil
		var out, errs strings.Builder
		code := Run(t.Context(), strings.Fields(c.args), getenv, strings.NewReader(""), &out, &errs)
		if code == exitOK || !slices.Equal(asked, c.want) || c.want != nil && !strings.Contains(errs.String(), "not this one") {
			t.Errorf("fipni %s: exit %d, held %q, want %q: %s%s", c.args, code, asked, c.want, out.String(), errs.String())
		}
		if _, err := os.Lstat(two); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("fipni %s made something there: %v", c.args, err)
		}
	}
}

func TestShellWord(t *testing.T) {
	for text, want := range map[string]string{
		"/usr/local/bin/fipni": "/usr/local/bin/fipni", "/home/josé/x_1.2+3:4@5,6=7-8": "/home/josé/x_1.2+3:4@5,6=7-8",
		"": "''", "a b": "'a b'", "$HOME": "'$HOME'", "a;rm": "'a;rm'", "it's": `'it'\''s'`, "`id`": "'`id`'", "~x": "'~x'", "a\\b": `'a\b'`, "*": "'*'", "100%": "'100%'",
	} {
		if got := shellWord(text); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}
