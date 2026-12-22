//go:build linux

package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/server"
)

// systemd is the service on a Linux with systemd, the program that starts and
// watches the services of most Linux systems.
type systemd struct {
	Places
	computer
}

// computer is what this package asks of the computer it runs on. Tests put
// their own in its place, so that none of them needs the administrator or
// touches a real service.
type computer struct {
	// run starts a program of the system, waits for it and gives what it printed.
	run func(ctx context.Context, name string, args ...string) (string, error)
	// account looks a user up by name; one that is not there is no error.
	account func(name string) (*user.User, error)
	// free says why an address cannot be opened, if it cannot.
	free func(address string) error
	// listens gives the addresses a process takes connections at.
	listens func(pid int) ([]string, error)
	// runs says whether a process was started from the file at program, as it is now.
	runs func(pid int, program string) bool

	booted string // a folder that is there when systemd runs the computer
	self   string // the file of the program that is running now
	own    string // the service file of the one under Fipni's own user

	look   time.Duration // the time between two looks at a service that starts
	settle time.Duration // how long it must go on taking connections to count
	limit  time.Duration // when to stop waiting for it
}

func here() computer {
	return computer{
		account: account,
		free:    free,
		listens: listens,
		runs:    runs,
		booted:  "/run/systemd/system",
		// Not the path the program was started by: that could lead to another file by
		// now, and the administrator would install that one.
		self:   "/proc/self/exe",
		own:    ownFile,
		look:   200 * time.Millisecond,
		settle: time.Second,
		limit:  time.Minute,
	}
}

// OwnUser is the service that runs Fipni as a user of its own. Only the
// administrator can change it; anyone can ask for its state.
func OwnUser() (Service, error) {
	s := &systemd{Places{Own: true, Program: ownProgram, File: ownFile, Home: ownHome, Data: filepath.Join(ownHome, ".fipni")}, here()}
	s.run = func(ctx context.Context, name string, args ...string) (string, error) {
		return asAdministrator(ctx, name, args...)
	}
	return s, nil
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
	s := &systemd{Places{
		Program: filepath.Join(home, ".local", "bin", "fipni"),
		File:    filepath.Join(settings, "systemd", "user", unit),
		Data:    filepath.Join(home, ".fipni"),
	}, here()}
	s.run = func(ctx context.Context, name string, args ...string) (string, error) {
		return output(exec.CommandContext(ctx, name, args...))
	}
	return s, nil
}

func (s *systemd) Where() Places {
	p := s.Places
	if text, err := os.ReadFile(s.File); err == nil {
		switch named := dataIn(string(text)); {
		case named != "":
			p.Data = named
		case s.Own && !usualFolder(string(text)), !s.Own && differs(string(text), s.text("en")):
			p.Data = ""
		}
	}
	return p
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

// mostText is far more than a file of settings holds.
const mostText = 1 << 20

// little reads a small file and closes it. Whoever made the file may mean harm, and
// the administrator reads it: anything but an ordinary file, or one without an end,
// is refused. Open it with O_NONBLOCK, as opening some others waits for ever.
func little(f *os.File) ([]byte, error) {
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, i18n.Err("err_not_ordinary_file", f.Name())
	}
	text, err := io.ReadAll(io.LimitReader(f, mostText+1))
	if err == nil && len(text) > mostText {
		return nil, i18n.Err("err_pair", f.Name(), syscall.EFBIG)
	}
	return text, err
}

// text is the service file as this Fipni writes it.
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

func (s *systemd) State(ctx context.Context) (State, error) {
	// A person's own services can be asked for only from a session of theirs. Without
	// one, such as for an agent that came in over the network, the file still says
	// that there is none.
	if _, err := os.Lstat(s.File); !s.Own && errors.Is(err, fs.ErrNotExist) {
		return State{Is: Stopped, Starts: Never}, nil
	}
	return s.ask(ctx)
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
	state := State{Installed: is["LoadState"] != "not-found", Starts: Never}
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

func (s *systemd) Install(ctx context.Context, lang, data string, say Say) (Done, error) {
	// First what can be looked at without changing anything.
	if _, err := os.Lstat(s.own); !s.Own && err == nil {
		return Done{}, i18n.Err("err_service_own_there", s.own)
	}
	state, err := s.ask(ctx)
	if err != nil {
		return Done{}, err
	}
	old, err := os.ReadFile(s.File)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Done{}, err
	}
	fresh := err != nil
	if !s.Own {
		// These two go into the service file. Both are in the home folder when the
		// person named no other, and what that is called is in the surroundings.
		if s.Program, err = whole(s.Program); err != nil {
			return Done{}, err
		}
		if s.Data, err = whole(cmp.Or(data, s.Data)); err != nil {
			return Done{}, err
		}
		if was := dataIn(string(old)); data != "" && !fresh && was != s.Data {
			return Done{}, i18n.Err("err_service_other_data", cmp.Or(was, "?"))
		}
	}
	makeUser, closed := false, true
	if s.Own {
		if makeUser, closed, err = s.ownPlace(); err != nil {
			return Done{}, err
		}
	}
	settings, err := s.settings()
	if err != nil {
		return Done{}, err
	}
	if fresh && state.pid == 0 {
		for _, address := range []string{settings.Listen, settings.NetworkListen} {
			if address == "" {
				continue // Fipni is not on the network
			}
			if err := s.free(address); err != nil {
				return Done{}, i18n.Err("err_service_address", address, err)
			}
		}
	}
	same, err := s.sameProgram()
	if err != nil {
		return Done{}, err
	}
	kept := !fresh && differs(string(old), s.text(lang))
	_, err = os.Lstat(s.unfinished())
	first := fresh || err == nil
	if same && !fresh && closed && state.Is == Running && state.Starts != Never && s.runs(state.pid, s.Program) {
		if kept {
			say("service_file_kept", s.File)
		}
		listens, _ := s.listens(state.pid)
		// After a first install that gave up waiting, Fipni may have come up by itself.
		if first = first && len(listens) > 0; first {
			_ = os.Remove(s.unfinished())
		}
		return Done{New: first, Same: true, Listens: listens}, nil
	}

	// From here on things change. Each step can be done again, so whatever stops
	// this halfway, the same command goes on from there.
	if s.Own {
		if err := s.makePlace(ctx, makeUser, say); err != nil {
			return Done{}, err
		}
	}
	if !same {
		program, err := os.Open(s.self)
		if err != nil {
			return Done{}, err
		}
		defer program.Close()
		if err := replace(s.Program, program, 0o755); err != nil {
			return Done{}, err
		}
		say("service_program_put", s.Program)
	}
	if fresh {
		if err := replace(s.unfinished(), strings.NewReader(""), 0o644); err != nil {
			return Done{}, err
		}
		if err := replace(s.File, strings.NewReader(s.text(lang)), 0o644); err != nil {
			return Done{}, err
		}
		say("service_file_put", s.File)
	} else if kept {
		say("service_file_kept", s.File)
	}
	if _, err := s.systemctl(ctx, "daemon-reload"); err != nil {
		return Done{}, err
	}
	if _, err := s.systemctl(ctx, "enable", unit); err != nil {
		return Done{}, err
	}
	say("service_starting")
	at, err := s.Restart(ctx)
	return Done{New: first, Listens: at}, err
}

// unfinished is an empty file next to the service file, there from the start of a
// first install until Fipni has run. By it the same command, typed again after
// something went wrong, knows that this Fipni is new: a service that is there and
// does not run could also be one that has been used for years.
func (s *systemd) unfinished() string { return s.File + ".unfinished" }

// ownPlace looks whether the user of Fipni's own and its folder are there, and
// are what they should be: somebody else's account, or a folder that belongs to
// another user, is not taken over. closed says whether the folder is there and
// nobody else can look into it.
func (s *systemd) ownPlace() (makeUser, closed bool, err error) {
	account, err := s.account(Name)
	if err != nil {
		return false, false, err
	}
	info, err := os.Stat(s.Home)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, false, err
	}
	if account == nil {
		if err == nil {
			return false, false, i18n.Err("err_service_folder_taken", s.Home, Name)
		}
		return true, false, nil
	}
	if account.Uid == "0" || filepath.Clean(account.HomeDir) != s.Home {
		return false, false, i18n.Err("err_service_user_taken", Name, account.HomeDir, s.Home)
	}
	if err != nil {
		return false, false, nil
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || !info.IsDir() || strconv.Itoa(int(st.Uid)) != account.Uid {
		return false, false, i18n.Err("err_service_folder_taken", s.Home, Name)
	}
	return false, info.Mode().Perm()&0o077 == 0, nil
}

// makePlace makes the user of Fipni's own and its folder, and closes the folder
// to everyone else.
func (s *systemd) makePlace(ctx context.Context, makeUser bool, say Say) error {
	if makeUser {
		if _, err := s.run(ctx, "useradd", "--system", "--user-group", "--home-dir="+s.Home, "--create-home",
			"--shell=/usr/sbin/nologin", Name); err != nil {
			return err
		}
		say("service_user_made", Name)
	}
	if _, err := os.Stat(s.Home); errors.Is(err, fs.ErrNotExist) {
		account, err := s.account(Name)
		if err != nil {
			return err
		}
		if account == nil {
			return i18n.Err("err_service_command", "useradd", Name)
		}
		uid, _ := strconv.Atoi(account.Uid)
		gid, _ := strconv.Atoi(account.Gid)
		if err := os.Mkdir(s.Home, 0o700); err != nil {
			return err
		}
		if err := os.Chown(s.Home, uid, gid); err != nil {
			return err
		}
	}
	return os.Chmod(s.Home, 0o700)
}

// sameProgram says whether the installed program is this one already: an
// ordinary file with the same contents, which nobody but its owner, the user
// this runs as, can change. A link is not: it could lead to a file that agents
// can change.
func (s *systemd) sameProgram() (bool, error) {
	info, err := os.Lstat(s.Program)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.IsDir() {
		return false, i18n.Err("err_pair", s.Program, syscall.EISDIR)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() || info.Mode() != 0o755 {
		return false, nil
	}
	installed, err := os.ReadFile(s.Program)
	if err != nil {
		return false, err
	}
	mine, err := os.ReadFile(s.self)
	return bytes.Equal(installed, mine), err
}

// settings reads the settings, and refuses those that Fipni would not start with,
// before a Fipni that runs well is stopped for them. Where a changed service file
// does not say which data folder is used, Fipni itself finds out.
func (s *systemd) settings() (config.Config, error) {
	data := s.Where().Data
	if data == "" {
		return config.Default(), nil
	}
	settings, err := s.load(data)
	if err != nil {
		return settings, err
	}
	backups, err := settings.BackupFolder(data)
	if err != nil {
		return settings, err
	}
	// As "fipni serve" does: a folder that cannot be looked at does not stop it.
	if inside, err := backup.Inside(backups, data); err == nil && inside {
		err := i18n.Err("err_pair", config.FileName, i18n.Err("err_backup_dir_inside", backups))
		return settings, i18n.Err("err_service_settings", err)
	}
	return settings, nil
}

// load reads the settings in a data folder.
func (s *systemd) load(data string) (settings config.Config, err error) {
	if !s.Own {
		settings, err = config.Load(data)
	} else {
		text, readErr := s.settingsText(data)
		if errors.Is(readErr, fs.ErrNotExist) {
			return config.Default(), nil
		}
		if readErr != nil {
			return settings, i18n.Err("err_service_settings_read", readErr, s.Home)
		}
		settings, err = config.Parse(text)
	}
	if err != nil {
		return settings, i18n.Err("err_service_settings", err)
	}
	return settings, nil
}

// settingsText is what config.json holds, read by the administrator from a folder
// where Fipni's own user can put anything. So only an ordinary file is read, and
// nothing outside that user's folder: no link leads there.
func (s *systemd) settingsText(data string) ([]byte, error) {
	top, name := s.Home, config.FileName
	if inside, err := filepath.Rel(s.Home, data); err == nil && filepath.IsLocal(inside) {
		name = filepath.Join(inside, name)
	} else {
		top = data // the administrator named a folder elsewhere in the service file
	}
	root, err := os.OpenRoot(top)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := filepath.Join(top, name)
	// Two looks: opening it would follow a link, and what is opened could be another
	// file by then. The second is in little.
	info, err := root.Lstat(name)
	if err == nil && !info.Mode().IsRegular() {
		return nil, i18n.Err("err_not_ordinary_file", path)
	}
	var f *os.File
	if err == nil {
		f, err = root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	}
	if step := (*fs.PathError)(nil); errors.As(err, &step) && !errors.Is(err, fs.ErrNotExist) {
		return nil, i18n.Err("err_pair", path, step.Err)
	}
	if err != nil {
		return nil, err
	}
	return little(f)
}

func (s *systemd) Restart(ctx context.Context) ([]string, error) {
	if state, err := s.State(ctx); err != nil {
		return nil, err
	} else if !state.Installed {
		return nil, ErrNotInstalled
	}
	if _, err := s.settings(); err != nil {
		return nil, err
	}
	// systemd counts the starts, and refuses a sixth within ten seconds, when it has
	// already stopped the one that ran. That is meant for a program that keeps
	// failing, not for a person who asks: forget the count. It answers with an error
	// when it has nothing to forget.
	_, _ = s.systemctl(ctx, "reset-failed", unit)
	if _, err := s.systemctl(ctx, "restart", unit); err != nil {
		return nil, err
	}
	at, err := s.up(ctx)
	if err == nil {
		_ = os.Remove(s.unfinished())
	}
	return at, err
}

// up waits until Fipni takes connections and goes on doing so. systemd calls a
// service running as soon as its program was started, also when that stops a
// moment later, such as for a mistake in the settings or an address in use.
func (s *systemd) up(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, s.limit, ErrSlow)
	defer cancel()
	first := 0           // the process seen first: another one means that it was started again
	var steady time.Time // since when it takes connections
	for {
		state, err := s.ask(ctx)
		switch {
		case ctx.Err() != nil:
			return nil, context.Cause(ctx)
		case err != nil:
			return nil, err
		case state.Is == Running && (first == 0 || first == state.pid):
			first = state.pid
			// One that cannot be looked at counts as one that does not answer.
			at, _ := s.listens(first)
			if len(at) == 0 {
				steady = time.Time{}
			} else if steady.IsZero() {
				steady = time.Now()
			} else if time.Since(steady) >= s.settle {
				return at, nil
			}
		case state.Is != Starting:
			return nil, ErrStopped
		}
		select {
		case <-ctx.Done():
		case <-time.After(s.look):
		}
	}
}

func (s *systemd) Uninstall(ctx context.Context) (kept string, err error) {
	text, err := os.ReadFile(s.File)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotInstalled
	}
	if err != nil {
		return "", err
	}
	if _, err := s.systemctl(ctx, "disable", "--now", unit); err != nil {
		return "", err
	}
	if state, err := s.ask(ctx); err != nil {
		return "", err
	} else if state.pid != 0 {
		return "", i18n.Err("err_service_still_running", state.pid)
	}
	if differs(string(text), s.text("en")) {
		kept = s.File + ".old"
		err = os.Rename(s.File, kept)
	} else {
		err = os.Remove(s.File)
	}
	if err != nil {
		return "", err
	}
	_ = os.Remove(s.unfinished())
	if _, err := s.systemctl(ctx, "daemon-reload"); err != nil {
		return kept, err
	}
	// systemd goes on naming a service that had failed until it is told to forget
	// it. It answers with an error when there is nothing to forget.
	_, _ = s.systemctl(ctx, "reset-failed", unit)
	return kept, nil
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

// whole is a path as a service file can name it: from the top, and with nothing in
// it that would end the line. The way from the top counts too, as the folder that
// the command is typed in can have any name.
func whole(name string) (string, error) {
	path, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(path) || strings.ContainsFunc(path, unicode.IsControl) {
		return "", i18n.Err("err_service_folder_name", strconv.Quote(path))
	}
	return path, nil
}

// replace puts a new file in the place of path all at once: whoever opens it
// gets the old one or the new one whole, and a program that is running goes on
// with the old one. The file is made in the folder it belongs in, where it gets
// that folder's label on systems with SELinux; one moved there from a home
// folder would keep that folder's, and not be started.
func replace(path string, from io.Reader, mode fs.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".fipni-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if _, err := io.Copy(f, from); err != nil {
		return err
	}
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func account(name string) (*user.User, error) {
	u, err := user.Lookup(name)
	if unknown := user.UnknownUserError(""); errors.As(err, &unknown) {
		return nil, nil
	}
	return u, err
}

// free opens an address the way Fipni itself will, and closes it again. The one for
// other computers may be any IP, which has a way of its own.
func free(address string) error {
	l, err := server.ListenNetwork(address, nil)
	if err != nil {
		return err
	}
	return l.Close()
}

// asAdministrator starts a program of the system from the system's own folders
// and with none of the caller's surroundings: what the administrator runs must
// not depend on a PATH that an agent may have set for the person.
func asAdministrator(ctx context.Context, name string, args ...string) (string, error) {
	const folders = "/usr/sbin:/usr/bin:/sbin:/bin"
	for _, dir := range filepath.SplitList(folders) {
		if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			cmd := exec.CommandContext(ctx, path, args...)
			cmd.Env = []string{"PATH=" + folders, "LC_ALL=C.UTF-8"}
			return output(cmd)
		}
	}
	return "", i18n.Err("err_service_command", name, exec.ErrNotFound)
}

// output runs a program and gives what it printed. When it fails, that is the
// error, after the program's name and the first word it was given, such as
// "systemctl restart".
func output(cmd *exec.Cmd) (string, error) {
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err == nil {
		return text, nil
	}
	name := filepath.Base(cmd.Path)
	if i := slices.IndexFunc(cmd.Args[1:], func(a string) bool { return !strings.HasPrefix(a, "-") }); i >= 0 {
		name += " " + cmd.Args[1+i]
	}
	return text, i18n.Err("err_service_command", name, cmp.Or(text, err.Error()))
}

// runs asks the system for the file that a process was started from. It is another
// one than the file at that place once a newer program was put there.
func runs(pid int, program string) bool {
	started, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	if err != nil {
		return false
	}
	now, err := os.Stat(program)
	return err == nil && os.SameFile(started, now)
}

// listens reads from the system which of a process's connections wait for
// callers. Only the administrator can ask this about another user's process.
func listens(pid int) ([]string, error) {
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	files, err := os.ReadDir(filepath.Join(proc, "fd"))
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
	var at []string
	for _, table := range []string{"tcp", "tcp6"} {
		data, err := os.ReadFile(filepath.Join(proc, "net", table))
		if errors.Is(err, fs.ErrNotExist) {
			continue // a computer without IPv6
		}
		if err != nil {
			return nil, err
		}
		for line := range strings.Lines(string(data)) {
			f := strings.Fields(line) // number, own address, other address, state, ..., inode
			if len(f) > 9 && f[3] == "0A" && slices.Contains(sockets, f[9]) {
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
