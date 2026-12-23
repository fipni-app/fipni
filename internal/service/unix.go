//go:build unix

package service

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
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

// installer is the Service on every system this file is for. What has to hold on
// each of them is written here, once: that everything is looked at before anything
// is changed, what counts as running, how the administrator reads the settings.
type installer struct {
	*base
	system
}

// base is where a service keeps its things, and the computer it is on.
type base struct {
	Places
	computer
}

// system is what differs from one kind of computer to another: the program that
// starts and watches its services, and that program's own kind of service file.
type system interface {
	// ask asks how the service is.
	ask(ctx context.Context) (State, error)
	// text is the service file as this Fipni writes it.
	text(lang string) string
	// check says why the system would not take the service file that is there, if so.
	// It is asked before a Fipni that runs is stopped.
	check() error
	// changed says whether a service file runs Fipni in another way than that one.
	changed(file string) bool
	// named is the data folder that a service file names, or "".
	named(file string) string
	// folder is the data folder that a service file leads to, whether it names it or
	// not, or "" when that cannot be told from the file. It is named from the top:
	// any other name would lead to a folder in the one that the command is typed in.
	folder(file string) string
	// makeUser makes the user of Fipni's own.
	makeUser(ctx context.Context) error
	// enable has the system read the service file, and start Fipni by itself.
	enable(ctx context.Context) error
	// start starts Fipni, or stops it and starts it again.
	start(ctx context.Context) error
	// stop stops Fipni for good.
	stop(ctx context.Context) error
	// forget has the system forget a service whose file was removed.
	forget(ctx context.Context) error

	Messages(ctx context.Context, since time.Time) []string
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
	// runs says whether a process was started from this very file.
	runs func(pid int, file fs.FileInfo) bool

	self string // the file of the program that is running now
	own  string // the service file of the one under Fipni's own user

	look   time.Duration // the time between two looks at a service that starts
	settle time.Duration // how long it must go on taking connections to count
	limit  time.Duration // when to stop waiting for it
	grace  time.Duration // how long the system may take to start it at all

	aside string // the folder for files next to the service file; "" for the same folder
}

func (s *installer) Where() Places {
	p := s.Places
	if text, err := os.ReadFile(s.File); err == nil {
		p.Data = s.folder(string(text))
	}
	return p
}

func (s *installer) State(ctx context.Context) (State, error) {
	state, err := s.ask(ctx)
	_, there := os.Lstat(s.File)
	state.NoFile = errors.Is(there, fs.ErrNotExist)
	// A person's own services can be asked for only from a session of theirs. Without
	// one, such as for an agent that came in over the network, the file still says
	// that there is none.
	if err != nil && ctx.Err() == nil && !s.Own && state.NoFile {
		return State{Is: Stopped, Starts: Never, NoFile: true}, nil
	}
	if state.NoFile {
		state.Starts = Never // whatever the system remembers until it looks again
	}
	return state, err
}

func (s *installer) Install(ctx context.Context, lang, data string, say Say) (Done, error) {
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
		if was := s.named(string(old)); data != "" && !fresh && was != s.Data {
			return Done{}, i18n.Err("err_service_other_data", cmp.Or(was, "?"))
		}
		if s.named(s.text(lang)) != s.Data { // what is written must be what is read
			return Done{}, i18n.Err("err_service_folder_name", strconv.Quote(s.Data))
		}
	}
	if !fresh {
		if err := s.check(); err != nil {
			return Done{}, err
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
	program, err := s.running()
	if err != nil {
		return Done{}, err
	}
	defer program.Close()
	same, err := s.sameProgram(program)
	if err != nil {
		return Done{}, err
	}
	kept := !fresh && s.changed(string(old))
	_, err = os.Lstat(s.unfinished())
	first := fresh || err == nil
	if same && !fresh && closed && state.Is == Running && state.Starts != Never && s.startedFrom(state.pid, s.Program) {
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
		if _, err := program.Seek(0, io.SeekStart); err != nil { // it was read to compare it
			return Done{}, err
		}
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
	if err := s.enable(ctx); err != nil {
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
func (s *installer) unfinished() string { return s.next(".unfinished") }

// next is a file next to the service file, with the same name and this ending.
func (s *installer) next(ending string) string {
	return filepath.Join(cmp.Or(s.aside, filepath.Dir(s.File)), filepath.Base(s.File)+ending)
}

// ownPlace looks whether the user of Fipni's own and its folder are there, and
// are what they should be: somebody else's account, or a folder that belongs to
// another user, is not taken over. closed says whether the folder is there and
// nobody else can look into it.
func (s *installer) ownPlace() (makeUser, closed bool, err error) {
	if err := s.topAlone(); err != nil {
		return false, false, err
	}
	account, err := s.account(Name)
	if err != nil {
		return false, false, err
	}
	info, err := os.Lstat(s.Home) // a link could lead to anybody's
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

// topAlone makes sure that nobody but the administrator can change the folder that
// holds everything, where there is one. The administrator puts the program there, and
// the system writes to a file in it: whoever else could change the folder would choose
// what and where.
func (s *installer) topAlone() error {
	if s.Top == "" {
		return nil
	}
	info, err := os.Lstat(s.Top)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || !mineAlone(info) {
		return i18n.Err("err_service_top_open", s.Top)
	}
	return nil
}

// makePlace makes the user of Fipni's own and its folder, and closes the folder
// to everyone else.
func (s *installer) makePlace(ctx context.Context, makeUser bool, say Say) error {
	if s.Top != "" {
		if err := os.Mkdir(s.Top, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		// Whatever the umask is, and if the last install was stopped right here: Fipni's
		// user must get through it to its own folder.
		if err := os.Chmod(s.Top, 0o755); err != nil {
			return err
		}
	}
	if makeUser {
		if err := s.makeUser(ctx); err != nil {
			return err
		}
		say("service_user_made", Name)
	}
	if _, err := os.Lstat(s.Home); errors.Is(err, fs.ErrNotExist) {
		account, err := s.account(Name)
		if err != nil {
			return err
		}
		if account == nil {
			return i18n.Err("err_service_no_user", Name)
		}
		uid, _ := strconv.Atoi(account.Uid)
		gid, _ := strconv.Atoi(account.Gid)
		// All at once: a folder left there that is not yet the user's would be taken
		// for somebody else's the next time.
		dir, err := os.MkdirTemp(filepath.Dir(s.Home), ".fipni-*") // closed to others
		if err != nil {
			return err
		}
		if err = os.Chown(dir, uid, gid); err == nil {
			err = os.Rename(dir, s.Home)
		}
		if err != nil {
			os.Remove(dir)
			return err
		}
	}
	return os.Chmod(s.Home, 0o700)
}

// mineAlone says whether a file or a folder belongs to the user this runs as, and
// nobody else may write to it.
func mineAlone(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && info.Mode().Perm()&0o022 == 0
}

// running opens the file of the program that is running now. Where the system gives
// only a path for it, that could lead to another file by now, and to yet another one
// later, while Fipni's user is made. So it is opened once, what was opened is looked
// at, and the same open file is compared and copied.
func (s *installer) running() (*os.File, error) {
	f, err := os.OpenFile(s.self, os.O_RDONLY|syscall.O_NONBLOCK, 0) // see little
	if errors.Is(err, fs.ErrNotExist) {
		return nil, i18n.Err("err_service_other_program", s.self)
	}
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || !s.runs(os.Getpid(), info) {
		f.Close()
		return nil, i18n.Err("err_service_other_program", s.self)
	}
	return f, nil
}

// startedFrom says whether a process was started from the file at program, as it is
// now: one that was put there since is another file.
func (s *installer) startedFrom(pid int, program string) bool {
	info, err := os.Stat(program)
	return err == nil && s.runs(pid, info)
}

// sameProgram says whether the installed program is this one already: an
// ordinary file with the same contents, which nobody but its owner, the user
// this runs as, can change. A link is not: it could lead to a file that agents
// can change.
func (s *installer) sameProgram(program io.Reader) (bool, error) {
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
	if !mineAlone(info) || info.Mode() != 0o755 {
		return false, nil
	}
	installed, err := os.ReadFile(s.Program)
	if err != nil {
		return false, err
	}
	mine, err := io.ReadAll(program)
	return bytes.Equal(installed, mine), err
}

// settings reads the settings, and refuses those that Fipni would not start with,
// before a Fipni that runs well is stopped for them. Where a changed service file
// does not say which data folder is used, Fipni itself finds out.
func (s *installer) settings() (config.Config, error) {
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
func (s *installer) load(data string) (settings config.Config, err error) {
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
func (s *installer) settingsText(data string) ([]byte, error) {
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

func (s *installer) Restart(ctx context.Context) ([]string, error) {
	if state, err := s.State(ctx); err != nil {
		return nil, err
	} else if !state.Installed {
		return nil, ErrNotInstalled
	}
	if err := s.check(); err != nil {
		return nil, err
	}
	if err := s.topAlone(); err != nil {
		return nil, err
	}
	if _, err := s.settings(); err != nil {
		return nil, err
	}
	if err := s.start(ctx); err != nil {
		return nil, err
	}
	at, err := s.up(ctx)
	if err == nil {
		_ = os.Remove(s.unfinished())
	}
	return at, err
}

// up waits until Fipni takes connections and goes on doing so. The system calls a
// service running as soon as its program was started, also when that stops a
// moment later, such as for a mistake in the settings or an address in use.
func (s *installer) up(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, s.limit, ErrSlow)
	defer cancel()
	first := 0           // the process seen first: another one means that it was started again
	var steady time.Time // since when it takes connections
	begun := time.Now()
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
		case state.Is != Starting && (first != 0 || time.Since(begun) >= s.grace):
			return nil, ErrStopped
		}
		select {
		case <-ctx.Done():
		case <-time.After(s.look):
		}
	}
}

func (s *installer) Uninstall(ctx context.Context) (kept string, err error) {
	// A service whose file was deleted goes on running, and only this stops it.
	state, err := s.State(ctx)
	if err != nil {
		return "", err
	}
	if !state.Installed && state.NoFile {
		return "", ErrNotInstalled
	}
	text, err := os.ReadFile(s.File)
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // that one also for a link to nothing
		return "", err
	}
	if !state.NoFile && s.changed(string(text)) {
		kept = s.next(".old")
		// Somebody may have deleted its folder. When it cannot be made again, that is
		// better known while Fipni still runs.
		if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
			return "", err
		}
	}
	if err := s.stop(ctx); err != nil {
		return "", err
	}
	if state, err := s.ask(ctx); err != nil {
		return "", err
	} else if state.pid != 0 {
		return "", i18n.Err("err_service_still_running", state.pid)
	}
	if err := s.putAway(kept); err != nil {
		// A newer systemd has taken away a link in the file's place by itself.
		if _, there := os.Lstat(s.File); !errors.Is(there, fs.ErrNotExist) {
			return "", err
		}
		kept = ""
	}
	_ = os.Remove(s.unfinished())
	return kept, s.forget(ctx)
}

// putAway removes the service file, or keeps it under another name.
func (s *installer) putAway(kept string) error {
	if kept == "" {
		return os.Remove(s.File)
	}
	return os.Rename(s.File, kept)
}

// fromTop is a folder that a service file names, or "" when the name does not say where
// it is: the service starts in another folder than this command.
func fromTop(name string) string {
	if !filepath.IsAbs(name) {
		return ""
	}
	return name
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
	for _, dir := range filepath.SplitList(folders) {
		if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			cmd := exec.CommandContext(ctx, path, args...)
			cmd.Env = surroundings(runtime.GOOS)
			// Ctrl+C in the terminal is for Fipni, which then decides what may be left
			// halfway. Without this the system's program would be stopped by it too.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			return output(cmd)
		}
	}
	return "", i18n.Err("err_service_command", name, exec.ErrNotFound)
}

// folders are where a system keeps its own programs.
const folders = "/usr/sbin:/usr/bin:/sbin:/bin"

// surroundings are all that such a program gets. Its answers are to be in English, as
// Fipni reads some of them. A Mac has no C.UTF-8, and its programs may warn about a
// language they do not find in the middle of an answer.
func surroundings(system string) []string {
	language := "C.UTF-8"
	if system == "darwin" {
		language = "C"
	}
	return []string{"PATH=" + folders, "LC_ALL=" + language}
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
