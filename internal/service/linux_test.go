//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// linux plays a computer with systemd.
type linux struct {
	*machine
	known   bool // systemd has read the service file
	older   bool // systemd turns off nothing that has no file
	enabled bool
	linger  string
}

func init() {
	machines["systemd"] = func(t *testing.T, own bool) *machine { return newMachine(t, own).machine }
}

func newMachine(t *testing.T, own bool) *linux {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("the files here must belong to an ordinary user")
	}
	dir := t.TempDir()
	m := &linux{machine: &machine{t: t, dir: dir, session: true, at: []string{"127.0.0.1:8765"}, asked: func() {}}, linger: "no"}
	p := Places{Own: own, Program: filepath.Join(dir, "bin", "fipni"), File: filepath.Join(dir, "units", unit), Data: filepath.Join(dir, "home", ".fipni")}
	if own {
		p.Home = filepath.Join(dir, "home")
	}
	at := &base{p, computer{
		run:     m.run,
		account: func(string) (*user.User, error) { return m.user, nil },
		free: func(string) error {
			if m.pid != 0 {
				return syscall.EADDRINUSE // by Fipni itself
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
		self: filepath.Join(dir, "download"), own: filepath.Join(dir, "own.service"), ownThere: fileThere,
		look: time.Millisecond, settle: 5 * time.Millisecond, limit: 5 * time.Second,
	}}
	m.s = &installer{at, &systemd{at, dir}}
	m.elsewhere = func(folder string) string {
		return strings.Replace(ownText, "[Install]", `Environment="FIPNI_DATA=`+folder+"\"\n[Install]", 1)
	}
	m.downloaded()
	return m
}

func (m *linux) run(_ context.Context, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	if m.s.Own == strings.Contains(line, "systemctl --user") && name == "systemctl" {
		m.t.Errorf("the wrong systemd was asked: %s", line)
	}
	line = strings.Replace(line, " --user ", " ", 1)
	if !m.s.Own && !m.session {
		return "", errors.New("no session")
	}
	if strings.HasPrefix(line, "systemctl show ") {
		m.looks++
		m.asked()
		return m.show(), nil
	}
	m.calls = append(m.calls, line)
	if m.fail != "" && strings.HasPrefix(line, m.fail) {
		return "", errors.New("it does not work")
	}
	switch line {
	case "systemctl daemon-reload":
		m.known = m.there(m.s.File)
	case "systemctl reset-failed fipni.service":
		m.starts = 0
	case "systemctl enable fipni.service": // it reads the files again too
		m.known, m.enabled = true, true
	case "systemctl disable --now fipni.service":
		if _, err := os.Stat(m.s.File); err != nil && m.older {
			return "", errors.New("Failed to disable unit: Unit file fipni.service does not exist.")
		}
		if info, err := os.Lstat(m.s.File); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			os.Remove(m.s.File)
		}
		m.enabled, m.pid, m.sub = false, 0, ""
	case "systemctl stop fipni.service":
		m.pid, m.sub = 0, ""
	case "systemctl restart fipni.service":
		// It stops first. Then the real one refuses a sixth start within ten seconds.
		if m.starts++; m.starts > 5 {
			m.pid, m.sub = 0, "failed"
			return "", errors.New("start request repeated too quickly")
		}
		m.pid += 100
		m.program = m.read(m.s.Program)
		m.sub, m.looks = "", 0
	case "useradd --system --user-group --home-dir=" + m.s.Home + " --create-home --shell=/usr/sbin/nologin fipni":
		m.user = m.me()
		if err := os.Mkdir(m.s.Home, 0o755); err != nil {
			m.t.Error(err)
		}
	default:
		if strings.HasPrefix(line, "loginctl show-user "+strconv.Itoa(os.Getuid())+" ") {
			m.calls = m.calls[:len(m.calls)-1] // a question too
			return "Linger=" + m.linger, nil
		}
		m.t.Errorf("unexpected command: %s", line)
	}
	return "", nil
}

func (m *linux) show() string {
	load, active, sub, enabled := "loaded", "inactive", "dead", "disabled"
	if m.enabled {
		enabled = "enabled"
	}
	if !m.known { // a file that is there is not enough
		load, enabled = "not-found", ""
	}
	since := ""
	pid := m.pid
	switch {
	case m.sub == "failed":
		active, sub, pid = "failed", "failed", 0
	case m.sub != "":
		active, sub, pid = "activating", m.sub, 0
	case pid != 0:
		active, sub, since = "active", "running", "Tue 2026-12-22 16:18:11 EST"
	}
	return fmt.Sprintf("LoadState=%s\nActiveState=%s\nSubState=%s\nUnitFileState=%s\nMainPID=%d\nActiveEnterTimestamp=%s\n", load, active, sub, enabled, pid, since)
}

// installed is a machine where Fipni was just installed.
func installed(t *testing.T, own bool) *linux {
	t.Helper()
	m := newMachine(t, own)
	m.ready()
	return m
}

const useradd = "useradd --system --user-group --home-dir=%s --create-home --shell=/usr/sbin/nologin fipni"

func TestInstallUnderItsOwnUser(t *testing.T) {
	m := newMachine(t, true)
	done, err := m.install("")
	if err != nil || !done.New || done.Same || !slices.Equal(done.Listens, m.at) {
		t.Fatalf("%+v, %v", done, err)
	}
	m.did("install", fmt.Sprintf(useradd, m.s.Home), "systemctl daemon-reload", "systemctl enable fipni.service", "systemctl reset-failed fipni.service", "systemctl restart fipni.service")
	m.told("install", "service_user_made", "service_program_put", "service_file_put", "service_starting")
	for name, want := range map[string]fs.FileMode{m.s.Program: 0o755, m.s.File: 0o644, m.s.Home: fs.ModeDir | 0o700} {
		if info, err := os.Stat(name); err != nil || info.Mode() != want {
			t.Errorf("%s: %v, %v, want %v", name, info.Mode(), err, want)
		}
	}
	if m.read(m.s.Program) != "program 1" || m.read(m.s.File) != ownText {
		t.Error("the program or the service file is not what it should be")
	}
	if m.there(m.s.Data) {
		t.Error("the administrator made something in the data folder: it would not belong to Fipni")
	}

	// The user is still there, and its folder was deleted.
	m = newMachine(t, true)
	m.user = m.me()
	if _, err := m.install(""); err != nil {
		t.Fatal(err)
	}
	m.did("with the user there", "systemctl daemon-reload", "systemctl enable fipni.service", "systemctl reset-failed fipni.service", "systemctl restart fipni.service")
	if info, err := os.Stat(m.s.Home); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("its folder: %v, %v", info, err)
	}

	m = newMachine(t, true)
	if _, err := m.s.Install(t.Context(), "es", "", func(string, ...any) {}); err != nil || !strings.Contains(m.read(m.s.File), "\nEnvironment=FIPNI_LANG=es\n") {
		t.Errorf("in Spanish: %v\n%s", err, m.read(m.s.File))
	}
}

// Whatever stands in the way is found before anything is changed.
func TestInstallRefusesFirst(t *testing.T) {
	settings := func(text string) func(*linux) {
		return func(m *linux) { m.user = m.me(); m.write(filepath.Join(m.s.Data, "config.json"), text, 0o600) }
	}
	inUse := func(m *linux) {
		m.s.free = func(address string) error {
			if address != "127.0.0.1:8765" && address != "127.0.0.1:9999" {
				t.Errorf("asked for %s", address)
			}
			return syscall.EADDRINUSE
		}
	}
	taken := func(address string) func(*linux) {
		return func(m *linux) {
			settings(`{"listen":"127.0.0.1:9999","network_listen":"192.168.1.20:8766"}`)(m)
			os.Chmod(m.s.Home, 0o700)
			m.s.free = func(asked string) error {
				if asked == address {
					return syscall.EADDRINUSE
				}
				return nil
			}
		}
	}
	for _, c := range []struct {
		what  string
		own   bool
		data  string
		setUp func(*linux)
		want  string
	}{
		{"no systemd", true, "", func(m *linux) { m.s.system.(*systemd).booted = "/nothing/here" }, "err_service_no_systemd"},
		{"no systemd, just me", false, "", func(m *linux) { m.s.system.(*systemd).booted = "/nothing/here" }, "err_service_no_systemd"},
		{"a person called fipni", true, "", func(m *linux) { m.user = m.me(); m.user.HomeDir = "/home/fipni" }, "err_service_user_taken"},
		{"the administrator called fipni", true, "", func(m *linux) { m.user = m.me(); m.user.Uid = "0" }, "err_service_user_taken"},
		{"a folder and no user", true, "", func(m *linux) { os.Mkdir(m.s.Home, 0o700) }, "err_service_folder_taken"},
		{"a folder of another user", true, "", func(m *linux) { os.Mkdir(m.s.Home, 0o700); m.user = m.me(); m.user.Uid = "4242" }, "err_service_folder_taken"},
		{"a file in the folder's place", true, "", func(m *linux) { m.write(m.s.Home, "", 0o600); m.user = m.me() }, "err_service_folder_taken"},
		{"the address is in use", true, "", inUse, "err_service_address"},
		{"the address in the settings is in use", true, "", func(m *linux) { settings(`{"listen":"127.0.0.1:9999"}`)(m); os.Chmod(m.s.Home, 0o700); inUse(m) }, "err_service_address"},
		{"the first of two addresses is in use", true, "", taken("127.0.0.1:9999"), "err_service_address"},
		{"the address for other computers is in use", true, "", taken("192.168.1.20:8766"), "err_service_address"},
		{"backups inside the data folder", true, "", func(m *linux) {
			settings(`{"backup_dir":"` + filepath.Join(m.s.Data, "backups") + `"}`)(m)
		}, "err_service_settings"},
		{"settings Fipni would not take", true, "", settings(`{"listenn":""}`), "err_service_settings"},
		{"a folder in the program's place", true, "", func(m *linux) { os.MkdirAll(m.s.Program, 0o755) }, "err_pair"},
		{"the address is in use, just me", false, "", inUse, "err_service_address"},
		{"one under its own user is there", false, "", func(m *linux) { m.write(m.s.own, "", 0o644) }, "err_service_own_there"},
		{"no session", false, "", func(m *linux) { m.session = false }, "err_service_no_session"},
		{"a line break in the folder's name", false, "/a\nExecStart=/bin/sh", func(*linux) {}, "err_service_folder_name"},
		{"a folder's name that is not text", false, "/a\xff", func(*linux) {}, "err_service_folder_name"},
		{"a line break in the usual folder", false, "", func(m *linux) { m.s.Data = "/home/a\nb/.fipni" }, "err_service_folder_name"},
		{"a line break in the program's place", false, "/fine", func(m *linux) { m.s.Program = "/home/a\nb/.local/bin/fipni" }, "err_service_folder_name"},
	} {
		m := newMachine(t, c.own)
		c.setUp(m)
		before := m.files()
		if _, err := m.install(c.data); !isErr(err, c.want) {
			t.Errorf("%s: %v, want %s", c.what, err, c.want)
		}
		m.did(c.what)
		m.told(c.what)
		if after := m.files(); !slices.Equal(before, after) {
			t.Errorf("%s: files changed from\n  %q to\n  %q", c.what, before, after)
		}
	}
}

func TestInstallAgain(t *testing.T) {
	start := []string{"systemctl daemon-reload", "systemctl enable fipni.service", "systemctl reset-failed fipni.service", "systemctl restart fipni.service"}
	for _, c := range []struct {
		what   string
		change func(*linux)
		same   bool
		said   []string
	}{
		{"nothing is new", func(*linux) {}, true, nil},
		{"a newer program", func(m *linux) { m.write(m.s.self, "program 2", 0o755) }, false, []string{"service_program_put", "service_starting"}},
		{"it was stopped", func(m *linux) { m.pid = 0 }, false, []string{"service_starting"}},
		{"it no longer starts by itself", func(m *linux) { m.enabled = false }, false, []string{"service_starting"}},
		{"its folder was opened to others", func(m *linux) { os.Chmod(m.s.Home, 0o755) }, false, []string{"service_starting"}},
		{"its folder was opened to a group", func(m *linux) { os.Chmod(m.s.Home, 0o750) }, false, []string{"service_starting"}},
		{"its folder was opened a little", func(m *linux) { os.Chmod(m.s.Home, 0o701) }, false, []string{"service_starting"}},
		{"others may change the program", func(m *linux) { os.Chmod(m.s.Program, 0o775) }, false, []string{"service_program_put", "service_starting"}},
		{"nobody may start the program", func(m *linux) { os.Chmod(m.s.Program, 0o644) }, false, []string{"service_program_put", "service_starting"}},
		{"a link to the same program in its place", func(m *linux) { os.Remove(m.s.Program); os.Symlink(m.s.self, m.s.Program) }, false, []string{"service_program_put", "service_starting"}},
		{"the service file was deleted", func(m *linux) { os.Remove(m.s.File) }, false, []string{"service_file_put", "service_starting"}},
	} {
		m := installed(t, true)
		c.change(m)
		before := m.files()
		done, err := m.install("")
		if err != nil || done.Same != c.same || !slices.Equal(done.Listens, m.at) {
			t.Errorf("%s: %+v, %v", c.what, done, err)
		}
		m.told(c.what, c.said...)
		if c.same {
			m.did(c.what)
			if after := m.files(); !slices.Equal(before, after) {
				t.Errorf("%s: files changed from\n  %q to\n  %q", c.what, before, after)
			}
			continue
		}
		m.did(c.what, start...)
		info, err := os.Lstat(m.s.Program)
		if err != nil || info.Mode() != 0o755 || m.read(m.s.Program) != m.read(m.s.self) {
			t.Errorf("%s: the program: %v, %v", c.what, info, err)
		}
		if info, err := os.Stat(m.s.Home); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: its folder: %v, %v", c.what, info, err)
		}
	}
}

// A service file that is there stays as it is, whatever is in it.
func TestInstallKeepsTheServiceFile(t *testing.T) {
	changed := strings.Replace(ownText, "ReadWritePaths=/var/lib/fipni", "ReadWritePaths=/var/lib/fipni -/media/usb", 1)
	for _, c := range []struct {
		what, file string
		newer      bool
		said       []string
	}{
		{"lines of the person's", changed, false, []string{"service_file_kept"}},
		{"lines of the person's, and a newer program", changed, true, []string{"service_program_put", "service_file_kept", "service_starting"}},
		{"only another language", ownUnit("es"), false, nil},
	} {
		m := installed(t, true)
		m.write(m.s.File, c.file, 0o644)
		if c.newer {
			m.write(m.s.self, "program 2", 0o755)
		}
		if done, err := m.install(""); err != nil || done.New {
			t.Errorf("%s: %+v, %v", c.what, done, err)
		}
		m.told(c.what, c.said...)
		if m.read(m.s.File) != c.file {
			t.Errorf("%s: the file was changed:\n%s", c.what, m.read(m.s.File))
		}
	}
}

// systemd calls a service running once its program was started. What counts here
// is that Fipni takes connections, and goes on doing so.
func TestStartedIsNotRunning(t *testing.T) {
	never := func(m *linux) { m.at = nil }
	for _, c := range []struct {
		what  string
		setUp func(*linux)
		want  error
		looks int // how often it must look, at least
	}{
		{"it stops at once", func(m *linux) { m.asked = func() { m.sub = "auto-restart" } }, ErrStopped, 1},
		{"it failed for good", func(m *linux) { m.asked = func() { m.sub = "failed" } }, ErrStopped, 1},
		{"it stops after it opened its first address", func(m *linux) {
			m.asked = func() {
				if m.looks > 2 {
					m.sub = "auto-restart"
				}
			}
		}, ErrStopped, 3},
		{"it was started again in between", func(m *linux) {
			m.at = nil
			m.asked = func() {
				if m.looks == 3 {
					m.pid++
				}
			}
		}, ErrStopped, 3},
		{"it never takes connections", func(m *linux) { never(m); m.s.limit = 30 * time.Millisecond }, ErrSlow, 2},
		{"it cannot be looked at", func(m *linux) {
			m.s.listens = func(int) ([]string, error) { return nil, fs.ErrPermission }
			m.s.limit = 30 * time.Millisecond
		}, ErrSlow, 2},
		{"it takes a while", func(m *linux) {
			at := m.at
			never(m)
			m.asked = func() {
				if m.looks > 5 {
					m.at = at
				}
			}
		}, nil, 6},
		{"something else has to run first", func(m *linux) {
			m.asked = func() {
				m.sub = ""
				if m.looks < 4 {
					m.sub = "start-pre"
				}
			}
		}, nil, 4},
	} {
		m := installed(t, true)
		m.s.settle = 20 * time.Millisecond
		m.looks = 0
		c.setUp(m)
		at, err := m.s.up(t.Context())
		if !errors.Is(err, c.want) || err == nil && !slices.Equal(at, []string{"127.0.0.1:8765"}) {
			t.Errorf("%s: %q, %v, want %v", c.what, at, err, c.want)
		}
		if m.looks < c.looks {
			t.Errorf("%s: only looked %d times, want %d: the case shows nothing", c.what, m.looks, c.looks)
		}
	}
	m := installed(t, true)
	never(m)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.s.up(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Ctrl+C while waiting: %v", err)
	}
	// An address seen once is not enough.
	m = installed(t, true)
	m.s.settle = 50 * time.Millisecond
	start := time.Now()
	if _, err := m.s.up(t.Context()); err != nil || time.Since(start) < m.s.settle {
		t.Errorf("it counts as running after %v: %v", time.Since(start), err)
	}
}

// An install that is stopped halfway names what failed, and the same command
// goes on from there. It still knows that this Fipni is new, until it has run.
func TestInstallGoesOnAfterAFailure(t *testing.T) {
	fails := func(step string) func(*linux) { return func(m *linux) { m.fail = step } }
	stops := func(m *linux) { m.asked = func() { m.sub = "auto-restart" } }
	for _, c := range []struct {
		what  string
		wrong func(*linux)
	}{
		{"useradd", fails("useradd")},
		{"systemctl daemon-reload", fails("systemctl daemon-reload")},
		{"systemctl enable", fails("systemctl enable")},
		{"systemctl restart", fails("systemctl restart")},
		{"a start that stops again", stops},
		{"a start without an answer", func(m *linux) {
			m.s.listens = func(int) ([]string, error) { return nil, nil }
			m.s.limit = 20 * time.Millisecond
		}},
	} {
		m := newMachine(t, true)
		listens := m.s.listens
		mend := func() {
			m.fail, m.asked, m.s.listens, m.s.limit = "", func() {}, listens, 5*time.Second
		}
		c.wrong(m)
		if _, err := m.install(""); err == nil {
			t.Errorf("%s did not work, and nobody was told", c.what)
		}
		if m.fail != "" && m.pid != 0 {
			t.Errorf("%s did not work, and it went on", c.what)
		}
		if m.fail == "" {
			m.pid = 0 // it has given up
		}
		mend()
		if done, err := m.install(""); err != nil || !done.New || done.Same || m.pid == 0 || !m.enabled || m.read(m.s.File) != ownText {
			t.Errorf("after %s: %+v, %v", c.what, done, err)
		}
		if done, err := m.install(""); err != nil || done.New || !done.Same {
			t.Errorf("after %s, a third time: %+v, %v", c.what, done, err)
		}
		m.write(m.s.self, "program 2", 0o755)
		m.pid = 0
		if done, err := m.install(""); err != nil || done.New {
			t.Errorf("after %s, a newer program for one that was stopped: %+v, %v", c.what, done, err)
		}
	}

	failed := func() *linux {
		m := newMachine(t, true)
		stops(m)
		if _, err := m.install(""); !errors.Is(err, ErrStopped) {
			t.Fatal(err)
		}
		m.asked = func() {}
		return m
	}
	// It came up by itself in the meantime, such as with the network.
	m := failed()
	m.sub = ""
	if done, err := m.install(""); err != nil || !done.New || !done.Same {
		t.Errorf("it came up by itself: %+v, %v", done, err)
	}
	if done, err := m.install(""); err != nil || done.New {
		t.Errorf("it came up by itself, a second time: %+v, %v", done, err)
	}
	// It runs, and does not answer yet: the first steps can wait.
	m = failed()
	at := m.at
	m.sub, m.at = "", nil
	if done, err := m.install(""); err != nil || done.New || !done.Same {
		t.Errorf("it does not answer yet: %+v, %v", done, err)
	}
	m.at = at
	if done, err := m.install(""); err != nil || !done.New {
		t.Errorf("it answers by now: %+v, %v", done, err)
	}
	// "restart" got it to run.
	m = failed()
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	if done, err := m.install(""); err != nil || done.New {
		t.Errorf("after a restart: %+v, %v", done, err)
	}
	// Uninstalled, it leaves nothing behind.
	m = failed()
	if _, err := m.s.Uninstall(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(filepath.Dir(m.s.File)); err != nil || len(left) != 0 {
		t.Errorf("uninstall left %v, %v", left, err)
	}
}

// An upgrade that was stopped after it had put the newer program in place, but
// before Fipni was started again: the old one still runs, from a file that is no
// longer there. It is not "installed already, and running".
func TestUpgradeGoesOnAfterAFailure(t *testing.T) {
	for _, step := range []string{"systemctl daemon-reload", "systemctl enable", "systemctl restart"} {
		m := installed(t, true)
		m.write(m.s.self, "program 2", 0o755)
		old := m.pid
		m.fail = step
		if _, err := m.install(""); err == nil || m.pid != old || m.read(m.s.Program) != "program 2" {
			t.Fatalf("%s: %v, process %d, program %q", step, err, m.pid, m.read(m.s.Program))
		}
		m.fail = ""
		if done, err := m.install(""); err != nil || done.Same || m.pid == old {
			t.Errorf("after %s: %+v, %v; the old program goes on running: %v", step, done, err, m.pid == old)
		}
	}
}

func TestRestart(t *testing.T) {
	m := newMachine(t, true)
	if _, err := m.s.Restart(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	m.did("not installed")

	m = installed(t, true)
	if at, err := m.s.Restart(t.Context()); err != nil || !slices.Equal(at, m.at) {
		t.Errorf("%q, %v", at, err)
	}
	m.did("restart", "systemctl reset-failed fipni.service", "systemctl restart fipni.service")
	m.fail = "systemctl reset-failed" // there may be nothing to forget
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Errorf("nothing to forget: %v", err)
	}

	// systemd refuses to start a service again and again, and by then it has
	// stopped it. A person who asks for it often still gets a Fipni that runs.
	m = installed(t, true)
	for i := range 10 {
		if _, err := m.s.Restart(t.Context()); err != nil {
			t.Fatalf("restart %d in a row: %v; process %d", i+1, err, m.pid)
		}
	}

	// Settings that Fipni would refuse do not stop one that runs well.
	m = installed(t, true)
	m.write(filepath.Join(m.s.Data, "config.json"), `{"listenn":""}`, 0o600)
	if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_settings") {
		t.Errorf("a mistake in the settings: %v", err)
	}
	m.write(m.s.self, "program 2", 0o755)
	if _, err := m.install(""); !isErr(err, "err_service_settings") {
		t.Errorf("an upgrade with a mistake in the settings: %v", err)
	}
	m.did("a mistake in the settings")
	if m.read(m.s.Program) != "program 1" {
		t.Error("the program was replaced all the same")
	}
	// Backups inside the data folder are such settings too. Next to it they are fine,
	// and a folder that cannot be looked at does not count.
	inside := func(dir string) string { return `{"backup_dir":"` + dir + `"}` }
	m.write(filepath.Join(m.s.Data, "config.json"), inside(filepath.Join(m.s.Data, "pages", "backups")), 0o600)
	if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_settings") || !strings.Contains(err.Error(), "config.json: backup_dir "+m.s.Data) {
		t.Errorf("backups inside the data folder: %v", err)
	}
	m.did("backups inside the data folder")
	loop := filepath.Join(m.s.Home, "loop")
	if err := os.Symlink("loop", loop); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{m.s.Data + "-backups", filepath.Join(loop, "backups")} {
		m.write(filepath.Join(m.s.Data, "config.json"), inside(dir), 0o600)
		if _, err := m.s.Restart(t.Context()); err != nil {
			t.Errorf("backups in %s: %v", dir, err)
		}
	}
	m.calls = nil

	// Nor does a mistake stop it with lines of the person's in the service file.
	m.write(filepath.Join(m.s.Data, "config.json"), `{"listenn":""}`, 0o600)
	m.write(m.s.File, strings.Replace(ownText, "ReadWritePaths=/var/lib/fipni", "ReadWritePaths=/var/lib/fipni -/media/usb", 1), 0o644)
	if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_settings") {
		t.Errorf("a mistake in the settings, and a backup drive in the service file: %v", err)
	}
	m.did("a mistake in the settings, and a backup drive in the service file")
	// A service file of the person's may lead to other settings: these say nothing,
	// not even when the command is typed right next to them.
	t.Chdir(m.s.Data)
	m.write(m.s.File, strings.Replace(ownText, " serve", " serve --data /elsewhere", 1), 0o644)
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Errorf("settings that are not the ones used: %v", err)
	}
}

func TestStop(t *testing.T) {
	m := newMachine(t, true)
	if err := m.s.Stop(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	m.did("not installed")
	for _, own := range []bool{true, false} {
		m = installed(t, own)
		if err := m.s.Stop(t.Context()); err != nil || m.pid != 0 || !m.enabled {
			t.Errorf("%v, process %d, starts by itself: %v", err, m.pid, m.enabled)
		}
		m.did("stop", "systemctl stop fipni.service", "systemctl reset-failed fipni.service")
		if state, err := m.s.State(t.Context()); err != nil || state.Is != Stopped || state.Starts == Never {
			t.Errorf("%+v, %v", state, err)
		}
		if at, err := m.s.Restart(t.Context()); err != nil || !slices.Equal(at, m.at) || m.pid == 0 {
			t.Errorf("turned on again: %q, %v", at, err)
		}
	}
	// One that had failed is off now, and does not count as failed any more.
	for _, sub := range []string{"failed", "auto-restart"} {
		m = installed(t, true)
		m.sub = sub
		if err := m.s.Stop(t.Context()); err != nil {
			t.Errorf("%s: %v", sub, err)
		}
	}
	m = installed(t, true)
	m.fail = "systemctl stop"
	if err := m.s.Stop(t.Context()); err == nil || m.pid == 0 {
		t.Errorf("systemd refuses: %v", err)
	}
	// What the system says counts, not that it took the wish.
	m = installed(t, true)
	stuck := *m.s
	stuck.system = deafSystem{m.s.system}
	if err := stuck.Stop(t.Context()); !isErr(err, "err_service_still_running") {
		t.Errorf("it still runs: %v", err)
	}
}

// deafSystem says that it stopped Fipni, and did not.
type deafSystem struct{ system }

func (deafSystem) down(context.Context) error { return nil }

func TestListensOnlyWhileItRuns(t *testing.T) {
	m := installed(t, true)
	state, err := m.s.State(t.Context())
	if err != nil || !slices.Equal(m.s.Listens(state), m.at) {
		t.Errorf("%q, %v", m.s.Listens(state), err)
	}
	for _, is := range []string{Starting, Retrying, Failed, Stopped} {
		state.Is = is
		if at := m.s.Listens(state); at != nil {
			t.Errorf("%s: %q", is, at)
		}
	}
}

// Fipni's own user has no other program, so its connections can be told by the user.
func TestListening(t *testing.T) {
	net := t.TempDir()
	line := func(at, state, user string) string {
		return "   0: " + at + " 00000000:0000 " + state + " 00000000:00000000 00:00000000 00000000   " + user + "        0 31337 1 0000000000000000 100 0 0 10 0\n"
	}
	head := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	if err := os.WriteFile(filepath.Join(net, "tcp"), []byte(head+line("0100007F:223D", "0A", "977")+line("0100007F:1F90", "0A", "1000")+line("0100007F:223D", "01", "977")), 0o600); err != nil {
		t.Fatal(err)
	}
	// There is no tcp6, as on a computer without it.
	at, err := listening(net, func(f []string) bool { return f[7] == "977" })
	if want := address("0100007F:223D"); err != nil || !slices.Equal(at, []string{want}) {
		t.Errorf("%q, %v, want %s", at, err, want)
	}
}

// A person's own lines in the service file, or a file from an older Fipni, do not
// move the data. Only where they may do so is the folder not known.
func TestWhereTheDataIs(t *testing.T) {
	dir := t.TempDir()
	variables := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	closed := variables("closed", "TZ=UTC\n")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	other := variables("other", "# HOME=/x is not set here\nTZ=UTC\nXDG_CONFIG_HOME=/x\n")
	with := func(line string) string { return strings.Replace(ownText, "[Install]", line+"\n[Install]", 1) }
	start := func(command string) string {
		return strings.Replace(ownText, "ExecStart=/usr/local/bin/fipni serve", "ExecStart="+command, 1)
	}
	const usual, unknown = "usual", ""
	for _, c := range []struct{ what, file, want string }{
		{"Fipni's own file", ownText, usual},
		{"in Spanish", ownUnit("es"), usual},
		{"a backup drive", strings.Replace(ownText, "ReadWritePaths=/var/lib/fipni", "ReadWritePaths=/var/lib/fipni -/media/usb", 1), usual},
		{"the file of the older guide", strings.Replace(ownText, "TimeoutStopSec=75s\n", "", 1), usual},
		{"another variable", with("Environment=TZ=UTC XDG_DATA_HOME=/x"), usual},
		{"a file of other variables", with("EnvironmentFile=" + other), usual},
		{"a file of variables that is not there", with("EnvironmentFile=-" + other + ".no"), usual},
		{"a comment about the folder", with("# Environment=FIPNI_DATA=/x"), usual},
		{"more space in the command", start("/usr/local/bin/fipni   serve"), usual},

		{"the folder, as Fipni writes it", with(`Environment="FIPNI_DATA=/srv/my wiki"`), "/srv/my wiki"},
		{"a folder that is not named from the top", with(`Environment="FIPNI_DATA=wiki"`), unknown},
		{"a folder with a sign that systemd replaces", with(`Environment="FIPNI_DATA=%h/wiki"`), unknown},
		{"the folder, written in another way", with("Environment=FIPNI_DATA=/x"), unknown},
		{"the folder next to the language", strings.Replace(ownText, "FIPNI_LANG=en", "FIPNI_LANG=en FIPNI_DATA=/x", 1), unknown},
		{"the folder on a second line", with("Environment=TZ=UTC \\\n# more\n  FIPNI_DATA=/x"), unknown},
		{"another home", with("Environment='HOME=/x'"), unknown},
		{"a file with the folder", with("EnvironmentFile=" + variables("folder", "TZ=UTC\nFIPNI_DATA = /x\n")), unknown},
		{"a file with another home, if it is there", with("EnvironmentFile=-" + variables("home", "HOME=/x\n")), unknown},
		{"files by a pattern", with("EnvironmentFile=" + dir + "/*.none"), unknown},
		{"a file of variables that cannot be read", with("EnvironmentFile=" + closed), unknown},
		{"a file of variables that is none", with("EnvironmentFile=" + dir), unknown},
		{"a pipe that nobody writes to", with("EnvironmentFile=" + pipe), unknown},
		{"a file of variables without an end", with("EnvironmentFile=/dev/zero"), unknown},
		{"another user", strings.Replace(ownText, "User=fipni", "User=me", 1), unknown},
		{"no user", strings.Replace(ownText, "User=fipni\n", "", 1), unknown},
		{"an option", start("/usr/local/bin/fipni serve --data /x"), unknown},
		{"another command", start("/usr/bin/env HOME=/x /usr/local/bin/fipni serve"), unknown},
		{"nothing at all", "", unknown},
	} {
		m := newMachine(t, true)
		m.write(m.s.File, c.file, 0o644)
		if c.want == usual {
			c.want = m.s.Data
		}
		got := make(chan string, 1)
		go func() { got <- m.s.Where().Data }()
		select {
		case data := <-got:
			if data != c.want {
				t.Errorf("%s: the data folder is %q, want %q", c.what, data, c.want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: still reading after 10 seconds", c.what)
		}
	}
}

func TestUninstall(t *testing.T) {
	stop := []string{"systemctl disable --now fipni.service", "systemctl daemon-reload", "systemctl reset-failed fipni.service"}
	for _, own := range []bool{true, false} {
		m := installed(t, own)
		m.write(filepath.Join(m.s.Data, "pages", "a.md"), "a page", 0o600)
		m.fail = "systemctl reset-failed" // there is nothing to forget, as usual
		if kept, err := m.s.Uninstall(t.Context()); err != nil || kept != "" {
			t.Errorf("%q, %v", kept, err)
		}
		m.did("uninstall", stop...)
		if m.there(m.s.File) || m.there(m.s.File+".old") || m.pid != 0 {
			t.Error("the service is still there")
		}
		if m.read(filepath.Join(m.s.Data, "pages", "a.md")) != "a page" || m.read(m.s.Program) != "program 1" {
			t.Error("more than the service was removed")
		}
		m.calls = nil
		if _, err := m.s.Uninstall(t.Context()); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("a second time: %v", err)
		}
		m.did("a second time")
		m.fail = ""
		if done, err := m.install(""); err != nil || !done.New {
			t.Errorf("installed again: %+v, %v", done, err)
		}
	}

	// The service file was deleted, or is a link to nothing. Fipni runs all the same, and
	// nothing else would stop it. This is how systemd 255, 257 and 259 answer.
	for _, own := range []bool{true, false} {
		for _, older := range []bool{true, false} {
			for what, change := range map[string]func(m *linux){
				"deleted":                 func(m *linux) { os.Remove(m.s.File) },
				"deleted, and read again": func(m *linux) { os.Remove(m.s.File); m.known = false },
				"a link to nothing":       func(m *linux) { os.Remove(m.s.File); os.Symlink("/nowhere/x", m.s.File); m.known = false },
			} {
				what = fmt.Sprintf("%s, own user: %v, older systemd: %v", what, own, older)
				m := installed(t, own)
				m.older = older
				change(m)
				link := m.there(m.s.File)
				if state, err := m.s.State(t.Context()); err != nil || !state.Installed || state.Is != Running || state.NoFile == link || !link && state.Starts != Never {
					t.Errorf("%s: %+v, %v", what, state, err)
				}
				kept, err := m.s.Uninstall(t.Context())
				if err != nil || m.pid != 0 || m.there(m.s.File) {
					t.Errorf("%s: %v; process %d", what, err, m.pid)
				}
				// The older one leaves the link, which is not the file that Fipni writes.
				if want := link && older; want != (kept != "") || want && !m.there(kept) {
					t.Errorf("%s: kept as %q", what, kept)
				}
				want := stop
				if older {
					want = slices.Insert(slices.Clone(stop), 1, "systemctl stop fipni.service")
				}
				m.did(what, want...)
				if _, err := m.s.Uninstall(t.Context()); !errors.Is(err, ErrNotInstalled) {
					t.Errorf("%s, a second time: %v", what, err)
				}
			}
		}
	}

	m := installed(t, true)
	changed := ownText + "MemoryMax=1G\n"
	m.write(m.s.File, changed, 0o644)
	if kept, err := m.s.Uninstall(t.Context()); err != nil || kept != m.s.File+".old" || m.read(kept) != changed || m.there(m.s.File) {
		t.Errorf("lines of the person's: %q, %v", kept, err)
	}

	// The file goes only once Fipni has stopped: without it, nothing could stop it.
	m = installed(t, true)
	m.fail = "systemctl disable"
	if _, err := m.s.Uninstall(t.Context()); err == nil || !m.there(m.s.File) {
		t.Errorf("it could not be stopped: %v", err)
	}
	m = installed(t, true)
	m.asked = func() { m.pid = 7 }
	if _, err := m.s.Uninstall(t.Context()); !isErr(err, "err_service_still_running") || !m.there(m.s.File) {
		t.Errorf("it goes on running: %v", err)
	}
}

func TestJustMeInstall(t *testing.T) {
	m := newMachine(t, false)
	folder := filepath.Join(t.TempDir(), `my "wiki" 100%`)
	done, err := m.install(folder)
	if err != nil || !done.New {
		t.Fatalf("%+v, %v", done, err)
	}
	m.did("install", "systemctl daemon-reload", "systemctl enable fipni.service", "systemctl reset-failed fipni.service", "systemctl restart fipni.service")
	if got := m.read(m.s.File); got != justMeUnit(m.s.Program, folder, "en") {
		t.Errorf("the service file:\n%s", got)
	}
	if got := m.s.Where().Data; got != folder {
		t.Errorf("its data folder is %q", got)
	}

	// The folder was chosen: it is kept when it is not named again, and another
	// one is refused, not left unused without a word.
	m.s.Data = "/the/usual/one"
	m.write(m.s.self, "program 2", 0o755)
	if done, err := m.install(""); err != nil || done.New || m.s.Where().Data != folder {
		t.Errorf("a newer program: %+v, %v, %q", done, err, m.s.Where().Data)
	}
	m.told("a newer program", "service_program_put", "service_starting")
	if done, err := m.install(folder); err != nil || !done.Same {
		t.Errorf("the same folder: %+v, %v", done, err)
	}
	if _, err := m.install("/another"); !isErr(err, "err_service_other_data") || m.s.Where().Data != folder {
		t.Errorf("another folder: %v", err)
	}
	m.did("another folder")

	// A folder named from here is named from the top: the service starts elsewhere.
	m = newMachine(t, false)
	if _, err := m.install("wiki"); err != nil || !filepath.IsAbs(m.s.Where().Data) || filepath.Base(m.s.Where().Data) != "wiki" {
		t.Errorf("a folder without its whole way: %v, %q", err, m.s.Where().Data)
	}
	// Then what the folder we are in is called counts as well.
	here := filepath.Join(t.TempDir(), "a\nExecStart=", "b")
	if err := os.MkdirAll(here, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(here)
	odd := newMachine(t, false)
	if _, err := odd.install("wiki"); !isErr(err, "err_service_folder_name") || odd.there(odd.s.File) {
		t.Errorf("typed in a folder with a line break in its name: %v", err)
	}
	// Whatever the person did to the file, the folder is not guessed.
	m.write(m.s.File, "[Service]\nExecStart=/x serve\n", 0o644)
	if got := m.s.Where().Data; got != "" {
		t.Errorf("a file that names no folder: %q", got)
	}
}

func TestState(t *testing.T) {
	for _, c := range []struct {
		sub    string
		pid    int
		is     string
		linger string
		own    bool
		starts string
	}{
		{"", 5, Running, "no", true, WithComputer},
		{"", 5, Running, "no", false, AtLogin},
		{"", 5, Running, "yes", false, WithComputer},
		{"", 0, Stopped, "no", true, WithComputer},
		{"auto-restart", 5, Retrying, "no", true, WithComputer},
		{"auto-restart-queued", 5, Retrying, "no", true, WithComputer},
		{"start-pre", 5, Starting, "no", true, WithComputer},
		{"failed", 5, Failed, "no", true, WithComputer},
	} {
		m := installed(t, c.own)
		m.sub, m.pid, m.linger = c.sub, c.pid, c.linger
		state, err := m.s.State(t.Context())
		if err != nil || !state.Installed || state.Is != c.is || state.Starts != c.starts {
			t.Errorf("%+v: %+v, %v", c, state, err)
		}
		if want := time.Date(2026, 12, 22, 16, 18, 11, 0, time.Local); c.is == Running && !state.Since.Equal(want) || c.is != Running && !state.Since.IsZero() {
			t.Errorf("%+v: since %v", c, state.Since)
		}
		m.enabled = false
		if state, _ := m.s.State(t.Context()); state.Starts != Never {
			t.Errorf("%+v, turned off: starts %q", c, state.Starts)
		}
	}

	m := newMachine(t, true)
	if state, err := m.s.State(t.Context()); err != nil || state.Installed || state.Is != Stopped {
		t.Errorf("not installed: %+v, %v", state, err)
	}
	// Without a session a person's services cannot be asked for, but their file can
	// be looked for.
	m = newMachine(t, false)
	m.session = false
	if state, err := m.s.State(t.Context()); err != nil || state.Installed || state.Is != Stopped {
		t.Errorf("not installed, no session: %+v, %v", state, err)
	}
	m = installed(t, false)
	m.session = false
	if _, err := m.s.State(t.Context()); !isErr(err, "err_service_no_session") {
		t.Errorf("installed, no session: %v", err)
	}
	if !since("").IsZero() || !since("n/a").IsZero() || !since("a b c").IsZero() {
		t.Error("a time that is none was read as one")
	}
}

// The addresses come from the system itself, about this very process.
func TestListens(t *testing.T) {
	open := func(address string) net.Listener {
		l, err := net.Listen("tcp", address)
		if err != nil {
			t.Skipf("%s: %v", address, err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	at := func() []string {
		t.Helper()
		got, err := listens(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	four := open("127.0.0.1:0")
	if got := at(); !slices.Contains(got, four.Addr().String()) {
		t.Errorf("%s is not among %q", four.Addr(), got)
	}
	conn, err := net.Dial("tcp", four.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if got := at(); slices.Contains(got, conn.LocalAddr().String()) {
		t.Errorf("a connection to somebody else counts: %q", got)
	}
	four.Close()
	if got := at(); slices.Contains(got, four.Addr().String()) {
		t.Errorf("%s was closed, and is among %q", four.Addr(), got)
	}
	if _, err := listens(0); err == nil {
		t.Error("a process that is not there")
	}
	six := open("[::1]:0")
	if got := at(); !slices.Contains(got, six.Addr().String()) {
		t.Errorf("%s is not among %q", six.Addr(), got)
	}
}

// Another program with the same open address is not Fipni.
func TestListensIsAboutOneProcess(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if got, err := listens(os.Getppid()); err == nil && slices.Contains(got, l.Addr().String()) {
		t.Errorf("another process is said to take connections at %s: %q", l.Addr(), got)
	}
}

// A program that was replaced while it runs is not the one at its place any more.
func TestRuns(t *testing.T) {
	sleep, err := os.ReadFile("/bin/sleep")
	if err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "sleep")
	put := func() {
		t.Helper()
		if err := replace(path, strings.NewReader(string(sleep)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put()
	cmd := exec.Command(path, "60")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	from := func(pid int) bool {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return runs(pid, info)
	}
	if !from(cmd.Process.Pid) {
		t.Error("a program that runs from its place")
	}
	if from(os.Getpid()) || from(0) {
		t.Error("another process, or none, counts as this program")
	}
	put()
	if from(cmd.Process.Pid) {
		t.Error("the old program still counts, with a newer file in its place")
	}
}

func TestMessages(t *testing.T) {
	for own, want := range map[bool]string{true: "--unit=fipni.service", false: "--user-unit=fipni.service"} {
		m := newMachine(t, own)
		m.s.run = func(_ context.Context, name string, args ...string) (string, error) {
			if name != "journalctl" || args[0] != want || !slices.Contains(args, "--since=@1700000000") || !slices.Contains(args, "--no-pager") {
				t.Errorf("%s %q", name, args)
			}
			return "one\n\n  two\n", nil
		}
		if got := m.s.Messages(t.Context(), time.Unix(1700000000, 5)); !slices.Equal(got, []string{"one", "  two"}) {
			t.Errorf("%q", got)
		}
		m.s.run = func(context.Context, string, ...string) (string, error) { return "No access", errors.New("no") }
		if got := m.s.Messages(t.Context(), time.Now()); got != nil {
			t.Errorf("without access: %q", got)
		}
	}
}

// The two kinds as "fipni service" gets them. Nothing is asked or changed here.
func TestTheRealPlaces(t *testing.T) {
	own, err := OwnUser()
	if err != nil {
		t.Fatal(err)
	}
	if p := own.(*installer).Places; p != (Places{Own: true, Program: "/usr/local/bin/fipni", File: "/etc/systemd/system/fipni.service", Home: "/var/lib/fipni", Data: "/var/lib/fipni/.fipni",
		Commands: Commands{AsOwn: "sudo -u fipni", Messages: "sudo journalctl -u fipni -n 50", TurnOn: "sudo systemctl enable fipni", Delete: "  sudo userdel --remove fipni\n  sudo rm /usr/local/bin/fipni"}}) {
		t.Errorf("%+v", p)
	}
	if c := own.(*installer).computer; c.self != "/proc/self/exe" || c.own != "/etc/systemd/system/fipni.service" || own.(*installer).system.(*systemd).booted != "/run/systemd/system" {
		t.Errorf("%+v", c)
	}
	if out, err := own.(*installer).run(t.Context(), "env"); err != nil || !strings.Contains(out, "PATH=/usr/sbin:/usr/bin:/sbin:/bin") || strings.Contains(out, "HOME=") {
		t.Errorf("what is run for the own user gets the caller's surroundings: %v\n%s", err, out)
	}
	t.Setenv("HOME", "/home/me")
	for settings, want := range map[string]string{"": "/home/me/.config", "/else/where": "/else/where", "not/whole": "/home/me/.config"} {
		mine, err := JustMe(func(string) string { return settings })
		if err != nil {
			t.Fatal(err)
		}
		if p := mine.(*installer).Places; p != (Places{Program: "/home/me/.local/bin/fipni", File: want + "/systemd/user/fipni.service", Data: "/home/me/.fipni",
			Commands: Commands{Messages: "journalctl --user -u fipni -n 50", TurnOn: "systemctl --user enable fipni", Always: "loginctl enable-linger"}}) {
			t.Errorf("%q: %+v", settings, p)
		}
	}
	if u, err := account("no-such-user-here"); u != nil || err != nil {
		t.Errorf("a user that is not there: %v, %v", u, err)
	}
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	if u, err := account(me.Username); err != nil || u == nil || u.Uid != me.Uid {
		t.Errorf("a user that is there: %v, %v", u, err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if free(l.Addr().String()) == nil {
		t.Error("an address in use is called free")
	}
	l.Close()
	if err := free(l.Addr().String()); err != nil {
		t.Error(err)
	}
	// Any IP is every IPv4 address: another program at the same port of an IPv6 one is
	// not in the way, and one at an IPv4 one is.
	port := ""
	for range 20 { // until nobody has it for IPv4
		six, err := net.Listen("tcp6", "[::1]:0")
		if err != nil {
			t.Skip(err)
		}
		defer six.Close()
		_, number, _ := net.SplitHostPort(six.Addr().String())
		if four, err := net.Listen("tcp4", "0.0.0.0:"+number); err == nil {
			four.Close()
			port = number
			break
		}
	}
	if port == "" {
		t.Skip("no port that is free for IPv4")
	}
	if err := free("0.0.0.0:" + port); err != nil {
		t.Errorf("any IP, with the port in use for IPv6 only: %v", err)
	}
	four, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		t.Skip(err)
	}
	defer four.Close()
	if free("0.0.0.0:"+port) == nil {
		t.Error("any IP is called free with its port in use")
	}
}
