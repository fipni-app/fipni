//go:build unix

package service

import (
	"cmp"
	"context"
	"errors"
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

	"github.com/fipni-app/fipni/internal/i18n"
)

// This is what Linux and the Mac have in common and Windows has not: users and files
// with an owner and permissions, a service file that is a file, and programs of the
// system's own that start a service.

// The service file is a file here.
func (b *base) there() error {
	_, err := os.Lstat(b.File)
	return err
}

func (b *base) read() (string, error) {
	text, err := os.ReadFile(b.File)
	return string(text), err
}

func (b *base) write(text string) error { return replace(b.File, strings.NewReader(text), 0o644) }

func (b *base) putAway(kept string) error {
	if kept == "" {
		return os.Remove(b.File)
	}
	return os.Rename(b.File, kept)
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

// asInstalled is what a restart looks at before anything.
func (s *installer) asInstalled() error { return s.topAlone() }

// asideAlone has nothing to look at: the service file is moved to where it is kept, and that
// follows no link.
func (s *installer) asideAlone() error { return nil }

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

// unchangeable says whether the installed program is an ordinary file that nobody but
// its owner, the user this runs as, can change.
func (s *installer) unchangeable(info fs.FileInfo) bool {
	return mineAlone(info) && info.Mode() == 0o755
}

// fileThere says whether there is anything of that name. It is how the one under Fipni's own
// user is found, by its service file.
func fileThere(name string) bool {
	_, err := os.Lstat(name)
	return err == nil
}

// moveOver puts a file in the place of another one. A program that runs from the old
// one goes on with it.
func moveOver(from, to string) error { return os.Rename(from, to) }

func account(name string) (*user.User, error) {
	u, err := user.Lookup(name)
	if unknown := user.UnknownUserError(""); errors.As(err, &unknown) {
		return nil, nil
	}
	return u, err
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
