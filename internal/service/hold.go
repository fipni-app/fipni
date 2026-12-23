package service

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// On Windows a person's commands run with an administrator's rights, in a folder where Fipni's
// own user may change anything. With a link there, that user could have them work somewhere
// else. So a command first makes sure that it is in Fipni's folder, and stays there. On Linux
// and the Mac the same commands run as Fipni's user, and need none of this. It is built on
// every system, so that its tests run there too; only windows.go uses it.

// held are what hold keeps open. It is closed when this program ends.
var held []*os.File

// hold makes sure that data, in the folder home, is no link and is not made one while this
// program runs, and that there is no link in the folders from home down to it.
//
// Windows lets nobody rename or delete a folder or a file that is open like these two. The
// folder is held for its name. The file in it is held because Windows makes a link of a folder
// as it is, without a new name, but only of an empty one. It is the file that every Fipni opens
// first.
func hold(home, data string) error {
	inside, err := filepath.Rel(home, data)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(home)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	// Through root, which follows no link that leads out of home.
	info, err := root.Lstat(inside)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return linkInside(data)
	}
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(inside))
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil // for "fipni restore", which wants it empty
	}
	lock := filepath.Join(inside, store.LockName)
	real, err := root.OpenFile(lock, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer real.Close()
	// What root opens, others may delete all the same. What is opened by its name they may not.
	folder, err := os.Open(filepath.Join(home, inside))
	if err != nil {
		return err
	}
	held = append(held, folder)
	f, err := os.OpenFile(filepath.Join(home, lock), os.O_RDWR, 0)
	if err != nil {
		return err
	}
	held = append(held, f)
	is, err := real.Stat()
	if err != nil {
		return err
	}
	if by, err := f.Stat(); err != nil {
		return err
	} else if !os.SameFile(is, by) {
		return linkInside(data)
	}
	// Nothing on the way can change any more, so now it can be looked at.
	for folder := filepath.Join(home, inside); ; folder = filepath.Dir(folder) {
		if err := noLinks(folder); err != nil || folder == filepath.Clean(home) {
			return err
		}
	}
}

// noLinks makes sure that a folder has only ordinary files and folders in it.
func noLinks(folder string) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() && !e.Type().IsRegular() {
			return linkInside(filepath.Join(folder, e.Name()))
		}
	}
	return nil
}

func linkInside(path string) error {
	return i18n.Err("err_service_link_inside", path, `cmd /c rmdir "`+path+`"`)
}
