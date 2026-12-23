//go:build unix

package cli

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/fipni-app/fipni/internal/i18n"
)

// isAdministrator says whether this program may do what the administrator may.
func isAdministrator() bool { return geteuid() == 0 }

// installedData is the data folder of the service where the installed program knows it by
// itself. Here sudo gives that program another user, whose home folder leads there.
var installedData = func(getenv func(string) string) (string, error) { return "", nil }

// holdData has nothing to do here: with sudo -u, a command may do what Fipni may, and no more.
var holdData = func(dir string) error { return nil }

// newPrivate makes a new file that only the user who runs this program can open, or gives
// fs.ErrExist when anything has the name. The administrator can open every file.
func newPrivate(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

// private says whether that is so for a file that is there.
func private(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == geteuid() && info.Mode().Perm()&0o077 == 0, nil
}

// programChangeable gives the first file or folder that lets somebody other than
// the administrator put another program in the place of this one, or "" when
// there is none. The user running Fipni counts as somebody else, and so does any
// other user: under a user of its own, Fipni's program must not be a file that
// the person's user, which agents run as, can write to.
func programChangeable() (path string, err error) {
	file, err := os.Executable()
	if err != nil {
		return "", err
	}
	return changeable(file)
}

// changeable is the same for a program that is not the one running now.
func changeable(file string) (path string, err error) {
	_, path, err = wayIn(file, 0)
	return path, err
}

// wayIn goes the way to a program and returns the real file behind any links,
// and the first thing on the way that somebody other than the administrator and
// the user uid could change, or "". It looks at the file first, then at the
// folders from the nearest to it back to the top, so what it names is what is
// closest to the program.
func wayIn(program string, uid int) (file, path string, err error) {
	file, folders, err := followed(program)
	if err != nil {
		return "", "", err
	}
	for _, path := range slices.Backward(append(folders, file)) {
		info, err := os.Lstat(path)
		if err != nil {
			return "", "", onTheWay(path, err)
		}
		owner := -1
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			owner = int(st.Uid)
		}
		if othersCanChange(owner, uid, info.Mode()) {
			return file, path, nil
		}
	}
	return file, "", nil
}

// othersCanChange reports whether somebody other than the administrator and
// the user uid could change a file or a folder that has this owner and these
// permissions: it belongs to someone else, or its group or everyone may write
// to it.
func othersCanChange(owner, uid int, mode fs.FileMode) bool {
	return (owner != 0 && owner != uid) || mode.Perm()&0o022 != 0
}

// startable finds the file "fipni run" would start for a command, and refuses
// it when someone other than the administrator and the user running fipni
// could put another program in its place. That is so when the file, or any
// folder on the way to it, belongs to someone else or can be written by its
// group or by everyone. The folders on the way are those above the file and,
// when a link leads to it, those the link and its target go through: whoever
// can change the folder a link is in can point the link at another program.
// "fipni run" starts the file returned here, which is the real file behind any
// links, so what was checked is what runs.
//
// It cannot check what the program goes on to run itself. A script handed to
// an interpreter as an argument ("bash deploy.sh") is not looked at.
func startable(command string) (string, error) {
	found, err := exec.LookPath(command)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(found) {
		here, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Not filepath.Join, which works ".." out from the words alone.
		found = here + string(filepath.Separator) + found
	}
	file, path, err := wayIn(found, os.Geteuid())
	if err != nil {
		return "", err
	}
	if path != "" {
		return "", i18n.Err("err_run_program", command, path)
	}
	return file, nil
}

// mostLinks is how many links the way to a program may go through, which is
// as many as Linux follows. More than that is a circle of links.
const mostLinks = 40

// followed goes the way to a file one name at a time, as the system does when
// it opens the file, through every link. It returns the real file at the end,
// and each folder a name was looked up in on the way, in that order: the
// folders above the file, and for a link the folders above the link too.
func followed(path string) (file string, folders []string, err error) {
	top := string(filepath.Separator)
	at := top // how far the way has got: a real folder, reached through no link
	names := strings.Split(path, top)
	for links := 0; len(names) > 0; {
		name := names[0]
		names = names[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			at = filepath.Dir(at)
			continue
		}
		folders = append(folders, at)
		next := filepath.Join(at, name)
		info, err := os.Lstat(next)
		if err != nil {
			return "", nil, onTheWay(next, err)
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			at = next
			continue
		}
		if links++; links > mostLinks {
			return "", nil, onTheWay(path, syscall.ELOOP)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", nil, onTheWay(next, err)
		}
		if filepath.IsAbs(target) {
			at = top
		}
		names = append(strings.Split(target, top), names...)
	}
	return at, folders, nil
}

// onTheWay is a failure at one step of the way to a program. The path is put
// in quotes: a link can hold any text, and that is not printed as it is.
func onTheWay(path string, err error) error {
	var step *fs.PathError
	if errors.As(err, &step) {
		err = step.Err
	}
	return i18n.Err("err_pair", strconv.Quote(path), err)
}
