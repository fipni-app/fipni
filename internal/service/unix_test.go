//go:build unix

package service

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"
)

// machine plays the computer: its users, and the program that starts its services,
// which knows one service. Files are real ones, in a folder of the test's own.
type machine struct {
	t       *testing.T
	s       *installer
	calls   []string // what was run, without the questions ("show")
	said    []string
	user    *user.User
	pid     int
	sub     string      // the state in between, such as "auto-restart"
	session bool        // whether a person's own services can be reached
	at      []string    // where Fipni takes connections once it runs
	looks   int         // how often it was asked for since the last start
	asked   func()      // what happens when it is asked for, to let things change
	fail    string      // the command that does not work
	program string      // the file that Fipni was started from, as it was then
	mine    fs.FileInfo // the file that this program was started from
	starts  int         // since systemd was last told to forget them

	dir       string                     // everything is in here
	elsewhere func(folder string) string // a service file that names another data folder
}

// machines are the kinds there are to try: launchd on every system of the family, and
// systemd too on Linux.
var machines = map[string]func(t *testing.T, own bool) *machine{}

func (m *machine) write(name, text string, mode fs.FileMode) {
	m.t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), mode); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Chmod(name, mode); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) read(name string) string {
	m.t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		m.t.Fatal(err)
	}
	return string(data)
}

func (m *machine) there(name string) bool {
	_, err := os.Lstat(name)
	return err == nil
}

// downloaded puts the program there that the person starts, and starts it.
func (m *machine) downloaded() {
	m.t.Helper()
	m.write(m.s.self, "program 1", 0o755)
	var err error
	if m.mine, err = os.Stat(m.s.self); err != nil {
		m.t.Fatal(err)
	}
}

// runs plays the system's answer to which file a process was started from: this
// program, or the Fipni that is installed.
func (m *machine) runs(pid int, file fs.FileInfo) bool {
	if pid == os.Getpid() {
		return os.SameFile(m.mine, file)
	}
	installed, err := os.Stat(m.s.Program)
	return err == nil && pid == m.pid && os.SameFile(installed, file) && m.program == m.read(m.s.Program)
}

// me is the account of Fipni's own user, played by the user the test runs as.
func (m *machine) me() *user.User {
	return &user.User{Uid: strconv.Itoa(os.Getuid()), Gid: strconv.Itoa(os.Getgid()), Username: Name, HomeDir: m.s.Home}
}

func (m *machine) install(data string) (Done, error) {
	m.calls, m.said = nil, nil
	return m.s.Install(m.t.Context(), "en", data, func(key string, args ...any) { m.said = append(m.said, key) })
}

// ready is a machine where Fipni was just installed.
func (m *machine) ready() *machine {
	m.t.Helper()
	if _, err := m.install(""); err != nil {
		m.t.Fatal(err)
	}
	m.calls, m.said = nil, nil
	return m
}

func (m *machine) did(what string, want ...string) {
	m.t.Helper()
	if !slices.Equal(m.calls, want) {
		m.t.Errorf("%s: it ran\n  %q, want\n  %q", what, m.calls, want)
	}
}

func (m *machine) told(what string, want ...string) {
	m.t.Helper()
	if !slices.Equal(m.said, want) {
		m.t.Errorf("%s: it said %q, want %q", what, m.said, want)
	}
}

// isErr says whether an error is the message called key.
func isErr(err error, key string) bool {
	return strings.HasPrefix(fmt.Sprintf("%#v", err), `&i18n.Error{key:"`+key+`"`)
}

// files lists everything there is, with its permissions.
func (m *machine) files() (all []string) {
	filepath.WalkDir(m.dir, func(name string, d fs.DirEntry, err error) error {
		if err == nil {
			info, _ := d.Info()
			all = append(all, name+" "+info.Mode().String()+" "+info.ModTime().String())
		}
		return nil
	})
	return all
}

// What is installed is the program that is running, which was looked at, and not what
// its path leads to a moment later.
func TestTheRunningProgramIsInstalled(t *testing.T) {
	for name, fresh := range machines {
		t.Run(name, func(t *testing.T) { theRunningProgramIsInstalled(t, fresh) })
	}
}

func theRunningProgramIsInstalled(t *testing.T, fresh func(*testing.T, bool) *machine) {
	other := func(m *machine) { // as an editor or a build does it: another file, moved there
		m.write(m.s.self+".new", "another program", 0o755)
		if err := os.Rename(m.s.self+".new", m.s.self); err != nil {
			t.Fatal(err)
		}
	}
	// In the middle of an install: its user is made, and the program is not in place yet.
	m := fresh(t, true)
	swapped := false
	_, err := m.s.Install(t.Context(), "en", "", func(key string, _ ...any) {
		if key == "service_user_made" {
			other(m)
			swapped = true
		}
	})
	if err != nil || !swapped || m.read(m.s.Program) != "program 1" {
		t.Errorf("another file came in its place during the install: %v, %v, installed: %q", swapped, err, m.read(m.s.Program))
	}

	for _, c := range []struct {
		what  string
		setUp func(m *machine)
	}{
		{"another file", other},
		{"nothing", func(m *machine) { os.Remove(m.s.self) }},
		{"a pipe", func(m *machine) { os.Remove(m.s.self); syscall.Mkfifo(m.s.self, 0o755) }},
		// Whatever the system says about them, these are no programs.
		{"a pipe that is said to run", func(m *machine) {
			os.Remove(m.s.self)
			syscall.Mkfifo(m.s.self, 0o755)
			m.s.computer.runs = func(int, fs.FileInfo) bool { return true }
		}},
		{"a folder that is said to run", func(m *machine) {
			os.Remove(m.s.self)
			os.Mkdir(m.s.self, 0o755)
			m.s.computer.runs = func(int, fs.FileInfo) bool { return true }
		}},
	} {
		m := fresh(t, true)
		c.setUp(m)
		before := m.files()
		ended := make(chan error, 1)
		go func() { _, err := m.install(""); ended <- err }()
		select {
		case err := <-ended:
			if !isErr(err, "err_service_other_program") {
				t.Errorf("%s in its place: %v", c.what, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s in its place: still waiting after 10 seconds", c.what)
		}
		m.did(c.what)
		if after := m.files(); !slices.Equal(before, after) {
			t.Errorf("%s in its place: files changed from\n  %q to\n  %q", c.what, before, after)
		}
	}
}

// A link in the place of the folder of Fipni's own user is not that folder, wherever it
// leads, and is found before anything is changed.
func TestALinkIsNotFipnisFolder(t *testing.T) {
	for name, fresh := range machines {
		for what, c := range map[string]struct {
			user bool
			to   string // the folder next to it that the link leads to
		}{
			"to nothing":                        {false, "nothing"},
			"to nothing, and the user there":    {true, "nothing"},
			"to a folder of the user's":         {true, "real"},
			"to a folder, and no user is there": {false, "real"},
		} {
			m := fresh(t, true)
			next := filepath.Join(filepath.Dir(m.s.Home), "real")
			if err := os.MkdirAll(next, 0o755); err != nil {
				t.Fatal(err)
			}
			os.Chmod(next, 0o700)
			if err := os.Symlink(c.to, m.s.Home); err != nil {
				t.Fatal(err)
			}
			if c.user {
				m.user = m.me()
			}
			before := m.files()
			if _, err := m.install(""); !isErr(err, "err_service_folder_taken") {
				t.Errorf("%s, a link %s: %v", name, what, err)
			}
			m.did(name + ", a link " + what)
			if after := m.files(); !slices.Equal(before, after) {
				t.Errorf("%s, a link %s: files changed from\n  %q to\n  %q", name, what, before, after)
			}
		}
	}
}

// When the service file stays, uninstalling did not work, and says so.
func TestUninstallThatLeavesTheFile(t *testing.T) {
	for name, fresh := range machines {
		m := fresh(t, true).ready()
		folder := filepath.Dir(m.s.File)
		if err := os.Chmod(folder, 0o500); err != nil {
			t.Fatal(err)
		}
		_, err := m.s.Uninstall(t.Context())
		if !m.there(m.s.File) {
			t.Fatalf("%s: the file could be removed: this shows nothing", name)
		}
		if !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: the service file is still there, and nobody was told: %v", name, err)
		}
		if err := os.Chmod(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

// The administrator reads the settings in a folder where Fipni's own user can put
// anything. What is no ordinary file of that user's folder is refused, at once.
func TestSettingsAreAnOrdinaryFile(t *testing.T) {
	for name, fresh := range machines {
		t.Run(name, func(t *testing.T) { settingsAreAnOrdinaryFile(t, fresh) })
	}
}

func settingsAreAnOrdinaryFile(t *testing.T, fresh func(*testing.T, bool) *machine) {
	installed := func(t *testing.T, own bool) *machine { return fresh(t, own).ready() }
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte(`{"top_secret":"hunter2"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := func(to, name string) {
		if err := os.Symlink(to, name); err != nil {
			t.Fatal(err)
		}
	}
	const refused, mistake, fine = "err_service_settings_read", "err_service_settings", ""
	for _, c := range []struct {
		what string
		put  func(m *machine, file string)
		want string
	}{
		{"none", func(m *machine, file string) {}, fine},
		{"an ordinary file", func(m *machine, file string) { m.write(file, `{"backup_every":"12h"}`, 0o600) }, fine},
		{"a mistake in it", func(m *machine, file string) { m.write(file, `{"listenn":""}`, 0o600) }, mistake},
		{"a data folder that is a link to another one there", func(m *machine, file string) {
			os.Remove(m.s.Data)
			m.write(filepath.Join(m.s.Home, "real", "config.json"), `{"listenn":""}`, 0o600)
			link("real", m.s.Data)
		}, mistake},
		{"a link out of the folder", func(m *machine, file string) { link(secret, file) }, refused},
		{"a link to nothing", func(m *machine, file string) { link(secret+".no", file) }, refused},
		{"a link to a file next to it", func(m *machine, file string) {
			m.write(file+".real", "{}", 0o600)
			link("config.json.real", file)
		}, refused},
		{"a data folder that is a link out of there", func(m *machine, file string) {
			os.Remove(m.s.Data)
			m.write(filepath.Join(filepath.Dir(m.s.Home), "else", "config.json"), `{"top_secret":"hunter2"}`, 0o600)
			link("../else", m.s.Data)
		}, refused},
		{"a pipe that nobody writes to", func(m *machine, file string) {
			if err := syscall.Mkfifo(file, 0o600); err != nil {
				t.Fatal(err)
			}
		}, refused},
		{"a link to a file without an end", func(m *machine, file string) { link("/dev/zero", file) }, refused},
		{"a folder", func(m *machine, file string) { os.Mkdir(file, 0o700) }, refused},
		{"a file far too large", func(m *machine, file string) {
			m.write(file, "{}", 0o600)
			if err := os.Truncate(file, 64*mostText); err != nil {
				t.Skip(err)
			}
		}, refused},
		{"a file a little too large", func(m *machine, file string) { m.write(file, "{}"+strings.Repeat(" ", mostText-1), 0o600) }, refused},
		{"a file just small enough", func(m *machine, file string) { m.write(file, "{}"+strings.Repeat(" ", mostText-2), 0o600) }, fine},
	} {
		m := installed(t, true)
		if err := os.MkdirAll(m.s.Data, 0o700); err != nil {
			t.Fatal(err)
		}
		c.put(m, filepath.Join(m.s.Data, "config.json"))
		for what, do := range map[string]func() error{
			"restart": func() error { _, err := m.s.Restart(t.Context()); return err },
			"a first install": func() error {
				os.Remove(m.s.File)
				m.pid = 0
				_, err := m.install("")
				return err
			},
		} {
			m.write(m.s.File, m.s.text("en"), 0o644)
			ended := make(chan error, 1)
			go func() { ended <- do() }()
			select {
			case err := <-ended:
				if c.want == fine && err != nil || c.want != fine && !isErr(err, c.want) {
					t.Errorf("%s, %s: %v, want %q", c.what, what, err, c.want)
				}
				if err != nil && strings.Contains(err.Error(), "secret") {
					t.Errorf("%s, %s: it tells what is in the file: %v", c.what, what, err)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("%s, %s: still reading after 10 seconds", c.what, what)
			}
		}
	}

	// The service file, which only the administrator can change, may name another
	// folder. Its settings are read there, by the same rules.
	m := installed(t, true)
	elsewhere := filepath.Join(t.TempDir(), "wiki")
	m.write(m.s.File, m.elsewhere(elsewhere), 0o644)
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Errorf("a folder elsewhere, without settings: %v", err)
	}
	m.write(filepath.Join(elsewhere, "config.json"), `{"listenn":""}`, 0o600)
	if _, err := m.s.Restart(t.Context()); !isErr(err, mistake) {
		t.Errorf("a folder elsewhere, with a mistake: %v", err)
	}
	os.Remove(filepath.Join(elsewhere, "config.json"))
	link(secret, filepath.Join(elsewhere, "config.json"))
	if _, err := m.s.Restart(t.Context()); !isErr(err, refused) {
		t.Errorf("a folder elsewhere, with a link: %v", err)
	}

	// A folder that is not named from the top would be looked for in the folder that the
	// command is typed in, where anybody may have put one.
	m = installed(t, true)
	t.Chdir(t.TempDir())
	m.write(filepath.Join("wiki", "config.json"), `{"listenn":""}`, 0o600)
	m.write(m.s.File, m.elsewhere("wiki"), 0o644)
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Errorf("settings from the folder that the command is typed in: %v", err)
	}

	// Of a file that is too large, no more is read than it takes to know that.
	large, err := os.Create(filepath.Join(t.TempDir(), "large"))
	if err != nil {
		t.Fatal(err)
	}
	if err := large.Truncate(64 * mostText); err != nil {
		t.Skip(err)
	}
	again, err := syscall.Dup(int(large.Fd())) // how far it was read is the same for both
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(again)
	if _, err := little(large); !errors.Is(err, syscall.EFBIG) && !isErr(err, "err_pair") {
		t.Errorf("a large file: %v", err)
	}
	if read, err := syscall.Seek(again, 0, io.SeekCurrent); err != nil || read == 0 || read > mostText+1 {
		t.Errorf("a large file was read up to %d, %v", read, err)
	}

	// What a person keeps for themselves is theirs to link.
	m = installed(t, false)
	m.write(filepath.Join(m.s.Data, "real"), "{}", 0o600)
	link("real", filepath.Join(m.s.Data, "config.json"))
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Errorf("as one person, a link: %v", err)
	}
}

// What the administrator runs is the system's own, whatever PATH says, and it
// gets nothing of the caller's.
func TestTheAdministratorsPrograms(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"env", "fipni-planted"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho planted\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("LD_PRELOAD_TEST", "x")
	out, err := asAdministrator(t.Context(), "env")
	const path = "PATH=/usr/sbin:/usr/bin:/sbin:/bin"
	linux, mac := []string{path, "LC_ALL=C.UTF-8"}, []string{path, "LC_ALL=C"}
	if a, b := surroundings("linux"), surroundings("darwin"); !slices.Equal(a, linux) || !slices.Equal(b, mac) {
		t.Errorf("the surroundings on Linux %q, on a Mac %q", a, b)
	}
	if want := strings.Join(slices.Sorted(slices.Values(surroundings(runtime.GOOS))), "\n"); err != nil || strings.Join(slices.Sorted(strings.SplitSeq(out, "\n")), "\n") != want {
		t.Errorf("%v, the surroundings:\n%s\nwant:\n%s", err, out, want)
	}
	// Ctrl+C in the terminal goes to a whole group of programs. These are in another.
	out, err = asAdministrator(t.Context(), "sh", "-c", "ps -o pgid= -p $$")
	if group := strings.TrimSpace(out); err == nil && group == strconv.Itoa(syscall.Getpgrp()) {
		t.Errorf("it is in the same group as this program: %s", group)
	}
	if out, err := asAdministrator(t.Context(), "fipni-planted"); err == nil {
		t.Errorf("a program from PATH was run: %q", out)
	}
	if _, err := asAdministrator(t.Context(), "sh", "-c", "echo why; exit 3"); err == nil || err.Error() != "sh echo why; exit 3: why" {
		t.Errorf("a program that fails: %v", err)
	}
	if _, err := asAdministrator(t.Context(), "false"); err == nil || err.Error() != "false: exit status 1" {
		t.Errorf("a program that fails and says nothing: %v", err)
	}
}

func TestReplace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new folder", "fipni")
	if err := replace(path, strings.NewReader("one"), 0o755); err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(path) // as a program that is running
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := replace(path, strings.NewReader("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(old); string(got) != "one" {
		t.Errorf("a program that runs saw its file change: %q", got)
	}
	if err := replace(path, io.MultiReader(strings.NewReader("thr"), iotest.ErrReader(io.ErrUnexpectedEOF)), 0o755); err == nil {
		t.Error("half a file was put in place")
	}
	info, err := os.Stat(path)
	if got, _ := os.ReadFile(path); err != nil || string(got) != "two" || info.Mode() != 0o644 {
		t.Errorf("%q, %v, %v", got, info, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("something was left behind: %v", left)
	}
}
