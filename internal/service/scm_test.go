//go:build unix

package service

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pc plays a computer with Windows: its list of services, and its list of tasks for a
// person's own Fipni. What the entry for Fipni says is
// in the file m.s.File, so that the tests for every system can change it as on the others.
// Who may do what with a file is asked in Linux's way here (windows_test.go has the other).
type pc struct {
	*machine
	w       *scm
	when    uint32 // when the service is started
	is      uint32
	ended   uint32
	slow    int  // how many times it is still stopping when it is asked for
	never   bool // it does not stop at all
	deaf    int  // how many times it takes no wish to stop, as one that is starting
	watched int  // how many times it is still in the list after it was removed
	removed bool // it was, and somebody still looks at it
	resting bool // its program is to stay
}

func init() {
	machines["scm"] = func(t *testing.T, own bool) *machine { return newPC(t, own).machine }
}

func newPC(t *testing.T, own bool) *pc {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("the files here must belong to an ordinary user")
	}
	dir := t.TempDir()
	m := &pc{machine: &machine{t: t, dir: dir, at: []string{"127.0.0.1:8765"}, asked: func() {}}, is: isStopped, ended: neverRan}
	p := windowsOwn(filepath.Join(dir, "Program Files"), filepath.Join(dir, "ProgramData"))
	if !own {
		p = windowsMine(filepath.Join(dir, "Local"), filepath.Join(dir, "home"), somebody)
	}
	p.File = filepath.Join(dir, "list", p.File)
	for _, name := range []string{filepath.Dir(p.Top), filepath.Dir(filepath.Dir(p.Data))} {
		if err := os.MkdirAll(name, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	at := &base{p, computer{
		// Linux's part of an install asks for the user first, and has it made.
		account: func(string) (*user.User, error) {
			if m.user == nil {
				m.user = m.me()
				return nil, nil
			}
			return m.user, nil
		},
		free: func(string) error {
			if m.pid != 0 {
				return syscall.EADDRINUSE
			}
			return nil
		},
		listens: func(pid int) ([]string, error) {
			if pid != m.pid {
				t.Errorf("asked where process %d takes connections; Fipni is %d", pid, m.pid)
			}
			return m.at, nil
		},
		runs: m.runs,
		self: filepath.Join(dir, "download"), own: filepath.Join(dir, "own"), ownThere: fileThere,
		look: time.Millisecond, settle: 5 * time.Millisecond, limit: 5 * time.Second,
	}}
	if m.s = newSCM(at, m); !own {
		m.s = newTask(at, m, somebody, m.end)
	}
	m.w = m.s.system.(*scm)
	m.w.leave, m.w.retry = 2*time.Second, 2*time.Second
	m.elsewhere = func(folder string) string { return strings.Replace(m.s.text("en"), m.s.Data, folder, 1) }
	m.downloaded()
	return m
}

// somebody is the number of the person whose computer it is.
const somebody = "S-1-5-21-1-2-3-1001"

func installedPC(t *testing.T) *pc { return readyPC(t, true) }

func readyPC(t *testing.T, own bool) *pc {
	t.Helper()
	m := newPC(t, own)
	m.ready()
	return m
}

func (m *pc) find() (entry, error) {
	if m.removed {
		if m.watched--; m.watched < 0 {
			m.removed = false
			os.Remove(m.s.File)
		}
	}
	text, err := os.ReadFile(m.s.File)
	if err != nil {
		return entry{}, err
	}
	e := entryOf(string(text))
	e.starts = m.when
	return e, nil
}

func (m *pc) now() (moment, error) {
	m.looks++
	m.asked()
	if m.is == isStopping && !m.never {
		if m.slow--; m.slow < 0 {
			if m.resting {
				m.is, m.resting = isPaused, false
			} else {
				m.stopped(0)
			}
		}
	}
	// Fipni goes on running when its task is deleted, and once it has ended, nothing is left
	// of the two. A service stays in the list until it has stopped.
	if !m.there(m.s.File) && (m.s.Own || m.pid == 0) {
		return moment{}, fs.ErrNotExist
	}
	return moment{m.is, m.pid, m.ended}, nil
}

// end is how Windows ends a program at once.
func (m *pc) end(pid int) error {
	if err := m.called("end"); err != nil {
		return err
	}
	if pid != m.pid {
		m.t.Errorf("process %d was ended; Fipni is %d", pid, m.pid)
	}
	m.stopped(1)
	return nil
}

// stopped is a Fipni that ended, with this number.
func (m *pc) stopped(code uint32) { m.is, m.pid, m.ended = isStopped, 0, code }

func (m *pc) called(what string) error {
	m.calls = append(m.calls, what)
	if m.fail != "" && m.fail == what {
		return errors.New("it does not work")
	}
	return nil
}

func (m *pc) add(e entry) error {
	if err := m.called("add"); err != nil {
		return err
	}
	if m.there(m.s.File) {
		m.t.Error("a service that is there was added again")
	}
	m.when = e.starts
	if !m.s.Own { // as Windows gives it back
		var err error
		if e, err = taskEntry(taskText(e), func(user string) string { return user }); err != nil {
			return err
		}
	}
	m.write(m.s.File, e.String(), 0o644)
	return nil
}

func (m *pc) starts(when uint32) error {
	if !m.there(m.s.File) {
		return fs.ErrNotExist
	}
	name := map[uint32]string{withComputer: "with the computer", turnedOff: "turn off"}[when]
	if err := m.called(name); err != nil {
		return err
	}
	m.when = when
	return nil
}

func (m *pc) start() error {
	if err := m.called("start"); err != nil {
		return err
	}
	if m.when == turnedOff || m.is != isStopped {
		m.t.Errorf("Windows does not start this one: %d, %d", m.when, m.is)
	}
	m.machine.starts++
	m.is, m.pid, m.looks = isRunning, 100+100*m.machine.starts, 0
	m.program = m.read(m.s.Program)
	return nil
}

func (m *pc) stop() error {
	if err := m.called("stop"); err != nil {
		return err
	}
	if m.deaf > 0 {
		m.deaf--
		return errors.New("The service cannot accept control messages at this time.")
	}
	m.is = isStopping
	return nil
}

func (m *pc) rest() error {
	if err := m.called("rest"); err != nil {
		return err
	}
	if m.s.Own {
		m.t.Error("only a task's program can stay without Fipni in it")
	}
	m.resting = true
	m.is = isStopping
	return nil
}

func (m *pc) remove() error {
	if err := m.called("remove"); err != nil {
		return err
	}
	if m.pid != 0 {
		m.t.Error("a service was removed that still runs")
	}
	if m.watched > 0 {
		m.removed = true
		return nil
	}
	return os.Remove(m.s.File)
}

func (m *pc) since(pid int) time.Time { return time.Unix(int64(pid), 0) }

// change changes what the list says about the service, as a person does.
func (m *pc) change(old, new string) {
	m.t.Helper()
	text := m.read(m.s.File)
	if !strings.Contains(text, old) {
		m.t.Fatalf("no %q in\n%s", old, text)
	}
	m.write(m.s.File, strings.Replace(text, old, new, 1), 0o644)
}

func TestWindowsInstall(t *testing.T) {
	m := newPC(t, true)
	done, err := m.install("")
	if err != nil || !done.New || done.Same || !slices.Equal(done.Listens, m.at) {
		t.Fatalf("%+v, %v", done, err)
	}
	m.did("install", "add", "start")
	m.told("install", "service_user_made", "service_program_put", "service_file_put", "service_starting")
	if m.read(m.s.Program) != "program 1" || m.program != "program 1" || m.when != withComputer {
		t.Error("not the program, or not one that starts with the computer")
	}
	want := `Command="` + m.s.Program + `" serve` + "\nUser=NT SERVICE\\fipni\nRestart=10s\nEnvironment=FIPNI_DATA=" + m.s.Data + "\nEnvironment=FIPNI_LANG=en\n"
	if got := m.read(m.s.File); got != want {
		t.Errorf("the list says\n%s\nwant\n%s", got, want)
	}
	if m.there(m.s.Data) || m.there(m.s.unfinished()) {
		t.Error("something is in the folder that the administrator should not have left there")
	}

	m = newPC(t, true)
	if _, err := m.s.Install(t.Context(), "es", "", func(string, ...any) {}); err != nil || !strings.Contains(m.read(m.s.File), "\nEnvironment=FIPNI_LANG=es\n") {
		t.Errorf("in Spanish: %v\n%s", err, m.read(m.s.File))
	}
}

// The places on a real computer, and what a person types there.
func TestWindowsPlaces(t *testing.T) {
	p := windowsOwn("/programs", "/keeps")
	if p.Program != "/programs/Fipni/fipni.exe" || p.Top != "/programs/Fipni" || p.Home != "/keeps/Fipni" || p.Data != "/keeps/Fipni/data" || p.Log != "/keeps/Fipni/fipni.log" || p.File != "fipni" || !p.Own {
		t.Errorf("%+v", p)
	}
	for what, c := range map[string][2]string{
		"messages": {p.Messages, `Get-Content "/keeps/Fipni/fipni.log" -Tail 50 -Encoding UTF8`},
		"turn on":  {p.TurnOn, `.\fipni service install`},
		"delete":   {p.Delete, "  cd \\\n  Remove-Item -Recurse \"/programs/Fipni\"\n  Remove-Item -Recurse \"/keeps/Fipni\""},
		"firewall": {p.Firewall, `netsh advfirewall firewall add rule name="Fipni" dir=in action=allow program="/programs/Fipni/fipni.exe" protocol=TCP localport=`},
	} {
		if c[0] != c[1] {
			t.Errorf("%s: %q, want %q", what, c[0], c[1])
		}
	}
	// What is kept of an install goes into Fipni's folder, and not where the command is typed.
	s := newSCM(&base{Places: p}, nil)
	if s.unfinished() != "/keeps/Fipni/fipni.unfinished" || s.next(".old") != "/keeps/Fipni/fipni.old" {
		t.Errorf("%q, %q", s.unfinished(), s.next(".old"))
	}
}

func TestWindowsInstallAgain(t *testing.T) {
	newer := func(m *pc) { m.write(m.s.self, "program 2", 0o755) }
	for _, c := range []struct {
		what   string
		change func(*pc)
		same   bool
		calls  []string
		said   []string
	}{
		{"nothing is new", func(*pc) {}, true, nil, nil},
		{"a newer program", newer, false, []string{"stop", "start"}, []string{"service_program_put", "service_starting"}},
		{"the newer program is there, and the old one runs", func(m *pc) { newer(m); m.write(m.s.Program, "program 2", 0o755) }, false,
			[]string{"stop", "start"}, []string{"service_starting"}},
		// Windows may give the old name of a program that was set aside.
		{"the old program was set aside, and may still run", func(m *pc) { m.write(filepath.Join(m.s.Top, aside+"1"), "program 0", 0o755) }, false,
			[]string{"stop", "start"}, []string{"service_starting"}},
		{"it was stopped", func(m *pc) { m.stopped(0) }, false, []string{"start"}, []string{"service_starting"}},
		{"it starts only by hand", func(m *pc) { m.when = byItself }, false, []string{"with the computer", "stop", "start"}, []string{"service_starting"}},
		{"it was turned off", func(m *pc) { m.when = turnedOff; m.stopped(0) }, false, []string{"with the computer", "start"}, []string{"service_starting"}},
		{"a change of the person's", func(m *pc) { m.change("10s", "1m0s") }, true, nil, []string{"service_file_kept"}},
		{"a change of the person's, and a newer program", func(m *pc) { m.change("10s", "1m0s"); newer(m) }, false,
			[]string{"stop", "start"}, []string{"service_program_put", "service_file_kept", "service_starting"}},
	} {
		m := installedPC(t)
		c.change(m)
		file := m.read(m.s.File)
		done, err := m.install("")
		if err != nil || done.New || done.Same != c.same || !slices.Equal(done.Listens, m.at) {
			t.Errorf("%s: %+v, %v", c.what, done, err)
		}
		m.told(c.what, c.said...)
		m.did(c.what, c.calls...)
		if m.read(m.s.File) != file {
			t.Errorf("%s: what the list says was changed", c.what)
		}
		if m.program != m.read(m.s.self) || m.when != withComputer {
			t.Errorf("%s: not the newer program, or not one that starts with the computer", c.what)
		}
		if left := setAside(m.s.Program); len(left) != 0 {
			t.Errorf("%s: %q was left there", c.what, left)
		}
	}
}

// An install that is stopped halfway, at any step, goes on with the same command.
func TestWindowsInstallGoesOnAfterAFailure(t *testing.T) {
	for _, step := range []string{"add", "start"} {
		m := newPC(t, true)
		m.fail = step
		if _, err := m.install(""); err == nil || m.pid != 0 {
			t.Errorf("%s did not work, and nobody was told: %v", step, err)
		}
		m.fail = ""
		if done, err := m.install(""); err != nil || !done.New || done.Same || m.pid == 0 {
			t.Errorf("after %s: %+v, %v", step, done, err)
		}
		if done, err := m.install(""); err != nil || done.New || !done.Same {
			t.Errorf("after %s, a third time: %+v, %v", step, done, err)
		}
	}
}

func TestWindowsRestart(t *testing.T) {
	m := newPC(t, true)
	if _, err := m.s.Restart(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	m.did("not installed")

	m = installedPC(t)
	pid := m.pid
	if at, err := m.s.Restart(t.Context()); err != nil || !slices.Equal(at, m.at) || m.pid == pid {
		t.Errorf("%q, %v, process %d", at, err, m.pid)
	}
	m.did("restart", "stop", "start")

	// It finishes a request first, and is asked only once.
	m = installedPC(t)
	m.slow = 20
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Errorf("one that takes a while to stop: %v", err)
	}
	m.did("one that takes a while to stop", "stop", "start")

	// One that takes no wishes yet is asked again.
	m = installedPC(t)
	m.deaf = 2
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Errorf("one that takes no wishes yet: %v", err)
	}
	m.did("one that takes no wishes yet", "stop", "stop", "stop", "start")

	// One that does not stop is not started a second time.
	m = installedPC(t)
	m.never, m.w.leave = true, 20*time.Millisecond
	if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_still_running") {
		t.Errorf("it does not stop: %v", err)
	}
	m.did("it does not stop", "stop")
	m = installedPC(t)
	m.deaf, m.w.leave = 1<<30, 20*time.Millisecond
	if _, err := m.s.Restart(t.Context()); err == nil || !strings.Contains(err.Error(), "cannot accept") {
		t.Errorf("it never takes the wish: %v", err)
	}

	// One that is turned off is told apart before anything is done.
	m = installedPC(t)
	m.when = turnedOff
	if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_turned_off") || m.pid == 0 {
		t.Errorf("turned off: %v", err)
	}
	m.did("turned off")

	// What runs is not stopped for settings that Fipni would not start with.
	m = installedPC(t)
	m.write(filepath.Join(m.s.Data, "config.json"), `{"listenn":""}`, 0o600)
	if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_settings") {
		t.Errorf("a mistake in the settings: %v", err)
	}
	m.did("a mistake in the settings")
}

// Between the stop and the start there is no Fipni. Ctrl+C there does not leave it so, and
// before the stop it changes nothing.
func TestWindowsRestartIsNotLeftHalfway(t *testing.T) {
	m := installedPC(t)
	m.slow = 2 // it still stops when Ctrl+C comes, and is asked for once more
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m.asked = func() {
		if m.is == isStopping {
			cancel()
		}
	}
	_, _ = m.s.Restart(ctx)
	if m.did("Ctrl+C while it stops", "stop", "start"); m.pid == 0 {
		t.Error("Fipni does not run")
	}
	m = installedPC(t)
	ctx, cancel = context.WithCancel(t.Context())
	cancel()
	if err := m.w.start(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Ctrl+C before it: %v", err)
	}
	m.did("Ctrl+C before it")
}

// A Fipni that starts and stops again is no success, whatever Windows calls it.
func TestWindowsStartedIsNotRunning(t *testing.T) {
	for what, c := range map[string]struct {
		asked func(*pc)
		want  error
	}{
		"it stops at once":         {func(m *pc) { m.stopped(1) }, ErrStopped},
		"it stops a moment later":  {func(m *pc) { m.at = nil; m.stoppedAfter(3) }, ErrStopped},
		"it takes no connections":  {func(m *pc) { m.at = nil }, ErrSlow},
		"it is started once again": {func(m *pc) { m.at = nil; m.again(3) }, ErrStopped},
	} {
		m := newPC(t, true)
		m.s.limit = 300 * time.Millisecond
		m.asked = func() {
			if m.machine.starts > 0 {
				c.asked(m)
			}
		}
		if _, err := m.install(""); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", what, err, c.want)
		}
		if !m.there(m.s.unfinished()) {
			t.Errorf("%s: the next install would not know that this one is new", what)
		}
	}
	// Windows says "starting" until Fipni answers.
	m := newPC(t, true)
	m.asked = func() {
		if m.machine.starts > 0 {
			if m.is = isRunning; m.looks < 5 {
				m.is = isStarting
			}
		}
	}
	if _, err := m.install(""); err != nil {
		t.Errorf("one that is starting for a while: %v", err)
	}
}

func (m *pc) stoppedAfter(looks int) {
	if m.looks > looks {
		m.stopped(1)
	}
}

func (m *pc) again(looks int) {
	if m.looks > looks {
		m.pid = 999
	}
}

func TestWindowsUninstall(t *testing.T) {
	m := newPC(t, true)
	if _, err := m.s.Uninstall(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	m.did("not installed")

	m = installedPC(t)
	m.write(filepath.Join(m.s.Data, "x"), "x", 0o600)
	m.slow = 5
	if kept, err := m.s.Uninstall(t.Context()); err != nil || kept != "" {
		t.Errorf("%q, %v", kept, err)
	}
	// Turned off first, or Windows would start one that ended with an error again.
	m.did("uninstall", "turn off", "stop", "remove")
	if m.there(m.s.File) || !m.there(m.s.Program) || !m.there(filepath.Join(m.s.Data, "x")) {
		t.Error("the service is still there, or something else is not")
	}
	if _, err := m.install(""); err != nil {
		t.Errorf("installed again: %v", err)
	}

	m = installedPC(t)
	m.stopped(1)
	if _, err := m.s.Uninstall(t.Context()); err != nil {
		t.Errorf("one that was stopped: %v", err)
	}
	m.did("one that was stopped", "turn off", "remove")

	// What a person changed is written down.
	m = installedPC(t)
	m.change("10s", "1m0s")
	text := m.read(m.s.File)
	kept, err := m.s.Uninstall(t.Context())
	if err != nil || kept != filepath.Join(m.s.Home, "fipni.old") || m.read(kept) != text {
		t.Errorf("%q, %v", kept, err)
	}

	m = installedPC(t)
	m.never, m.w.leave = true, 20*time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second) // so that this test ends, whatever happens
	defer cancel()
	if _, err := m.s.Uninstall(ctx); !isErr(err, "err_service_still_running") || !m.there(m.s.File) {
		t.Errorf("it does not stop: %v", err)
	}

	// A window that looks at the service keeps it in the list for a while, or for longer.
	m = installedPC(t)
	m.watched = 5
	if _, err := m.s.Uninstall(t.Context()); err != nil || m.there(m.s.File) {
		t.Errorf("it leaves the list a moment later: %v", err)
	}
	m = installedPC(t)
	m.watched, m.w.retry = 1<<30, 20*time.Millisecond
	if _, err := m.s.Uninstall(t.Context()); !errors.Is(err, errLeaving) {
		t.Errorf("it does not leave the list: %v", err)
	}
}

func TestWindowsState(t *testing.T) {
	for _, c := range []struct {
		what   string
		change func(*pc)
		want   State
	}{
		{"it runs", func(*pc) {}, State{Installed: true, Is: Running, Since: time.Unix(200, 0), Starts: WithComputer, pid: 200}},
		{"it is starting", func(m *pc) { m.is = isStarting }, State{Installed: true, Is: Starting, Starts: WithComputer, pid: 200}},
		{"it is stopping", func(m *pc) { m.is, m.never = isStopping, true }, State{Installed: true, Is: Running, Since: time.Unix(200, 0), Starts: WithComputer, pid: 200}},
		{"it was stopped", func(m *pc) { m.stopped(0) }, State{Installed: true, Is: Stopped, Starts: WithComputer}},
		{"it never ran", func(m *pc) { m.stopped(neverRan) }, State{Installed: true, Is: Stopped, Starts: WithComputer}},
		{"it ended with an error", func(m *pc) { m.stopped(1) }, State{Installed: true, Is: Retrying, Starts: WithComputer}},
		{"it ended with an error, and is not started again", func(m *pc) { m.change("10s", never); m.stopped(1) }, State{Installed: true, Is: Failed, Starts: WithComputer}},
		{"it ended with an error, and was turned off", func(m *pc) { m.when = turnedOff; m.stopped(1) }, State{Installed: true, Is: Failed, Starts: Never}},
		{"it starts only by hand", func(m *pc) { m.when = byItself }, State{Installed: true, Is: Running, Since: time.Unix(200, 0), Starts: Never, pid: 200}},
		{"it is not in the list", func(m *pc) { os.Remove(m.s.File) }, State{Is: Stopped, Starts: Never, NoFile: true}},
	} {
		m := installedPC(t)
		m.machine.starts, m.pid = 1, 200
		c.change(m)
		if got, err := m.s.State(t.Context()); err != nil || got != c.want {
			t.Errorf("%s: %+v, %v, want %+v", c.what, got, err, c.want)
		}
		m.did(c.what)
	}
	m := installedPC(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.s.State(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Ctrl+C: %v", err)
	}
}

// What counts as a change of the person's, and which data folder the service has.
func TestWindowsEntry(t *testing.T) {
	m := newPC(t, true)
	text := m.s.text("en")
	in := func(old, new string) string {
		if !strings.Contains(text, old) {
			t.Fatalf("no %q in\n%s", old, text)
		}
		return strings.Replace(text, old, new, 1)
	}
	variable := "Environment=FIPNI_DATA=" + m.s.Data + "\n"
	for _, c := range []struct {
		what, text string
		changed    bool
		folder     string
	}{
		{"as it is written", text, false, m.s.Data},
		{"in Spanish", m.s.text("es"), false, m.s.Data},
		{"the user in capitals", in(`NT SERVICE\fipni`, `NT Service\FIPNI`), false, m.s.Data},
		{"the variables the other way round", in(variable, "") + variable, false, m.s.Data},
		{"another folder", in("DATA="+m.s.Data, "DATA=/wiki"), true, "/wiki"},
		{"a name that Windows takes for the same", in("FIPNI_DATA="+m.s.Data, "Fipni_Data=/wiki"), true, "/wiki"},
		{"a folder that is not named from the top", in("DATA="+m.s.Data, "DATA=wiki"), true, ""},
		{"no folder", in(variable, ""), true, m.s.Data},
		{"another user", in(`NT SERVICE\fipni`, "LocalSystem"), true, ""},
		{"another command", in("serve", "serve --data /wiki"), true, ""},
		{"a variable more", text + "Environment=TZ=UTC\n", true, m.s.Data},
		{"after another service", text + "After=Tailscale\n", true, m.s.Data},
		{"no start after an error", in("10s", never), true, m.s.Data},
		{"nothing", "", true, ""},
	} {
		if got := m.w.changed(c.text); got != c.changed {
			t.Errorf("%s: changed %v", c.what, got)
		}
		if got := m.w.folder(c.text); got != c.folder {
			t.Errorf("%s: the folder %q, want %q", c.what, got, c.folder)
		}
		if got := entryOf(c.text).String(); c.text != "" && !strings.Contains(c.what, "other way") && got != c.text && len(got) != len(c.text) {
			t.Errorf("%s: read and written again:\n%s\nwant\n%s", c.what, got, c.text)
		}
	}
	// A folder's name can hold what has a meaning in such a line.
	m.s.Data = `/a=b "c" d`
	if got := m.w.folder(m.s.text("en")); got != m.s.Data {
		t.Errorf("%q", got)
	}
}

func TestWindowsMessages(t *testing.T) {
	m := installedPC(t)
	if got := m.s.Messages(t.Context(), time.Time{}); got != nil {
		t.Errorf("no file yet: %q", got)
	}
	m.write(m.s.Log, "from the last time\n", 0o600)
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.write(m.s.Log, "from the last time\none\n\ntwo\n", 0o600)
	if got := m.s.Messages(t.Context(), time.Time{}); !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("since the start: %q", got)
	}
	// Fipni's own user may put a link there, and the administrator reads it.
	secret := filepath.Join(m.dir, "secret")
	m.write(secret, "secret\nsecret\nsecret\nsecret\n", 0o600)
	os.Remove(m.s.Log)
	if err := os.Symlink(secret, m.s.Log); err != nil {
		t.Fatal(err)
	}
	if got := m.s.Messages(t.Context(), time.Time{}); got != nil {
		t.Errorf("a link: %q", got)
	}
}

// A program that is still busy ending is not waited for long, and not forgotten.
func TestWindowsSweep(t *testing.T) {
	m := installedPC(t)
	old := filepath.Join(m.s.Top, aside+"1")
	if err := os.Mkdir(old, 0o755); err != nil { // one that cannot be removed: a folder with something in it
		t.Fatal(err)
	}
	m.write(filepath.Join(old, "x"), "", 0o644)
	m.w.retry = 20 * time.Millisecond
	if _, err := m.s.Restart(t.Context()); err != nil || !m.there(old) {
		t.Errorf("it cannot be removed: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if m.w.sweep(ctx); ctx.Err() != nil {
		t.Error("it cannot be removed, and is tried on and on")
	}
	other := filepath.Join(m.s.Top, "fipni.old")
	m.write(other, "", 0o644)
	os.Remove(filepath.Join(old, "x"))
	if _, err := m.s.Restart(t.Context()); err != nil || m.there(old) {
		t.Errorf("it can be removed: %v", err)
	}
	if !m.there(other) || !m.there(m.s.Program) {
		t.Error("something else was removed")
	}
	if _, err := os.Stat(m.s.File); errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
}

// ---- a person's own, which is a task

func TestTaskInstall(t *testing.T) {
	m := newPC(t, false)
	data := filepath.Join(m.dir, "my wiki")
	done, err := m.install(data)
	if err != nil || !done.New || done.Same || !slices.Equal(done.Listens, m.at) {
		t.Fatalf("%+v, %v", done, err)
	}
	m.did("install", "add", "start")
	m.told("install", "service_program_put", "service_file_put", "service_starting")
	if m.read(m.s.Program) != "program 1" || m.program != "program 1" || m.when != withComputer {
		t.Error("not the program, or not one that starts with the login")
	}
	if text := m.read(m.s.File); text != entryOf(m.s.text("en")).String() || !strings.HasPrefix(text, `Command="`+m.s.Program+`" as-task`+"\nUser="+somebody+"\nRestart=PT1M\nEnvironment=FIPNI_DATA="+data+"\nEnvironment=FIPNI_LANG=en\n") {
		t.Errorf("the list says\n%s", text)
	}
	if got := m.s.Where().Data; got != data {
		t.Errorf("the data folder: %q", got)
	}
	if left := filepath.Join(filepath.Dir(m.s.Log), filepath.Base(m.s.File)+".unfinished"); m.s.unfinished() != left || m.there(left) {
		t.Errorf("%q, or it is still there", m.s.unfinished())
	}
	if state, err := m.s.State(t.Context()); err != nil || !state.Installed || state.Is != Running || state.Starts != AtLogin {
		t.Errorf("%+v, %v", state, err)
	}

	// The same command once more, and a newer program.
	if done, err := m.install(""); err != nil || !done.Same {
		t.Errorf("once more: %+v, %v", done, err)
	}
	m.did("once more")
	m.write(m.s.self, "program 2", 0o755)
	if done, err := m.install(""); err != nil || done.New || done.Same || m.program != "program 2" {
		t.Errorf("a newer program: %+v, %v", done, err)
	}
	m.did("a newer program", "stop", "start")
	m.told("a newer program", "service_program_put", "service_starting")
	if got := m.s.Where().Data; got != data {
		t.Errorf("the data folder after an upgrade: %q", got)
	}
	if _, err := m.install(filepath.Join(m.dir, "another")); !isErr(err, "err_service_other_data") {
		t.Errorf("another data folder: %v", err)
	}
	m.did("another data folder")
}

// What must stop an install before anything is changed.
func TestTaskInstallRefuses(t *testing.T) {
	for _, c := range []struct {
		what, data string
		setUp      func(*pc)
		want       string
	}{
		{"the service under its own user is there", "", func(m *pc) { m.write(m.s.own, "", 0o644) }, "err_service_own_there"},
		// Windows would put something else in the place of these two.
		{"a folder with a variable in its name", "/wiki %TEMP%", func(*pc) {}, "err_service_folder_name"},
		{"a folder with another one", "/wiki $(Arg0)", func(*pc) {}, "err_service_folder_name"},
		{"a folder with a line break", "/wi\nki", func(*pc) {}, "err_service_folder_name"},
		{"the address is in use", "", func(m *pc) { m.s.free = func(string) error { return syscall.EADDRINUSE } }, "err_service_address"},
		{"others can change the program's folder", "", func(m *pc) { os.MkdirAll(m.s.Top, 0o755); os.Chmod(m.s.Top, 0o777) }, "err_service_top_open"},
		{"a link in its place", "", func(m *pc) {
			os.MkdirAll(filepath.Dir(m.s.Top), 0o755)
			os.Symlink(m.dir, m.s.Top)
		}, "err_service_top_open"},
		{"a mistake in the settings", "", func(m *pc) { m.write(filepath.Join(m.s.Data, "config.json"), `{"listenn":""}`, 0o600) }, "err_service_settings"},
	} {
		m := newPC(t, false)
		c.setUp(m)
		before := m.files()
		if _, err := m.install(c.data); !isErr(err, c.want) {
			t.Errorf("%s: %v, want %s", c.what, err, c.want)
		}
		m.did(c.what)
		if after := m.files(); !slices.Equal(before, after) {
			t.Errorf("%s: files changed from\n  %q to\n  %q", c.what, before, after)
		}
	}
}

// A task that starts something else is nobody's Fipni. It is not started or upgraded, and
// can only be removed.
func TestTaskOfSomebodyElse(t *testing.T) {
	for what, change := range map[string][2]string{
		"another program": {"fipni.exe", "other.exe"},
		"another word":    {"as-task", "as-task --data /other"},
		"another user":    {somebody, "S-1-5-18"},
	} {
		m := readyPC(t, false)
		m.write(m.s.self, "program 2", 0o755)
		m.change(change[0], change[1])
		for name, do := range map[string]func() error{
			"install": func() error { _, err := m.install(""); return err },
			"restart": func() error { _, err := m.s.Restart(t.Context()); return err },
		} {
			if err := do(); !isErr(err, "err_service_task_other") || m.program != "program 1" || m.read(m.s.Program) != "program 1" {
				t.Errorf("%s, %s: %v", what, name, err)
			}
			m.did(what + ", " + name)
		}
		if got := m.s.Where().Data; got != "" {
			t.Errorf("%s: its data folder is said to be %q", what, got)
		}
		text := m.read(m.s.File)
		kept, err := m.s.Uninstall(t.Context())
		if err != nil || kept != filepath.Join(filepath.Dir(m.s.Log), filepath.Base(m.s.File)+".old") || m.read(kept) != text || m.there(m.s.File) {
			t.Errorf("%s, uninstall: %q, %v", what, kept, err)
		}
	}
}

// Nobody else ends a person's own Fipni that does not stop, as systemd and launchd do.
func TestTaskThatDoesNotStop(t *testing.T) {
	// Fipni itself gives a request that runs a minute to finish, and systemd gives Fipni 75 seconds.
	if leave := ownTask(t).system.(*scm).leave; leave < 75*time.Second {
		t.Errorf("one that lets a request finish is ended after %v", leave)
	}
	for word, want := range map[string][]string{
		"restart":   {"stop", "end", "start"},
		"uninstall": {"turn off", "stop", "end", "remove"},
	} {
		do := func(m *pc) error {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if word == "restart" {
				_, err := m.s.Restart(ctx)
				return err
			}
			_, err := m.s.Uninstall(ctx)
			return err
		}
		m := readyPC(t, false)
		pid := m.pid
		m.never, m.w.leave = true, 20*time.Millisecond
		if err := do(m); err != nil || m.pid == pid {
			t.Errorf("%s: %v, process %d", word, err, m.pid)
		}
		m.did(word, want...)

		// One that stops in time is never ended.
		m = readyPC(t, false)
		m.slow = 20
		if err := do(m); err != nil || slices.Contains(m.calls, "end") {
			t.Errorf("%s, and it takes a while: %v, %q", word, err, m.calls)
		}

		// And one that cannot be ended is told of, and left as it is.
		m = readyPC(t, false)
		m.never, m.w.leave, m.fail = true, 20*time.Millisecond, "end"
		if err := do(m); err == nil || !strings.Contains(err.Error(), "does not work") || m.pid == 0 || !m.there(m.s.File) || slices.Contains(m.calls, "start") {
			t.Errorf("%s, and it cannot be ended: %v, %q", word, err, m.calls)
		}

		// Ended, and still there: said after a while, and not waited for without end.
		m = readyPC(t, false)
		m.never, m.w.leave, m.w.retry = true, 300*time.Millisecond, time.Millisecond // a restart takes twice the first at most
		m.w.kind.end = func(int) error { return nil }
		if err := do(m); !isErr(err, "err_service_still_running") || !m.there(m.s.File) {
			t.Errorf("%s, and it is still there: %v", word, err)
		}
	}
}

// A task can be deleted in Windows' own window, and Fipni runs on. It is still found.
func TestTaskDeletedWhileItRuns(t *testing.T) {
	gone := func() *pc {
		m := readyPC(t, false)
		os.Remove(m.s.File)
		return m
	}
	m := gone()
	if state, err := m.s.State(t.Context()); err != nil || !state.Installed || !state.NoFile || state.Is != Running || state.Starts != Never {
		t.Errorf("%+v, %v", state, err)
	}
	if _, err := m.s.Restart(t.Context()); !errors.Is(err, ErrNotInstalled) || m.pid == 0 {
		t.Errorf("restart: %v", err)
	}
	if kept, err := m.s.Uninstall(t.Context()); err != nil || kept != "" || m.pid != 0 {
		t.Errorf("uninstall: %q, %v, process %d", kept, err, m.pid)
	}
	if state, err := m.s.State(t.Context()); err != nil || state.Installed {
		t.Errorf("after that: %+v, %v", state, err)
	}
	m = gone()
	if done, err := m.install(""); err != nil || !m.there(m.s.File) || m.pid == 0 {
		t.Errorf("install: %+v, %v", done, err)
	}
	m.did("install", "add", "stop", "start")
}

// A task would start Fipni again within a minute. So its program stays, and does nothing.
func TestTaskStop(t *testing.T) {
	m := readyPC(t, false)
	pid := m.pid
	m.slow = 3
	if err := m.s.Stop(t.Context()); err != nil || m.pid != pid || m.is != isPaused {
		t.Fatalf("%v, process %d, %d", err, m.pid, m.is)
	}
	if state, err := m.s.State(t.Context()); err != nil || state.Is != Stopped || state.Starts != AtLogin || !state.Since.IsZero() || m.s.Listens(state) != nil {
		t.Errorf("%+v, %v", state, err)
	}
	m.did("stop", "rest")
	m.calls = nil
	if err := m.s.Stop(t.Context()); err != nil {
		t.Errorf("once more: %v", err)
	}
	m.did("once more")

	// Whatever comes next ends that program first.
	for word, want := range map[string][]string{"restart": {"stop", "start"}, "uninstall": {"turn off", "stop", "remove"}} {
		m := readyPC(t, false)
		pid := m.pid
		if err := m.s.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		m.calls = nil
		var err error
		if word == "restart" {
			_, err = m.s.Restart(t.Context())
		} else {
			_, err = m.s.Uninstall(t.Context())
		}
		if err != nil || m.pid == pid || (m.pid != 0) != (word == "restart") {
			t.Errorf("%s: %v, process %d", word, err, m.pid)
		}
		m.did(word, want...)
	}

	// Without what starts it again, there is nothing to wait for.
	for what, change := range map[string]func(*pc){
		"no minute":         func(m *pc) { m.change("PT1M", never) },
		"it is turned off":  func(m *pc) { m.when = turnedOff },
		"nothing starts it": func(m *pc) { m.when = byItself },
	} {
		m := readyPC(t, false)
		change(m)
		if err := m.s.Stop(t.Context()); err != nil || m.pid != 0 {
			t.Errorf("%s: %v, process %d", what, err, m.pid)
		}
		m.did(what, "stop")
		m.calls = nil
		if err := m.s.Stop(t.Context()); err != nil {
			t.Errorf("%s, once more: %v", what, err)
		}
		m.did(what + ", once more")
	}

	// Its task was deleted: nothing starts it again either.
	m = readyPC(t, false)
	os.Remove(m.s.File)
	if err := m.s.Stop(t.Context()); err != nil || m.pid != 0 {
		t.Errorf("deleted: %v, process %d", err, m.pid)
	}

	// One that does not stop is told of, not waited for without end, and not ended: Windows
	// would start the next one.
	m = readyPC(t, false)
	m.never, m.w.leave = true, 20*time.Millisecond
	if err := m.s.Stop(t.Context()); !isErr(err, "err_service_still_running") || m.pid == 0 || slices.Contains(m.calls, "end") {
		t.Errorf("it does not stop: %v, %q", err, m.calls)
	}
	m = readyPC(t, false)
	m.fail, m.w.leave = "rest", 20*time.Millisecond
	if err := m.s.Stop(t.Context()); err == nil || !strings.Contains(err.Error(), "does not work") {
		t.Errorf("it cannot be asked: %v", err)
	}
	m = readyPC(t, false)
	m.never = true
	ctx, cancel := context.WithCancel(t.Context())
	m.asked = func() {
		if len(m.calls) > 0 {
			cancel()
		}
	}
	if err := m.s.Stop(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Ctrl+C: %v", err)
	}
}

// A service that was asked to stop stays stopped. One that ended with an error does not, and
// nor does a task that ended in any way: "off" would be a lie.
func TestWindowsStop(t *testing.T) {
	m := installedPC(t)
	if err := m.s.Stop(t.Context()); err != nil || m.pid != 0 || m.when != withComputer {
		t.Errorf("%v, process %d, starts %d", err, m.pid, m.when)
	}
	m.did("stop", "stop")
	m.calls = nil
	if state, err := m.s.State(t.Context()); err != nil || state.Is != Stopped || state.Starts != WithComputer {
		t.Errorf("%+v, %v", state, err)
	}
	if err := m.s.Stop(t.Context()); err != nil {
		t.Errorf("once more: %v", err)
	}
	m.did("once more")
	if err := newPC(t, true).s.Stop(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	for what, c := range map[string]struct {
		own  bool
		code uint32
		err  bool
	}{
		"a service after an error":    {true, 1, true},
		"a service that never ran":    {true, neverRan, false},
		"a task after an error":       {false, 1, true},
		"a task that ended by itself": {false, 0, true},
		"a task that never ran":       {false, neverRan, true},
	} {
		m := readyPC(t, c.own)
		m.stopped(c.code)
		err := m.s.Stop(t.Context())
		if c.err != isErr(err, "err_service_comes_back") || !c.err && err != nil {
			t.Errorf("%s: %v", what, err)
		}
		m.did(what)
	}
	m = installedPC(t)
	m.change("Restart="+again, "Restart="+never)
	m.stopped(1)
	if err := m.s.Stop(t.Context()); err == nil || isErr(err, "err_service_comes_back") {
		t.Errorf("it had failed, and stays so: %v", err)
	}
}

func TestTaskState(t *testing.T) {
	for what, c := range map[string]struct {
		change func(*pc)
		is     string
		starts string
	}{
		"it runs":                      {func(*pc) {}, Running, AtLogin},
		"it is turned off":             {func(m *pc) { m.when = turnedOff }, Running, Never},
		"nothing starts it":            {func(m *pc) { m.when = byItself }, Running, Never},
		"it ended with an error":       {func(m *pc) { m.stopped(1) }, Retrying, AtLogin},
		"and nothing starts it again":  {func(m *pc) { m.change("PT1M", never); m.stopped(1) }, Failed, AtLogin},
		"it was not started yet":       {func(m *pc) { m.stopped(neverRan) }, Stopped, AtLogin},
		"Windows is about to start it": {func(m *pc) { m.is, m.pid = isStarting, 0 }, Starting, AtLogin},
	} {
		m := readyPC(t, false)
		c.change(m)
		if state, err := m.s.State(t.Context()); err != nil || !state.Installed || state.NoFile || state.Is != c.is || state.Starts != c.starts {
			t.Errorf("%s: %+v, %v", what, state, err)
		}
	}
}
