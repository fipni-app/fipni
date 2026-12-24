//go:build unix

package whocan

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Changeable gives the first file or folder that lets somebody other than the administrator put
// another program in the place of this one, or "" when there is none. The user running Fipni
// counts as somebody else.
func Changeable(file string) (path string, err error) {
	_, path, err = WayIn(file, 0)
	return path, err
}

// WayIn goes the way to a program and returns the real file behind any links,
// and the first thing on the way that somebody other than the administrator and
// the user uid could change, or "". It looks at the file first, then at the
// folders from the nearest to it back to the top, so what it names is what is
// closest to the program.
func WayIn(program string, uid int) (file, path string, err error) {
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
