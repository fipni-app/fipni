package tray

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fipni-app/fipni/internal/i18n"
)

// entry is how one system keeps what starts at the login.
type entry interface {
	// has says whether something is started, and whether that is this program. One that the
	// person turned off in the system's own settings is not.
	has(program string) (something, this bool)
	write(program string) error
	remove() error
}

// atLogin has the icon start with the login. The person may have started it from a folder
// that they empty one day, such as the one for downloads. So a copy goes where their own
// programs are, and that one is started.
type atLogin struct {
	entry
	place string // where the copy goes
	self  string // the program that runs now
}

func (l atLogin) starts() bool {
	something, _ := l.has(l.place)
	return something
}

func (l atLogin) setStarts(on bool) error {
	if !on {
		return l.remove()
	}
	if err := l.copy(); err != nil {
		return err
	}
	return l.write(l.place)
}

// renew puts this program in the place of the copy, when the icon starts with the login and
// this is another one: that is how a newer one gets there.
func (l atLogin) renew() error {
	if _, this := l.has(l.place); this {
		return l.copy()
	}
	return nil
}

func (l atLogin) copy() error {
	from, err := os.Stat(l.self)
	if err != nil {
		return err
	}
	there, err := os.Lstat(l.place)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case os.SameFile(from, there):
		return nil
	case !there.Mode().IsRegular():
		return i18n.Err("err_tray_in_the_way", l.place)
	}
	text, err := os.ReadFile(l.self)
	if err != nil {
		return err
	}
	folder := filepath.Dir(l.place)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	// Written next to it first, so that there is always a whole one.
	next, err := os.CreateTemp(folder, ".fipni-tray-*")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name()) // nothing to remove once it has its name
	_, err = next.Write(text)
	err = errors.Join(err, next.Chmod(0o755), next.Close())
	if err != nil {
		return err
	}
	return os.Rename(next.Name(), l.place)
}
