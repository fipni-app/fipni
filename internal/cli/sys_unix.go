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

// changeable reports whether a file, or the folder it is in, can be changed by
// the user uid or by anyone but its owner. Either way, someone other than the
// administrator could put another program in its place.
func changeable(file string, uid int) (bool, error) {
	for _, path := range []string{file, filepath.Dir(file)} {
		info, err := os.Stat(path)
		if err != nil {
			return false, err
		}
		owner := -1
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			owner = int(st.Uid)
		}
		if owner == uid || info.Mode().Perm()&0o022 != 0 {
			return true, nil
		}
	}
	return false, nil
}

// programChangeable reports whether this program's own file can be changed by
// the user running it, or by anyone else but the administrator.
func programChangeable() (file string, yes bool, err error) {
	file, err = os.Executable()
	if err == nil {
		file, err = filepath.EvalSymlinks(file)
	}
	if err != nil {
		return file, false, err
	}
	yes, err = changeable(file, os.Geteuid())
	return file, yes, err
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
	file, folders, err := followed(found)
	if err != nil {
		return "", err
	}
	// The file first, then the folders from the nearest to it back to the
	// top: the refusal names what is closest to the program.
	uid := os.Geteuid()
	for _, path := range slices.Backward(append(folders, file)) {
		info, err := os.Lstat(path)
		if err != nil {
			return "", onTheWay(path, err)
		}
		owner := -1
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			owner = int(st.Uid)
		}
		if othersCanChange(owner, uid, info.Mode()) {
			return "", i18n.Err("err_run_program", command, path)
		}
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
