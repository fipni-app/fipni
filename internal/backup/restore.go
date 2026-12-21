package backup

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

// ErrNotEmpty means the destination already holds something.
var ErrNotEmpty = i18n.Err("err_not_empty")

// emptyOrMissing returns nil only if nothing can be lost by creating dir.
func emptyOrMissing(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return i18n.Err("err_not_a_folder", ErrNotEmpty, dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return i18n.Err("err_pair", ErrNotEmpty, dir)
	}
	return nil
}

// stage builds a new folder next to target and moves it into place only if fill
// succeeds. A failure leaves nothing behind.
func stage(target, label string, fill func(dir string) error) error {
	target = filepath.Clean(target)
	if err := emptyOrMissing(target); err != nil {
		return err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(parent, filepath.Base(target)+"."+label+"-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp) // does nothing once renamed
	if err := fill(temp); err != nil {
		return err
	}
	// Force every new folder to disk before the result is put in place.
	err = filepath.WalkDir(temp, func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		return syncPath(name)
	})
	if err != nil {
		return err
	}
	// os.Remove only removes an empty folder, so nothing can be lost here.
	if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(temp, target); err != nil {
		return err
	}
	return syncPath(parent)
}

// writeInto creates one file inside root, never replacing one.
func writeInto(root *os.Root, name string, content io.Reader) error {
	if dir := path.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, content)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// Restore turns a backup back into a data folder. The destination must be empty
// or not exist: Restore never writes over anything. The whole backup is checked
// and the new folder opened before it is put in place. It returns what Check
// found in the restored data.
func Restore(file, dataDir string) (Manifest, []store.Problem, error) {
	m, err := Verify(file)
	if err != nil {
		return m, nil, err
	}
	if m.Schema > store.SchemaVersion() {
		return m, nil, i18n.Err("err_backup_newer", ErrBad)
	}
	var problems []store.Problem
	err = stage(dataDir, "restoring", func(temp string) error {
		root, err := os.OpenRoot(temp)
		if err != nil {
			return err
		}
		defer root.Close()
		if _, err := walk(file, func(name string, content io.Reader) error {
			return writeInto(root, name, content)
		}); err != nil {
			return err
		}
		s, err := store.Open(temp)
		if err != nil {
			return i18n.Err("err_restore_open", err)
		}
		if s.InstallID() != m.InstallID {
			s.Close()
			return i18n.Err("err_backup_other_install", ErrBad)
		}
		// A key revoked after the backup was made must not come back to life.
		if err := s.RevokeAllKeys(); err != nil {
			s.Close()
			return err
		}
		problems, err = s.Check()
		return errors.Join(err, s.Close())
	})
	return m, problems, err
}
