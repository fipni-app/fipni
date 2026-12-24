//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// mac plays a Mac: its launchd, and its list of users. It is as awkward as the real
// one: a service that is stopped takes a while to go, and until then every other
// answer is an error.
type mac struct {
	*machine
	l       *launchd
	loaded  bool
	turned  string // what is written about it in the list of services turned off
	leaving int    // how many times it is still there when it is asked for, after it was dropped
	slow    int    // the same, for the next time
	refuse  int    // how many times launchd refuses to take it
	never   bool   // it does not go at all
	idle    string // launchd's word for one that does not run
	took    string // the service file, as it was when launchd took it
	flaky   int    // how many times the list of users fails for no reason
	shell   string // a variable that a person's services get from their login
	spaces  bool   // launchd sets its lines in with spaces
	records map[string]map[string]string
}

func init() {
	machines["launchd"] = func(t *testing.T, own bool) *machine { return newMac(t, own).machine }
}

func newMac(t *testing.T, own bool) *mac {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("the files here must belong to an ordinary user")
	}
	dir := t.TempDir()
	m := &mac{machine: &machine{t: t, dir: dir, session: true, at: []string{"127.0.0.1:8765"}, asked: func() {}}, idle: "spawn scheduled",
		records: map[string]map[string]string{"/Users/root": {"UniqueID": "0"}, "/Users/_www": {"UniqueID": "70"}, "/Groups/wheel": {"PrimaryGroupID": "0"}}}
	p := macMine(filepath.Join(dir, "me"))
	if own {
		p = macOwn()
		p.Top = filepath.Join(dir, "Fipni")
		p.Program, p.Home, p.Data, p.Log = p.Top+"/fipni", p.Top+"/home", p.Top+"/home/.fipni", p.Top+"/fipni.log"
		p.File = filepath.Join(dir, "LaunchDaemons", Label+".plist")
	}
	m.s = newLaunchd(&base{p, computer{
		run:     m.run,
		account: m.account,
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
		self: filepath.Join(dir, "download"), own: filepath.Join(dir, "own.plist"), ownThere: fileThere,
		look: time.Millisecond, settle: 5 * time.Millisecond, limit: 5 * time.Second,
	}})
	m.l = m.s.system.(*launchd)
	m.l.leave, m.l.retry = 2*time.Second, 2*time.Second
	m.elsewhere = func(folder string) string { return strings.Replace(m.s.text("en"), m.s.Data, folder, 1) }
	m.downloaded()
	return m
}

func installedMac(t *testing.T, own bool) *mac {
	t.Helper()
	m := newMac(t, own)
	m.ready()
	return m
}

// account finds the user in the list, as a Mac does: also one that has no number yet.
func (m *mac) account(string) (*user.User, error) {
	if m.user != nil {
		return m.user, nil
	}
	record, ok := m.records["/Users/fipni"]
	if !ok {
		return nil, nil
	}
	u := m.me()
	u.HomeDir = record["NFSHomeDirectory"]
	if record["UniqueID"] == "" {
		u.Uid = noNumber
	}
	return u, nil
}

func (m *mac) target() string {
	if m.s.Own {
		return "system/" + Label
	}
	return "gui/" + strconv.Itoa(os.Getuid()) + "/" + Label
}

func (m *mac) run(ctx context.Context, name string, args ...string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	line := name + " " + strings.Join(args, " ")
	domain := strings.TrimSuffix(m.target(), "/"+Label)
	if line == "launchctl print "+domain && !m.session { // the other questions may still get an answer
		return "", errors.New("Could not find domain for user gui")
	}
	switch line {
	case "launchctl print " + domain:
		return domain + " = {\n\ttype = gui\n}", nil
	case "launchctl print-disabled " + domain:
		out := "disabled services = {\n\t\t\"com.apple.ftpd\" => disabled\n"
		if m.turned != "" {
			out += "\t\t\"" + Label + "\" => " + m.turned + "\n"
		}
		return out + "\t}\nlogin item associations = {\n\t}\n", nil
	case "launchctl print " + m.target():
		m.looks++
		m.asked()
		if m.leaving > 0 && !m.never {
			if m.leaving--; m.leaving == 0 {
				m.loaded, m.pid = false, 0
			}
		}
		if !m.loaded {
			return "", errors.New("Could not find service in domain")
		}
		return m.print(), nil
	case "ps -o etime= -p " + strconv.Itoa(m.pid):
		return "   2-03:04:05", nil
	case "dscl . -list /Users UniqueID", "dscl . -list /Groups PrimaryGroupID":
		out := ""
		for path, record := range m.records {
			if n, ok := record[args[3]]; ok && strings.HasPrefix(path, args[2]+"/") {
				out += strings.TrimPrefix(path, args[2]+"/") + "       " + n + "\n"
			}
		}
		return out, nil
	}
	m.calls = append(m.calls, line)
	if m.fail != "" && strings.HasPrefix(line, m.fail) {
		return "", errors.New("it does not work")
	}
	switch {
	case line == "launchctl enable "+m.target():
		m.turned = "enabled"
	case line == "launchctl bootout "+m.target():
		if m.leaving = m.slow; m.slow == 0 && !m.never {
			m.loaded, m.pid = false, 0
			return "", nil
		}
		return "", errors.New("Boot-out failed: 36: Operation now in progress")
	case line == "launchctl bootstrap "+domain+" "+m.s.File:
		if m.refuse > 0 || m.loaded || m.turned == "disabled" || m.turned == "true" {
			m.refuse--
			return "", errors.New("Bootstrap failed: 5: Input/output error")
		}
		m.took = m.read(m.s.File)
		m.loaded, m.sub, m.looks = true, "", 0
		m.pid = 100 + 100*(m.starts+1)
		m.starts++
		m.program = m.read(m.s.Program)
	case strings.HasPrefix(line, "dscl . -create /"):
		if m.flaky > 0 {
			m.flaky--
			return "", errors.New("eNotYetImplemented")
		}
		if m.records[args[2]] == nil {
			m.records[args[2]] = map[string]string{}
		}
		if len(args) == 5 {
			m.records[args[2]][args[3]] = args[4]
		}
	default:
		m.t.Errorf("unexpected command: %s", line)
	}
	return "", nil
}

// print is what a real launchd says, shortened. Other things in it have a state too.
func (m *mac) print() string {
	state, pid := "running", "\tpid = "+strconv.Itoa(m.pid)+"\n"
	if m.sub != "" || m.pid == 0 {
		state, pid = m.idle, ""
	}
	out := m.target() + " = {\n\tactive count = 1\n\tpath = " + m.s.File + "\n\ttype = LaunchDaemon\n\tstate = " + state +
		"\n\n\tprogram = " + m.s.Program + "\n\targuments = {\n\t\t" + m.s.Program + "\n\t\tserve\n\t}\n\n\tinherited environment = {\n\t\tSHELL => " + m.shell +
		"\n\t}\n\n\tenvironment = {\n\t\tFIPNI_DATA => " + m.s.Data + "\n\t\tXPC_SERVICE_NAME => " + Label +
		"\n\t}\n\n\truns = 1\n" + pid + "\tlast exit code = (never exited)\n\n\tresource coalition = {\n\t\tID = 1234\n\t\tstate = active\n\t\tpid = 77\n\t}\n}\n"
	if m.spaces {
		out = strings.ReplaceAll(out, "\t", "    ")
	}
	return out
}

const bootstrap, bootout = "launchctl bootstrap", "launchctl bootout"

// took and dropped are the calls that start and stop the service.
func (m *mac) takes() string { return bootstrap + " " + m.l.domain() + " " + m.s.File }
func (m *mac) drops() string { return bootout + " " + m.target() }

func TestMacInstall(t *testing.T) {
	m := newMac(t, true)
	done, err := m.install("")
	if err != nil || !done.New || done.Same || !slices.Equal(done.Listens, m.at) {
		t.Fatalf("%+v, %v", done, err)
	}
	m.did("install", "dscl . -create /Groups/fipni", "dscl . -create /Groups/fipni PrimaryGroupID 499", "dscl . -create /Users/fipni",
		"dscl . -create /Users/fipni RealName Fipni", "dscl . -create /Users/fipni Password *", "dscl . -create /Users/fipni UserShell /usr/bin/false",
		"dscl . -create /Users/fipni IsHidden 1", "dscl . -create /Users/fipni NFSHomeDirectory "+m.s.Home, "dscl . -create /Users/fipni PrimaryGroupID 499",
		"dscl . -create /Users/fipni UniqueID 499", m.takes())
	m.told("install", "service_user_made", "service_program_put", "service_file_put", "service_starting")
	for name, want := range map[string]fs.FileMode{m.s.Top: fs.ModeDir | 0o755, m.s.Program: 0o755, m.s.File: 0o644, m.s.Home: fs.ModeDir | 0o700, m.s.Log: 0o600} {
		if info, err := os.Stat(name); err != nil || info.Mode() != want {
			t.Errorf("%s: %v, %v, want %v", name, info, err, want)
		}
	}
	if m.read(m.s.Program) != "program 1" || m.took != m.s.text("en") {
		t.Error("the program or the service file is not what it should be")
	}
	if m.there(m.s.Data) {
		t.Error("the administrator made something in the data folder: it would not belong to Fipni")
	}
	if left, _ := filepath.Glob(filepath.Join(m.s.Top, ".fipni-*")); left != nil || m.there(m.s.unfinished()) {
		t.Errorf("something was left behind: %q", left)
	}

	// For one person nothing is made but the program, the service file and the log.
	m = newMac(t, false)
	if _, err := m.install(""); err != nil {
		t.Fatal(err)
	}
	m.did("just me", m.takes())
	m.told("just me", "service_program_put", "service_file_put", "service_starting")
	if info, err := os.Stat(m.s.Log); err != nil || info.Mode() != 0o600 {
		t.Errorf("the log: %v, %v", info, err)
	}
	if !strings.HasPrefix(m.takes(), bootstrap+" gui/"+strconv.Itoa(os.Getuid())+" ") {
		t.Errorf("a person's own service belongs to their login: %s", m.takes())
	}

	// A brace in the folder's name does not hide that Fipni runs: launchd shows the name
	// in an answer that has braces of its own.
	for _, name := range []string{"my wiki {", "}", "{a}"} {
		m = newMac(t, false)
		m.s.limit = 2 * time.Second
		folder := filepath.Join(m.dir, name)
		if done, err := m.install(folder); err != nil || !slices.Equal(done.Listens, m.at) || m.s.Where().Data != folder {
			t.Errorf("a folder called %q: %+v, %v", name, done, err)
		}
	}

	// The last install was stopped right after it had made the folder, by somebody whose
	// files are closed to others. Fipni's user must get through it all the same.
	m = newMac(t, true)
	if err := os.Mkdir(m.s.Top, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.install(""); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(m.s.Top); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("a folder from the last time stays closed: %v, %v", info, err)
	}

	m = newMac(t, true)
	if _, err := m.s.Install(t.Context(), "es", "", func(string, ...any) {}); err != nil || !strings.Contains(m.took, "<string>es</string>") {
		t.Errorf("in Spanish: %v\n%s", err, m.took)
	}
}

// The user gets a number that nobody has, as a user or as a group, and a group that is
// there keeps its own.
func TestMacUser(t *testing.T) {
	number := func(m *mac) string { return m.records["/Users/fipni"]["UniqueID"] }
	m := newMac(t, true)
	m.records["/Users/one"] = map[string]string{"UniqueID": "499"}
	m.records["/Groups/two"] = map[string]string{"PrimaryGroupID": "498"}
	if _, err := m.install(""); err != nil || number(m) != "497" {
		t.Errorf("499 and 498 are taken: %q, %v", number(m), err)
	}
	m = newMac(t, true)
	m.records["/Groups/fipni"] = map[string]string{"PrimaryGroupID": "612"}
	if _, err := m.install(""); err != nil || number(m) != "499" || m.records["/Users/fipni"]["PrimaryGroupID"] != "612" || m.records["/Groups/fipni"]["PrimaryGroupID"] != "612" {
		t.Errorf("a group is there: %v, %v", m.records, err)
	}
	m = newMac(t, true)
	for n := 400; n < 500; n++ {
		m.records[fmt.Sprintf("/Users/u%d", n)] = map[string]string{"UniqueID": strconv.Itoa(n)}
	}
	if _, err := m.install(""); !isErr(err, "err_service_no_number") || len(m.calls) != 0 {
		t.Errorf("no number is free: %v, %q", err, m.calls)
	}
	m = newMac(t, true)
	m.flaky = 2
	if _, err := m.install(""); err != nil {
		t.Errorf("the list fails twice for no reason: %v", err)
	}
	// It is made, and found a moment later.
	m = newMac(t, true)
	find, asked := m.s.account, 0
	m.s.account = func(name string) (*user.User, error) {
		if u, err := find(name); u == nil || err != nil {
			return u, err
		} else if asked++; asked > 3 {
			return u, nil
		}
		return nil, nil
	}
	if _, err := m.install(""); err != nil || asked <= 3 {
		t.Errorf("the user is found only after a moment: %v, asked %d times", err, asked)
	}
	// It is made, and nobody finds it: launchd would not either.
	m = newMac(t, true)
	m.l.retry = 20 * time.Millisecond
	m.s.account = func(string) (*user.User, error) { return nil, nil }
	if _, err := m.install(""); !isErr(err, "err_service_no_user") || m.loaded {
		t.Errorf("the user is not found: %v", err)
	}
}

// Whatever stands in the way is found before anything is changed.
func TestMacRefusesFirst(t *testing.T) {
	top := func(make func(m *mac)) func(*mac) { return make }
	settings := func(text string) func(*mac) {
		return func(m *mac) {
			m.user = m.me()
			m.write(filepath.Join(m.s.Data, "config.json"), text, 0o600)
			os.Chmod(m.s.Home, 0o700)
		}
	}
	file := func(change func(text string) string) func(*mac) {
		return func(m *mac) { m.ready(); m.write(m.s.File, change(m.s.text("en")), 0o644) }
	}
	replaced := func(old, new string) func(*mac) {
		return file(func(text string) string { return strings.Replace(text, old, new, 1) })
	}
	for _, c := range []struct {
		what  string
		own   bool
		data  string
		setUp func(*mac)
		want  string
	}{
		{"a folder that a group may change", true, "", top(func(m *mac) { os.Mkdir(m.s.Top, 0o755); os.Chmod(m.s.Top, 0o775) }), "err_service_top_open"},
		{"a folder that everyone may change", true, "", top(func(m *mac) { os.Mkdir(m.s.Top, 0o755); os.Chmod(m.s.Top, 0o757) }), "err_service_top_open"},
		{"a link in the folder's place", true, "", top(func(m *mac) { os.Mkdir(m.s.Top+"2", 0o755); os.Symlink(m.s.Top+"2", m.s.Top) }), "err_service_top_open"},
		{"a file in the folder's place", true, "", top(func(m *mac) { m.write(m.s.Top, "", 0o644) }), "err_service_top_open"},
		{"a person called fipni", true, "", func(m *mac) { m.user = m.me(); m.user.HomeDir = "/Users/fipni" }, "err_service_user_taken"},
		{"the administrator called fipni", true, "", func(m *mac) { m.user = m.me(); m.user.Uid = "0" }, "err_service_user_taken"},
		{"a home folder and no user", true, "", func(m *mac) { m.write(m.s.Home+"/x", "", 0o600) }, "err_service_folder_taken"},
		{"a mistake in the settings", true, "", settings(`{"listenn":""}`), "err_service_settings"},
		{"the address is in use", true, "", func(m *mac) { m.s.free = func(string) error { return syscall.EADDRINUSE } }, "err_service_address"},
		{"the program was replaced since it was started", true, "", func(m *mac) { m.s.runs = func(int, fs.FileInfo) bool { return false } }, "err_service_other_program"},
		{"one under its own user is there", false, "", func(m *mac) { m.write(m.s.own, "", 0o644) }, "err_service_own_there"},
		{"nobody is logged in", false, "", func(m *mac) { m.session = false }, "err_service_no_login"},
		{"a line break in the folder's name", false, "/a\nb", func(*mac) {}, "err_service_folder_name"},
		{"a folder's name that XML cannot hold", false, "/a\uffffb", func(*mac) {}, "err_service_folder_name"},
		{"another folder than the one it has", false, "/another", func(m *mac) { m.ready() }, "err_service_other_data"},

		{"a service file with a mistake", true, "", replaced("</array>", ""), "err_service_file_wrong"},
		{"a service file with two names alike", true, "", replaced("<key>Umask</key>", "<key>Label</key><string>x</string><key>Umask</key>"), "err_service_file_wrong"},
		{"a service file that is none", true, "", file(func(string) string { return "bplist00" }), "err_service_file_wrong"},
		{"an empty service file", true, "", file(func(string) string { return "" }), "err_service_file_wrong"},
		{"a service file for another service", true, "", replaced(Label+"</string>", "com.example.other</string>"), "err_service_file_label"},
		{"a service file that others may change", true, "", func(m *mac) { m.ready(); os.Chmod(m.s.File, 0o666) }, "err_service_file_open"},
		{"a service file that its owner may run", true, "", func(m *mac) { m.ready(); os.Chmod(m.s.File, 0o744) }, "err_service_file_open"},
		{"a service file that a group may run", true, "", func(m *mac) { m.ready(); os.Chmod(m.s.File, 0o654) }, "err_service_file_open"},
		{"a service file that everyone may run", false, "", func(m *mac) { m.ready(); os.Chmod(m.s.File, 0o645) }, "err_service_file_open"},
		{"a service file of another group than the administrator's", true, "", func(m *mac) {
			m.ready()
			m.l.root = true
			if err := os.Chown(m.s.File, -1, os.Getgid()); err != nil { // a Mac gives a file its folder's group
				t.Fatal(err)
			}
		}, "err_service_file_open"},
		{"a link in the service file's place", true, "", func(m *mac) { m.ready(); os.Rename(m.s.File, m.dir+"/x"); os.Symlink(m.dir+"/x", m.s.File) }, "err_not_ordinary_file"},
	} {
		m := newMac(t, c.own)
		c.setUp(m)
		pid := m.pid
		before := m.files()
		if _, err := m.install(c.data); !isErr(err, c.want) {
			t.Errorf("%s: %v, want %s", c.what, err, c.want)
		}
		m.did(c.what)
		m.told(c.what)
		if after := m.files(); !slices.Equal(before, after) {
			t.Errorf("%s: files changed from\n  %q to\n  %q", c.what, before, after)
		}
		// What is wrong with an installed one stops a restart too, and not Fipni.
		if pid != 0 && c.data == "" {
			if _, err := m.s.Restart(t.Context()); !isErr(err, c.want) {
				t.Errorf("%s: a restart: %v, want %s", c.what, err, c.want)
			}
			m.did(c.what + ", a restart")
			if m.pid != pid || !m.loaded {
				t.Errorf("%s: Fipni was stopped", c.what)
			}
		}
	}
}

// What launchd takes is not refused: a file that only its owner may read, and for a
// person's own service one of any group.
func TestMacTakesItsServiceFile(t *testing.T) {
	for _, own := range []bool{true, false} {
		m := installedMac(t, own)
		m.l.root = !own
		for _, mode := range []fs.FileMode{0o644, 0o600, 0o444, 0o400} {
			if err := os.Chmod(m.s.File, mode); err != nil {
				t.Fatal(err)
			}
			if err := m.l.check(); err != nil {
				t.Errorf("own user: %v, %v: %v", own, mode, err)
			}
		}
	}
}

func TestMacInstallAgain(t *testing.T) {
	changed := func(text string) string {
		return strings.Replace(text, "<integer>75</integer>", "<integer>90</integer>", 1)
	}
	for _, c := range []struct {
		what   string
		change func(*mac)
		same   bool
		calls  func(*mac) []string
		said   []string
	}{
		{"nothing is new", func(*mac) {}, true, nil, nil},
		{"a newer program", func(m *mac) { m.write(m.s.self, "program 2", 0o755) }, false,
			func(m *mac) []string { return []string{m.drops(), m.takes()} }, []string{"service_program_put", "service_starting"}},
		{"the newer program is there, and the old one runs", func(m *mac) { m.write(m.s.self, "program 2", 0o755); m.write(m.s.Program, "program 2", 0o755) }, false,
			func(m *mac) []string { return []string{m.drops(), m.takes()} }, []string{"service_starting"}},
		{"it was stopped", func(m *mac) { m.loaded, m.pid = false, 0 }, false,
			func(m *mac) []string { return []string{m.takes()} }, []string{"service_starting"}},
		{"it was turned off", func(m *mac) { m.turned = "disabled" }, false,
			func(m *mac) []string { return []string{"launchctl enable " + m.target(), m.drops(), m.takes()} }, []string{"service_starting"}},
		{"it was turned off, on an older Mac", func(m *mac) { m.turned = "true" }, false,
			func(m *mac) []string { return []string{"launchctl enable " + m.target(), m.drops(), m.takes()} }, []string{"service_starting"}},
		{"the service file was deleted", func(m *mac) { os.Remove(m.s.File) }, false,
			func(m *mac) []string { return []string{m.drops(), m.takes()} }, []string{"service_file_put", "service_starting"}},
		{"lines of the person's", func(m *mac) { m.write(m.s.File, changed(m.s.text("en")), 0o644) }, true, nil, []string{"service_file_kept"}},
		{"lines of the person's, and a newer program", func(m *mac) {
			m.write(m.s.File, changed(m.s.text("en")), 0o644)
			m.write(m.s.self, "program 2", 0o755)
		}, false, func(m *mac) []string { return []string{m.drops(), m.takes()} }, []string{"service_program_put", "service_file_kept", "service_starting"}},
		{"its folder was opened to others", func(m *mac) { os.Chmod(m.s.Home, 0o755) }, false,
			func(m *mac) []string { return []string{m.drops(), m.takes()} }, []string{"service_starting"}},
	} {
		m := installedMac(t, true)
		c.change(m)
		var file string
		if m.there(m.s.File) {
			file = m.read(m.s.File)
		}
		done, err := m.install("")
		if err != nil || done.Same != c.same || !slices.Equal(done.Listens, m.at) {
			t.Errorf("%s: %+v, %v", c.what, done, err)
		}
		m.told(c.what, c.said...)
		var calls []string
		if c.calls != nil {
			calls = c.calls(m)
		}
		m.did(c.what, calls...)
		if file != "" && m.read(m.s.File) != file {
			t.Errorf("%s: the service file was changed", c.what)
		}
		if !c.same && (m.program != m.read(m.s.self) || m.took != m.read(m.s.File)) {
			t.Errorf("%s: not the newer program, or not the file that is there", c.what)
		}
		if info, err := os.Stat(m.s.Home); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: its folder: %v, %v", c.what, info, err)
		}
	}
}

// An install that is stopped halfway, at any step, goes on with the same command.
func TestMacInstallGoesOnAfterAFailure(t *testing.T) {
	all := newMac(t, true)
	all.slow = 1
	if _, err := all.install(""); err != nil {
		t.Fatal(err)
	}
	for _, step := range slices.Clone(all.calls) {
		step = strings.ReplaceAll(step, all.dir, "")
		if cut := strings.Index(step, " /Fipni/home"); cut >= 0 {
			step = step[:cut]
		}
		step = strings.TrimSuffix(step, " /LaunchDaemons/"+Label+".plist")
		m := newMac(t, true)
		m.l.retry = 20 * time.Millisecond
		m.fail = step
		if _, err := m.install(""); err == nil || m.pid != 0 {
			t.Errorf("%s did not work, and nobody was told: %v", step, err)
		}
		m.fail = ""
		if done, err := m.install(""); err != nil || !done.New || done.Same || m.pid == 0 || m.records["/Users/fipni"]["UniqueID"] == "" {
			t.Errorf("after %s: %+v, %v", step, done, err)
		}
		if done, err := m.install(""); err != nil || done.New || !done.Same {
			t.Errorf("after %s, a third time: %+v, %v", step, done, err)
		}
	}
	if len(all.calls) < 10 {
		t.Errorf("only %d steps were tried", len(all.calls))
	}
}

func TestMacRestart(t *testing.T) {
	m := newMac(t, true)
	if _, err := m.s.Restart(t.Context()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	m.did("not installed")

	m = installedMac(t, true)
	pid := m.pid
	if at, err := m.s.Restart(t.Context()); err != nil || !slices.Equal(at, m.at) || m.pid == pid {
		t.Errorf("%q, %v, process %d", at, err, m.pid)
	}
	m.did("restart", m.drops(), m.takes())

	// It finishes a request first. launchd calls that an error, and refuses the next
	// one for a moment.
	m = installedMac(t, true)
	m.slow, m.refuse = 20, 3
	if _, err := m.s.Restart(t.Context()); err != nil || m.pid == 0 {
		t.Errorf("one that takes a while to stop: %v", err)
	}
	m.did("one that takes a while to stop", m.drops(), m.takes(), m.takes(), m.takes(), m.takes())

	// One that does not stop is not started a second time.
	m = installedMac(t, true)
	m.never, m.l.leave = true, 20*time.Millisecond
	if _, err := m.s.Restart(t.Context()); err == nil || !strings.Contains(err.Error(), "36") {
		t.Errorf("it does not stop: %v", err)
	}
	m.did("it does not stop", m.drops())

	// It is not started, and somebody is told.
	m = installedMac(t, true)
	m.refuse, m.l.retry = 1000, 20*time.Millisecond
	if _, err := m.s.Restart(t.Context()); err == nil || !strings.Contains(err.Error(), "Bootstrap failed") {
		t.Errorf("launchd does not take it: %v", err)
	}

	// Turned off, it could be stopped and then not started.
	for _, turn := range []func(m *mac){
		func(m *mac) { m.turned = "disabled" },
		func(m *mac) {
			m.write(m.s.File, strings.Replace(m.s.text("en"), "<key>Umask</key>", "<key>Disabled</key><true/><key>Umask</key>", 1), 0o644)
		},
	} {
		m = installedMac(t, true)
		turn(m)
		pid = m.pid
		if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_turned_off") || m.pid != pid {
			t.Errorf("turned off: %v, process %d", err, m.pid)
		}
		m.did("turned off")
		if state, err := m.s.State(t.Context()); err != nil || state.Starts != Never || state.Is != Running {
			t.Errorf("turned off: %+v, %v", state, err)
		}
	}
	// The list counts for more than the file, where it says something.
	m.turned = "enabled"
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Errorf("turned on again: %v", err)
	}

	// Settings that Fipni would refuse do not stop one that runs well, with lines of
	// the person's in the service file or without.
	for _, line := range []string{"", "<key>Nice</key><integer>5</integer>"} {
		m = installedMac(t, true)
		m.write(m.s.File, strings.Replace(m.s.text("en"), "<key>Umask</key>", line+"<key>Umask</key>", 1), 0o644)
		m.write(filepath.Join(m.s.Data, "config.json"), `{"listenn":""}`, 0o600)
		if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_settings") {
			t.Errorf("a mistake in the settings: %v", err)
		}
		m.did("a mistake in the settings")
	}
}

// The folder with the program and the messages is the administrator's alone at a
// restart too, not only when it is made.
func TestMacStop(t *testing.T) {
	for _, own := range []bool{true, false} {
		m := installedMac(t, own)
		m.slow = 3
		if err := m.s.Stop(t.Context()); err != nil || m.pid != 0 || m.loaded || !m.there(m.s.File) {
			t.Errorf("%v, process %d, launchd has it: %v", err, m.pid, m.loaded)
		}
		m.did("stop", m.drops())
		m.calls = nil
		if state, err := m.s.State(t.Context()); err != nil || !state.Installed || state.Is != Stopped || state.Starts == Never {
			t.Errorf("%+v, %v", state, err)
		}
		if err := m.s.Stop(t.Context()); err != nil {
			t.Errorf("once more: %v", err)
		}
		m.did("once more")
		if _, err := m.s.Restart(t.Context()); err != nil || m.pid == 0 {
			t.Errorf("turned on again: %v", err)
		}
	}
}

func TestMacRestartLooksAtItsFolder(t *testing.T) {
	for what, change := range map[string]func(m *mac){
		"a group may change it":  func(m *mac) { os.Chmod(m.s.Top, 0o775) },
		"everyone may change it": func(m *mac) { os.Chmod(m.s.Top, 0o757) },
		"it is a link":           func(m *mac) { os.Rename(m.s.Top, m.s.Top+"2"); os.Symlink(m.s.Top+"2", m.s.Top) },
	} {
		m := installedMac(t, true)
		change(m)
		os.Remove(m.s.Log)
		pid := m.pid
		if _, err := m.s.Restart(t.Context()); !isErr(err, "err_service_top_open") || m.pid != pid || m.there(m.s.Log) {
			t.Errorf("%s: %v, process %d", what, err, m.pid)
		}
		m.did(what)
	}
}

// Between the old Fipni and the next there is none. Ctrl+C there must not leave it so.
func TestMacRestartIsNotLeftHalfway(t *testing.T) {
	stopped := 0
	// Ctrl+C at each moment, until a restart is over before it comes. How many moments
	// there are is not the same each time: on a busy computer there are fewer.
	for look := 1; ; look++ {
		if look > 200 {
			t.Fatal("a restart never comes to its end")
		}
		m := installedMac(t, true)
		ctx, cancel := context.WithCancel(t.Context())
		m.slow, m.refuse = 5, 1
		looks := 0
		m.asked = func() {
			if looks++; looks == look {
				cancel()
			}
		}
		_, err := m.s.Restart(ctx)
		if ctx.Err() == nil {
			cancel()
			if err != nil {
				t.Errorf("without Ctrl+C: %v", err)
			}
			break
		}
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Ctrl+C at look %d: %v", look, err)
		}
		// The Mac goes on by itself: a Fipni that was told to stop does so.
		for m.leaving > 0 {
			_, _ = m.run(t.Context(), "launchctl", "print", m.target())
		}
		if !m.loaded || m.pid == 0 {
			t.Errorf("Ctrl+C at look %d: Fipni was stopped, and not started again", look)
		}
		if slices.Contains(m.calls, m.drops()) {
			stopped++
		}
	}
	if stopped < 5 {
		t.Errorf("only %d of them came after Fipni was told to stop", stopped)
	}
	// Before that, it means what it says.
	m := installedMac(t, true)
	pid := m.pid
	ctx, cancel := context.WithCancel(t.Context())
	m.s.account = func(string) (*user.User, error) { cancel(); return m.me(), nil } // asked for just before
	if _, err := m.s.Restart(ctx); !errors.Is(err, context.Canceled) || m.pid != pid {
		t.Errorf("Ctrl+C before anything was stopped: %v, process %d", err, m.pid)
	}
	m.did("Ctrl+C before anything was stopped")
}

// launchd says that it took a service, not that it runs.
func TestMacStartedIsNotRunning(t *testing.T) {
	for _, c := range []struct {
		what  string
		setUp func(m *mac)
		want  error
	}{
		{"it stops at once", func(m *mac) { m.asked = func() { m.sub = "gone" } }, ErrStopped},
		{"it stops after a while", func(m *mac) {
			m.at = nil
			m.asked = func() {
				if m.looks > 3 {
					m.sub = "gone"
				}
			}
		}, ErrStopped},
		{"it was started again in between", func(m *mac) {
			m.at = nil
			m.asked = func() {
				if m.looks == 3 {
					m.pid++
				}
			}
		}, ErrStopped},
		{"it never takes connections", func(m *mac) { m.at = nil; m.s.limit = 30 * time.Millisecond }, ErrSlow},
		{"launchd takes its time", func(m *mac) {
			m.s.grace = 5 * time.Second
			m.idle = "not running"
			m.asked = func() {
				m.sub = ""
				if m.looks < 5 {
					m.sub = "not yet"
				}
			}
		}, nil},
		{"launchd never starts it", func(m *mac) { m.s.grace = 20 * time.Millisecond; m.asked = func() { m.sub = "not yet" } }, ErrStopped},
		{"it stops, and launchd may take its time", func(m *mac) {
			m.s.grace, m.s.limit = time.Minute, time.Minute
			m.at = nil
			m.asked = func() {
				if m.looks > 2 {
					m.sub = "gone"
				}
			}
		}, ErrStopped},
	} {
		m := installedMac(t, true)
		c.setUp(m)
		if _, err := m.s.Restart(t.Context()); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.what, err, c.want)
		}
	}
}

func TestMacUninstall(t *testing.T) {
	for _, own := range []bool{true, false} {
		m := installedMac(t, own)
		m.write(filepath.Join(m.s.Data, "pages", "a.md"), "a page", 0o600)
		m.slow = 5
		if kept, err := m.s.Uninstall(t.Context()); err != nil || kept != "" {
			t.Errorf("%q, %v", kept, err)
		}
		m.did("uninstall", m.drops())
		if m.there(m.s.File) || m.pid != 0 || m.loaded {
			t.Error("the service is still there")
		}
		if m.read(filepath.Join(m.s.Data, "pages", "a.md")) != "a page" || m.read(m.s.Program) != "program 1" || !m.there(m.s.Log) {
			t.Error("more than the service was removed")
		}
		m.calls = nil
		if _, err := m.s.Uninstall(t.Context()); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("a second time: %v", err)
		}
		m.did("a second time")
		if done, err := m.install(""); err != nil || !done.New {
			t.Errorf("installed again: %+v, %v", done, err)
		}

		// The folder with the service files is launchd's to read. What is kept is not
		// left in it.
		for what, file := range map[string]string{
			"lines of the person's": strings.Replace(m.s.text("en"), "<integer>75<", "<integer>80<", 1),
			"a mistake":             "<plist>",
		} {
			m = installedMac(t, own)
			m.write(m.s.File, file, 0o644)
			kept, err := m.s.Uninstall(t.Context())
			if err != nil || m.there(m.s.File) || filepath.Dir(kept) != filepath.Dir(m.s.Log) || m.read(kept) != file {
				t.Errorf("%s: %q, %v", what, kept, err)
			}
			if left, _ := os.ReadDir(filepath.Dir(m.s.File)); len(left) != 0 {
				t.Errorf("%s: left for launchd to find: %v", what, left)
			}
		}
	}

	// The service file was deleted, or is a link to nothing. launchd still has the service.
	for _, own := range []bool{true, false} {
		m := installedMac(t, own)
		os.Remove(m.s.File)
		if state, err := m.s.State(t.Context()); err != nil || !state.Installed || !state.NoFile || state.Is != Running {
			t.Errorf("a deleted file: %+v, %v", state, err)
		}
		if kept, err := m.s.Uninstall(t.Context()); err != nil || kept != "" || m.loaded || m.pid != 0 {
			t.Errorf("a deleted file: %q, %v; process %d", kept, err, m.pid)
		}
		m.did("a deleted file", m.drops())
		if _, err := m.s.Uninstall(t.Context()); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("a deleted file, a second time: %v", err)
		}
		m = installedMac(t, own)
		os.Remove(m.s.File)
		os.Symlink("/nowhere/x", m.s.File)
		if kept, err := m.s.Uninstall(t.Context()); err != nil || !m.there(kept) || m.there(m.s.File) || m.loaded {
			t.Errorf("a link to nothing: %q, %v; process %d", kept, err, m.pid)
		}

		// So was the folder that a changed one is kept in.
		m = installedMac(t, own)
		m.write(m.s.File, "<plist>", 0o644)
		folder := filepath.Dir(m.s.Log)
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
		if kept, err := m.s.Uninstall(t.Context()); err != nil || filepath.Dir(kept) != folder || m.read(kept) != "<plist>" || m.there(m.s.File) || m.loaded {
			t.Errorf("no folder to keep it in: %q, %v; process %d", kept, err, m.pid)
		}
		// And it cannot be made again. Then Fipni goes on.
		m = installedMac(t, own)
		m.write(m.s.File, "<plist>", 0o644)
		if err := os.RemoveAll(filepath.Dir(m.s.Log)); err != nil {
			t.Fatal(err)
		}
		m.write(filepath.Dir(m.s.Log), "", 0o600)
		if kept, err := m.s.Uninstall(t.Context()); err == nil || kept != "" || !m.there(m.s.File) || !m.loaded {
			t.Errorf("a file in the folder's place: %q, %v; process %d", kept, err, m.pid)
		}
		m.did("a file in the folder's place")
	}

	// The file goes only once Fipni has stopped.
	m := installedMac(t, true)
	m.never, m.l.leave = true, 20*time.Millisecond
	if _, err := m.s.Uninstall(t.Context()); err == nil || !m.there(m.s.File) {
		t.Errorf("it does not stop: %v", err)
	}
	m = installedMac(t, true)
	ctx, cancel := context.WithCancel(t.Context())
	m.slow = 5
	m.asked = func() {
		if m.leaving == 3 {
			cancel()
		}
	}
	if _, err := m.s.Uninstall(ctx); !errors.Is(err, context.Canceled) || !m.there(m.s.File) {
		t.Errorf("Ctrl+C while it stops: %v", err)
	}
	if _, err := m.s.Uninstall(t.Context()); err != nil || m.there(m.s.File) {
		t.Errorf("and once more: %v", err)
	}
}

func TestMacState(t *testing.T) {
	for _, c := range []struct {
		what   string
		own    bool
		setUp  func(m *mac)
		is     string
		starts string
	}{
		{"it runs", true, func(*mac) {}, Running, WithComputer},
		{"it runs, as a person's own", false, func(*mac) {}, Running, AtLogin},
		{"it was dropped", true, func(m *mac) { m.loaded, m.pid = false, 0 }, Stopped, WithComputer},
		{"it waits for the next try", true, func(m *mac) { m.sub = "gone" }, Retrying, WithComputer},
		{"it does not run", true, func(m *mac) { m.sub, m.idle = "gone", "not running" }, Stopped, WithComputer},
		{"it was turned off", true, func(m *mac) { m.turned = "disabled" }, Running, Never},
		{"its file was deleted", true, func(m *mac) { os.Remove(m.s.File) }, Running, Never},
		{"a variable that ends as a block begins", false, func(m *mac) { m.shell = "a = {" }, Running, AtLogin},
		{"a variable that is the end of a block", false, func(m *mac) { m.shell = "\n}" }, Running, AtLogin},
		{"a variable like a line about the process", false, func(m *mac) { m.shell = "x\n\t\tpid = 5" }, Running, AtLogin},
		{"launchd writes spaces", true, func(m *mac) { m.spaces = true }, Running, WithComputer},
		{"launchd writes spaces, and it does not run", true, func(m *mac) { m.spaces, m.sub = true, "gone" }, Retrying, WithComputer},
	} {
		m := installedMac(t, c.own)
		c.setUp(m)
		state, err := m.s.State(t.Context())
		if err != nil || !state.Installed || state.Is != c.is || state.Starts != c.starts {
			t.Errorf("%s: %+v, %v", c.what, state, err)
		}
		ran := time.Since(state.Since).Round(time.Minute)
		if c.is == Running && ran != 51*time.Hour+4*time.Minute || c.is != Running && !state.Since.IsZero() {
			t.Errorf("%s: since %v", c.what, state.Since)
		}
		m.did(c.what)
	}
	for _, own := range []bool{true, false} {
		m := newMac(t, own)
		m.session = own // for a person's own one, the file says enough
		if state, err := m.s.State(t.Context()); err != nil || state.Installed || state.Is != Stopped || state.Starts != Never {
			t.Errorf("not installed: %+v, %v", state, err)
		}
	}
	// A question that Ctrl+C cut off has no answer. It is not a "no".
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if there, _, _, err := installedMac(t, true).l.job(ended); err == nil {
		t.Errorf("nobody was asked, and the answer is %v", there)
	}
	if state, err := newMac(t, false).s.State(ended); err == nil {
		t.Errorf("nobody was asked about a person's own, and the answer is %+v", state)
	}
	m := installedMac(t, false)
	m.session = false
	if _, err := m.s.State(t.Context()); !isErr(err, "err_service_no_login") {
		t.Errorf("nobody is logged in: %v", err)
	}
}

// The service files name the places and the user that the code uses.
func TestMacServiceFiles(t *testing.T) {
	own := &launchd{base: &base{Places: macOwn()}}
	if own.text("en") != macOwnText {
		t.Errorf("the file for Fipni's own user names other places than the code:\n%s", own.text("en"))
	}
	file, err := plist(macOwnText)
	number := func(n string) any { return [2]string{"integer", n} }
	want := map[string]any{"Label": Label, "UserName": Name, "GroupName": Name, "ProgramArguments": []any{macProgram, "serve"},
		"EnvironmentVariables": map[string]any{"FIPNI_DATA": macHome + "/.fipni", "FIPNI_LANG": "en"}, "KeepAlive": true,
		"ExitTimeOut": number("75"), "Umask": number("63"), "StandardOutPath": macLog, "StandardErrorPath": macLog}
	if err != nil || !reflect.DeepEqual(file, want) {
		t.Errorf("%v\n%v, want\n%v", err, file, want)
	}
	if 0o077 != 63 {
		t.Error("the umask is another number")
	}

	mine := &launchd{base: &base{Places: macMine("/Users/a b")}}
	delete(want, "UserName")
	delete(want, "GroupName")
	want["ProgramArguments"] = []any{"/Users/a b/.local/bin/fipni", "serve"}
	want["StandardOutPath"], want["StandardErrorPath"] = "/Users/a b/Library/Logs/fipni.log", "/Users/a b/Library/Logs/fipni.log"
	for _, name := range []string{"/Users/a b/.fipni", `/Volumes/<my> & "wiki's" %h $X \ ñ`, "/@LOG@", "/]]>", "/--", "/ x "} {
		mine.Data = name
		want["EnvironmentVariables"] = map[string]any{"FIPNI_DATA": name, "FIPNI_LANG": "es"}
		if file, err := plist(mine.text("es")); err != nil || !reflect.DeepEqual(file, want) {
			t.Errorf("%q: %v\n%v, want\n%v", name, err, file, want)
		}
		if got := mine.folder(mine.text("es")); got != name {
			t.Errorf("the folder %q is read back as %q", name, got)
		}
	}
}

// What a person changes in the file is kept and counts as a change, except what was
// chosen when it was written. The data folder is known unless the file moves it.
func TestMacChanges(t *testing.T) {
	with := func(line string) func(string) string {
		return func(text string) string { return strings.Replace(text, "<key>Umask</key>", line+"<key>Umask</key>", 1) }
	}
	swap := func(old, new string) func(string) string {
		return func(text string) string {
			if !strings.Contains(text, old) {
				t.Errorf("no %q in the file", old)
			}
			return strings.Replace(text, old, new, 1)
		}
	}
	const usual = "usual"
	for _, c := range []struct {
		what    string
		own     bool
		change  func(string) string
		changed bool
		folder  string
	}{
		{"nothing", true, func(text string) string { return text }, false, usual},
		{"another language", true, swap("<string>en</string>", "<string>es</string>"), false, usual},
		{"a comment, and other spaces", true, swap("<key>Umask</key>\n\t", "<!-- mine -->\n\n<key>Umask</key>"), false, usual},
		{"a line more", true, with("<key>Nice</key><integer>5</integer>"), true, usual},
		{"a variable more", true, swap("<key>FIPNI_LANG</key>", "<key>TZ</key><string>UTC</string><key>FIPNI_LANG</key>"), true, usual},
		{"a longer stop", true, swap("<integer>75</integer>", "<integer>90</integer>"), true, usual},
		{"another folder", true, swap("/home/.fipni</string>", "/else</string>"), true, "else"},
		{"another folder, as a person's own", false, swap("/.fipni</string>", "/else</string>"), false, "else"},
		{"a folder that is not named from the top", true, swap("<key>FIPNI_DATA</key>\n\t\t<string>", "<key>FIPNI_DATA</key><string>."), true, ""},
		{"a folder that is not named from the top, as a person's own", false, swap("<key>FIPNI_DATA</key>\n\t\t<string>", "<key>FIPNI_DATA</key><string>."), false, ""},
		{"another user", true, swap("<string>fipni</string>", "<string>me</string>"), true, ""},
		{"no user", true, swap("<key>UserName</key>\n\t<string>fipni</string>", ""), true, ""},
		{"a user, as a person's own", false, with("<key>UserName</key><string>me</string>"), true, usual},
		{"no folder", true, swap("<key>FIPNI_DATA</key>", "<key>OTHER</key>"), true, ""},
		{"an option", true, swap("<string>serve</string>", "<string>serve</string><string>--data=/x</string>"), true, ""},
		{"another program", true, with("<key>Program</key><string>/usr/bin/env</string>"), true, ""},
		{"a mistake", true, func(string) string { return "<plist" }, true, ""},
	} {
		m := newMac(t, c.own)
		text := c.change(m.s.text("en"))
		m.write(m.s.File, text, 0o644)
		if got := m.s.changed(text); got != c.changed {
			t.Errorf("%s: counts as a change: %v", c.what, got)
		}
		got := m.s.Where().Data
		if c.folder == usual && got != m.s.Data || c.folder == "else" && (got == m.s.Data || filepath.Base(got) != "else") || c.folder == "" && got != "" {
			t.Errorf("%s: the data folder is %q, want %q", c.what, got, c.folder)
		}
	}
}

func TestPlist(t *testing.T) {
	const good = `<plist version="1.0"><dict><key>a</key><array><string>x</string><false/></array><key>b</key><dict/></dict></plist>`
	if got, err := plist(good); err != nil || !reflect.DeepEqual(got, map[string]any{"a": []any{"x", false}, "b": map[string]any{}}) {
		t.Errorf("%v, %v", got, err)
	}
	for _, bad := range []string{"", "x", "<plist/>", "<plist><dict/>", "<dict/>", "<plist><array/></plist>", "<plist><dict/><dict/></plist>",
		"<plist><dict><key>a</key></dict></plist>", "<plist><dict><string>a</string><string>b</string></dict></plist>",
		"<plist><dict><key>a</key><true/><key>a</key><false/></dict></plist>", "<plist><dict><key>a</key><dict><key>b</key></dict></dict></plist>",
		"<plist><dict><key>a</key><array><dict><key>b</key></dict></array></dict></plist>", good + good, good + "<", "<plist><!-- a -- b --><dict/></plist>",
		"<plist><dict><key>a</key><int>1</int></dict></plist>", "<plist><dict><key>a</key><integer>7x</integer></dict></plist>",
		"<plist><dict><key>a</key><string>x<b/></string></dict></plist>", "<plist><dict><key>a<b/></key><true/></dict></plist>"} {
		if got, err := plist(bad); err == nil {
			t.Errorf("%q is taken for %v", bad, got)
		}
	}
}

// The file for the messages is one that only Fipni's user reads, and never somebody
// else's in its place. What is shown is what came since the start.
func TestMacMessages(t *testing.T) {
	m := installedMac(t, true)
	m.write(m.s.Log, "from before\n", 0o644)
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(m.s.Log); err != nil || info.Mode() != 0o600 {
		t.Errorf("a file that was open to others stays so: %v, %v", info, err)
	}

	m = installedMac(t, true)
	m.write(m.s.Log, "from before\n", 0o644)
	m.asked = func() {
		if m.starts == 2 && m.looks == 1 {
			m.write(m.s.Log, m.read(m.s.Log)+"one\n\n  two\n", 0o600)
		}
	}
	if _, err := m.s.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := m.s.Messages(t.Context(), time.Time{}); !slices.Equal(got, []string{"one", "  two"}) {
		t.Errorf("%q", got)
	}
	m.write(m.s.Log, "new\n", 0o600) // Fipni has emptied it
	if got := m.s.Messages(t.Context(), time.Time{}); !slices.Equal(got, []string{"new"}) {
		t.Errorf("emptied: %q", got)
	}
	long := strings.Repeat("a line of a long file\n", 100_000)
	m.write(m.s.Log, long+"last\n", 0o600)
	if got := m.s.Messages(t.Context(), time.Time{}); len(got) != 15 || got[14] != "last" {
		t.Errorf("a long file: %d lines, %q", len(got), got)
	}
	os.Remove(m.s.Log)
	if got := m.s.Messages(t.Context(), time.Time{}); got != nil {
		t.Errorf("no file: %q", got)
	}
	if _, err := m.s.Restart(t.Context()); err != nil || !m.there(m.s.Log) {
		t.Errorf("a file that was deleted is not made again: %v", err)
	}

	for what, put := range map[string]func(name string){
		"a link": func(name string) { m.write(name+".other", "theirs", 0o644); os.Symlink(name+".other", name) },
		"a pipe": func(name string) { syscall.Mkfifo(name, 0o600) },
		"a pipe that somebody reads": func(name string) {
			syscall.Mkfifo(name, 0o600)
			f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
		},
		"a folder": func(name string) {
			os.Mkdir(name, 0o700)
		},
	} {
		os.Remove(m.s.Log)
		put(m.s.Log)
		pid := m.pid
		ended := make(chan error, 1)
		go func() { _, err := m.s.Restart(t.Context()); ended <- err }()
		select {
		case err := <-ended:
			if err == nil || m.pid != pid {
				t.Errorf("%s in the place of the file: %v, process %d", what, err, m.pid)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s in the place of the file: still waiting after 10 seconds", what)
		}
		if got := m.s.Messages(t.Context(), time.Time{}); got != nil {
			t.Errorf("%s in the place of the file is read: %q", what, got)
		}
	}
}

// The two kinds as "fipni service" has them on a Mac.
func TestTheMacsPlaces(t *testing.T) {
	want := Places{Own: true, Program: "/Library/Fipni/fipni", File: "/Library/LaunchDaemons/io.github.fipni-app.fipni.plist", Home: "/Library/Fipni/home",
		Data: "/Library/Fipni/home/.fipni", Log: "/Library/Fipni/fipni.log", Top: "/Library/Fipni", Commands: Commands{AsOwn: "sudo -H -u fipni",
			Messages: "sudo tail -n 50 /Library/Fipni/fipni.log", TurnOn: "sudo /Library/Fipni/fipni service install",
			Mend:   "sudo chown root:wheel /Library/LaunchDaemons/io.github.fipni-app.fipni.plist && sudo chmod 644 /Library/LaunchDaemons/io.github.fipni-app.fipni.plist",
			Delete: "  sudo dscl . -delete /Users/fipni\n  sudo dscl . -delete /Groups/fipni\n  sudo rm -r /Library/Fipni"}}
	if got := macOwn(); got != want {
		t.Errorf("%+v, want\n%+v", got, want)
	}
	got := macMine("/Users/me")
	got.Commands = Commands{}
	if want := (Places{Program: "/Users/me/.local/bin/fipni", File: "/Users/me/Library/LaunchAgents/io.github.fipni-app.fipni.plist",
		Data: "/Users/me/.fipni", Log: "/Users/me/Library/Logs/fipni.log"}); got != want {
		t.Errorf("%+v, want\n%+v", got, want)
	}
}

func TestElapsed(t *testing.T) {
	for text, want := range map[string]time.Duration{"00:07": 7 * time.Second, " 12:34\n": 12*time.Minute + 34*time.Second,
		"01:00:00": time.Hour, "10-00:00:01": 240*time.Hour + time.Second} {
		if got, ok := elapsed(text); !ok || got != want {
			t.Errorf("%q: %v, %v", text, got, ok)
		}
	}
	for _, bad := range []string{"", "7", "a:b", "1-", "x-01:02", "1:2:3:4"} {
		if got, ok := elapsed(bad); ok {
			t.Errorf("%q is read as %v", bad, got)
		}
	}
	// The real ps, about this very process, which has only just begun.
	out, err := asAdministrator(t.Context(), "ps", "-o", "etime=", "-p", strconv.Itoa(os.Getpid()))
	if err != nil {
		t.Skip(err)
	}
	if ran, ok := elapsed(out); !ok || ran > time.Hour {
		t.Errorf("ps says %q: %v, %v", out, ran, ok)
	}
}

// lsof writes an answer for other programs. These are lines of the real one.
func TestLsofAnswers(t *testing.T) {
	const out = "p512\nf7\ntIPv4\nn127.0.0.1:8765\nf8\ntIPv4\nn*:8766\nf9\ntIPv6\nn*:8767\nf10\ntIPv6\nn[::1]:8768\n"
	if got := lsofAddresses(out); !slices.Equal(got, []string{"127.0.0.1:8765", "0.0.0.0:8766", "[::]:8767", "[::1]:8768"}) {
		t.Errorf("%q", got)
	}
	if got := lsofAddresses("lsof: WARNING: something\n"); got != nil {
		t.Errorf("a warning: %q", got)
	}
}

// Files on two drives can have the same number.
func TestLsofFiles(t *testing.T) {
	const out = "p512\nftxt\nD0x1000004\ni8472613\nftxt\nD0x1000005\ni77\nftxt\ni99\n"
	for _, c := range []struct {
		what   string
		drive  uint32
		number uint64
		want   bool
	}{
		{"the first", 0x1000004, 8472613, true},
		{"the second", 0x1000005, 77, true},
		{"the same number on another drive", 0x1000005, 8472613, false},
		{"another number", 0x1000004, 847261, false},
		{"one without a drive, after one that has it", 0x1000005, 99, false},
	} {
		if got := lsofHas(out, c.drive, c.number); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
	}
	if lsofHas("", 0, 0) || lsofHas("lsof: WARNING: something\n", 0, 0) {
		t.Error("an answer without files has one")
	}
}

// The real lsof, about this very process, where the system has it: a Mac does.
func TestLsof(t *testing.T) {
	if _, err := asAdministrator(t.Context(), "lsof", "-v"); err != nil {
		t.Skip(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := lsofListens(asAdministrator, os.Getpid()); err != nil || !slices.Contains(got, l.Addr().String()) {
		t.Errorf("%s is not among %q, %v", l.Addr(), got, err)
	}
	conn, err := net.Dial("tcp4", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if got, _ := lsofListens(asAdministrator, os.Getpid()); slices.Contains(got, conn.LocalAddr().String()) {
		t.Errorf("a connection to somebody else counts: %q", got)
	}
	l.Close()
	if got, _ := lsofListens(asAdministrator, os.Getpid()); slices.Contains(got, l.Addr().String()) {
		t.Errorf("%s was closed, and is among %q", l.Addr(), got)
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runs := func(name string) bool {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		return lsofRuns(asAdministrator, os.Getpid(), info)
	}
	if !runs(self) {
		out, err := lsof(asAdministrator, os.Getpid(), "-d", "txt", "-FDi")
		info, _ := os.Stat(self)
		t.Errorf("this program does not run from its own file; lsof says %q, %v; the file is %+v", out, err, info.Sys())
	}
	// The same contents in another file are not the same program.
	copied := filepath.Join(t.TempDir(), "copy")
	text, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copied, text, 0o755); err != nil {
		t.Fatal(err)
	}
	if runs(copied) {
		t.Error("a copy counts as the program that runs")
	}
}
