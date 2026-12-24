//go:build linux

package service

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// systemd is the service on a Linux with systemd, the program that starts and
// watches the services of most Linux systems.
type systemd struct {
	*base
	booted string // a folder that is there when systemd runs the computer
}

// bootedBySystemd is that folder: what systemd's own programs look for.
const bootedBySystemd = "/run/systemd/system"

func here() computer {
	return computer{
		account: account,
		free:    free,
		listens: listens,
		runs:    runs,
		// Not the path the program was started by: that could lead to another file by
		// now, and the administrator would install that one.
		self:   "/proc/self/exe",
		own:    ownFile,
		look:   200 * time.Millisecond,
		settle: time.Second,
		limit:  time.Minute,

		ownThere: fileThere,
	}
}

// OwnUser is the service that runs Fipni as a user of its own. Only the
// administrator can change it; anyone can ask for its state.
func OwnUser() (Service, error) {
	at := &base{Places{Own: true, Program: ownProgram, File: ownFile, Home: ownHome, Data: filepath.Join(ownHome, ".fipni"), Commands: Commands{
		AsOwn:    asOwn,
		Messages: "sudo journalctl -u fipni -n 50",
		TurnOn:   "sudo systemctl enable fipni",
		Delete:   "  sudo userdel --remove " + Name + "\n  sudo rm " + ownProgram,
	}}, here()}
	at.run = func(ctx context.Context, name string, args ...string) (string, error) {
		return asAdministrator(ctx, name, args...)
	}
	return &installer{at, &systemd{at, bootedBySystemd}}, nil
}

// JustMe is the service that runs Fipni as the person who asks.
func JustMe(getenv func(string) string) (Service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	settings := getenv("XDG_CONFIG_HOME") // where systemd looks for a person's own services
	if !filepath.IsAbs(settings) {
		settings = filepath.Join(home, ".config")
	}
	at := &base{Places{
		Program: filepath.Join(home, ".local", "bin", "fipni"),
		File:    filepath.Join(settings, "systemd", "user", unit),
		Data:    filepath.Join(home, ".fipni"),
		Commands: Commands{
			Messages: "journalctl --user -u fipni -n 50",
			TurnOn:   "systemctl --user enable fipni",
			Always:   "loginctl enable-linger",
		},
	}, here()}
	at.run = func(ctx context.Context, name string, args ...string) (string, error) {
		return output(exec.CommandContext(ctx, name, args...))
	}
	return &installer{at, &systemd{at, bootedBySystemd}}, nil
}

// choosesFolder finds a line that sets one of the two variables Fipni looks for its
// data folder by.
var choosesFolder = regexp.MustCompile(`\b(FIPNI_DATA|HOME)\s*=`)

// usualFolder says whether a service file leaves the data of Fipni's own user in
// the usual place, that user's home. A person may add any other line, such as one
// for a backup drive, or have a file from an older Fipni: that moves nothing.
func usualFolder(text string) bool {
	user, start := "", ""
	for _, line := range directives(text) {
		name, value, _ := strings.Cut(line, "=")
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(name) {
		case "User":
			user = value
		case "ExecStart":
			start = strings.Join(strings.Fields(value), " ")
		case "Environment":
			if choosesFolder.MatchString(value) {
				return false
			}
		case "EnvironmentFile":
			if fileChoosesFolder(strings.TrimPrefix(value, "-")) {
				return false
			}
		}
	}
	return user == Name && start == ownProgram+" serve"
}

// fileChoosesFolder says whether a file of variables sets one of the two, or may do
// so: one that cannot be read counts, and so does a name that stands for others.
func fileChoosesFolder(name string) bool {
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return strings.ContainsAny(name, "*?[%")
	}
	if err != nil {
		return true
	}
	text, err := little(f)
	return err != nil || slices.ContainsFunc(directives(string(text)), choosesFolder.MatchString)
}

// check has nothing to say: systemd goes on with the service file it has read, so
// one with a mistake in it does not stop a Fipni that runs.
func (s *systemd) check() error { return nil }

func (s *systemd) named(file string) string { return dataIn(file) }

func (s *systemd) folder(file string) string {
	if named := dataIn(file); named != "" {
		return fromTop(named)
	}
	if s.Own && !usualFolder(file) || !s.Own && s.changed(file) {
		return ""
	}
	return s.Data
}

func (s *systemd) changed(file string) bool { return differs(file, s.text("en")) }

func (s *systemd) text(lang string) string {
	if s.Own {
		return ownUnit(lang)
	}
	return justMeUnit(s.Program, s.Data, lang)
}

// systemctl runs systemd's own command, for the computer's services or, with
// "--user", for the person's.
func (s *systemd) systemctl(ctx context.Context, args ...string) (string, error) {
	if !s.Own {
		args = append([]string{"--user"}, args...)
	}
	return s.run(ctx, "systemctl", args...)
}

// ask asks systemd how the service is.
func (s *systemd) ask(ctx context.Context) (State, error) {
	if _, err := os.Stat(s.booted); err != nil {
		return State{}, i18n.Err("err_service_no_systemd")
	}
	out, err := s.systemctl(ctx, "show", unit, "--property=LoadState,ActiveState,SubState,UnitFileState,MainPID,ActiveEnterTimestamp")
	if err != nil {
		if !s.Own {
			return State{}, i18n.Err("err_service_no_session", err)
		}
		return State{}, err
	}
	is := map[string]string{}
	for line := range strings.Lines(out) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		is[name] = value
	}
	state := State{Starts: Never}
	state.pid, _ = strconv.Atoi(is["MainPID"])
	switch {
	case is["ActiveState"] == "active" && state.pid != 0:
		state.Is = Running
		state.Since = since(is["ActiveEnterTimestamp"])
	case strings.HasPrefix(is["SubState"], "auto-restart"):
		state.Is = Retrying
	case is["ActiveState"] == "activating":
		state.Is = Starting
	case is["ActiveState"] == "failed":
		state.Is = Failed
	default:
		state.Is = Stopped
	}
	// systemd says "not found" for a service whose file was deleted, also while it runs.
	state.Installed = is["LoadState"] != "not-found" || state.Is != Stopped && state.Is != Failed
	if is["UnitFileState"] == "enabled" {
		state.Starts = WithComputer
		if !s.Own && !s.lingers(ctx) {
			state.Starts = AtLogin
		}
	}
	return state, nil
}

// lingers says whether the person's own services run from the start of the
// computer and go on after they log out, which systemd calls lingering. It is a
// setting for all of them, so Fipni only reads it.
func (s *systemd) lingers(ctx context.Context) bool {
	out, err := s.run(ctx, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger")
	return err == nil && strings.TrimSpace(out) == "Linger=yes"
}

// since reads systemd's way of writing a time, "Tue 2026-12-22 16:18:11 EST", in
// this computer's own time.
func since(text string) time.Time {
	words := strings.Fields(text)
	if len(words) < 3 {
		return time.Time{}
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", words[1]+" "+words[2], time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

func (s *systemd) makeUser(ctx context.Context) error {
	_, err := s.run(ctx, "useradd", "--system", "--user-group", "--home-dir="+s.Home, "--create-home", "--shell=/usr/sbin/nologin", Name)
	return err
}

func (s *systemd) enable(ctx context.Context) error {
	if _, err := s.systemctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	_, err := s.systemctl(ctx, "enable", unit)
	return err
}

func (s *systemd) start(ctx context.Context) error {
	// systemd counts the starts, and refuses a sixth within ten seconds, when it has
	// already stopped the one that ran. That is meant for a program that keeps
	// failing, not for a person who asks: forget the count. It answers with an error
	// when it has nothing to forget.
	_, _ = s.systemctl(ctx, "reset-failed", unit)
	_, err := s.systemctl(ctx, "restart", unit)
	return err
}

func (s *systemd) stop(ctx context.Context) error {
	_, err := s.systemctl(ctx, "disable", "--now", unit)
	if _, there := os.Stat(s.File); err != nil && errors.Is(there, fs.ErrNotExist) {
		// An older systemd does not turn off a service whose file was deleted, and
		// then does not stop it either.
		_, err = s.systemctl(ctx, "stop", unit)
	}
	return err
}

func (s *systemd) down(ctx context.Context) error {
	if _, err := s.systemctl(ctx, "stop", unit); err != nil {
		return err
	}
	// systemd goes on calling one that had ended with an error "failed", though now it is
	// off because somebody said so. It answers with an error when it was not.
	_, _ = s.systemctl(ctx, "reset-failed", unit)
	return nil
}

func (s *systemd) forget(ctx context.Context) error {
	if _, err := s.systemctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	// systemd goes on naming a service that had failed until it is told to forget
	// it. It answers with an error when there is nothing to forget.
	_, _ = s.systemctl(ctx, "reset-failed", unit)
	return nil
}

func (s *systemd) Messages(ctx context.Context, since time.Time) []string {
	args := []string{"--unit=" + unit}
	if !s.Own {
		args = []string{"--user-unit=" + unit}
	}
	out, err := s.run(ctx, "journalctl", append(args, "--since=@"+strconv.FormatInt(since.Unix(), 10), "--lines=15", "--output=cat", "--no-pager", "--quiet")...)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(strings.Split(out, "\n"), func(line string) bool { return strings.TrimSpace(line) == "" })
}

// runs asks the system for the file that a process was started from. It stays the
// same one when a newer program is put in its place.
func runs(pid int, file fs.FileInfo) bool {
	started, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	return err == nil && os.SameFile(started, file)
}

// listens reads from the system which of a process's connections wait for
// callers. Only the administrator can ask this about another user's process. Anybody may
// know which user a connection belongs to, and Fipni's own user has no other program.
func listens(pid int) ([]string, error) {
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	files, err := os.ReadDir(filepath.Join(proc, "fd"))
	if errors.Is(err, fs.ErrPermission) {
		info, statErr := os.Stat(proc)
		if statErr != nil {
			return nil, statErr
		}
		user := info.Sys().(*syscall.Stat_t).Uid
		if user == 0 { // the administrator has many
			return nil, err
		}
		return listening("/proc/net", func(f []string) bool { return f[7] == strconv.Itoa(int(user)) })
	}
	if err != nil {
		return nil, err
	}
	var sockets []string
	for _, f := range files {
		link, _ := os.Readlink(filepath.Join(proc, "fd", f.Name()))
		if inode, ok := strings.CutPrefix(link, "socket:["); ok {
			sockets = append(sockets, strings.TrimSuffix(inode, "]"))
		}
	}
	return listening(filepath.Join(proc, "net"), func(f []string) bool { return slices.Contains(sockets, f[9]) })
}

// listening are the addresses in the system's list of connections that wait for callers,
// of those lines that are ours.
func listening(net string, ours func(fields []string) bool) ([]string, error) {
	var at []string
	for _, table := range []string{"tcp", "tcp6"} {
		data, err := os.ReadFile(filepath.Join(net, table))
		if errors.Is(err, fs.ErrNotExist) {
			continue // a computer without IPv6
		}
		if err != nil {
			return nil, err
		}
		for line := range strings.Lines(string(data)) {
			f := strings.Fields(line) // number, own address, other address, state, ..., user, ..., inode
			if len(f) > 9 && f[3] == "0A" && ours(f) {
				at = append(at, address(f[1]))
			}
		}
	}
	return at, nil
}

// address reads an address from that list: the number of the port, after the
// address in groups of four bytes, each written as one number the way this
// processor keeps it.
func address(text string) string {
	host, port, _ := strings.Cut(text, ":")
	raw, err := hex.DecodeString(host)
	number, portErr := strconv.ParseUint(port, 16, 16)
	if err != nil || portErr != nil || len(raw)%4 != 0 {
		return text
	}
	for i := 0; i < len(raw); i += 4 {
		binary.NativeEndian.PutUint32(raw[i:], binary.BigEndian.Uint32(raw[i:]))
	}
	ip, ok := netip.AddrFromSlice(raw)
	if !ok {
		return text
	}
	return netip.AddrPortFrom(ip.Unmap(), uint16(number)).String()
}
