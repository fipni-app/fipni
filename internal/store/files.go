package store

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/fipni-app/fipni/internal/i18n"
)

// All file work goes through an os.Root, which refuses to leave the data folder,
// even through a symbolic link (a file that points somewhere else).
//
// Paths here always use "/", whatever the operating system.

const tempPrefix = ".fipni-tmp-"

func fingerprint(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b) // never fails: Go stops the program if randomness is unavailable
	return hex.EncodeToString(b)
}

// SyncFolder forces a folder to disk, so that a file just renamed into it
// keeps its new name after a power cut. On Windows it does nothing, as for
// every folder Fipni writes.
func SyncFolder(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return syncDir(root, ".")
}

// readFile returns the file's bytes. found is false if there is no such file.
// Anything that is not an ordinary file is an error.
func readFile(root *os.Root, name string) (data []byte, found bool, err error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, i18n.Err("err_not_ordinary_file", name)
	}
	data, err = root.ReadFile(name)
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// hashFile returns the fingerprint of a file, or "" if it does not exist.
func hashFile(root *os.Root, name string) (string, error) {
	data, found, err := readFile(root, name)
	if err != nil || !found {
		return "", err
	}
	return fingerprint(data), nil
}

// makeDirs creates a folder and its parents, and forces each new one to disk.
func makeDirs(root *os.Root, dir string) error {
	if dir == "." {
		return nil
	}
	current := "."
	for _, part := range strings.Split(dir, "/") {
		parent := current
		current = path.Join(current, part)
		err := root.Mkdir(current, 0o700)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := syncDir(root, parent); err != nil {
			return err
		}
	}
	return nil
}

// safeWrite replaces a file so that, even after a power cut, it holds either the
// old content or the new content, never half of each: write a temporary file,
// force it to disk, rename it into place, force the folder to disk.
func safeWrite(root *os.Root, name string, data []byte) (err error) {
	dir := path.Dir(name)
	if err := makeDirs(root, dir); err != nil {
		return err
	}
	temp := path.Join(dir, tempPrefix+randomHex(8))
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			file.Close()
			root.Remove(temp)
		}
	}()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := root.Rename(temp, name); err != nil {
		return err
	}
	return syncDir(root, dir)
}

// writeNew writes a file that must never replace different content. Writing the
// same content again is fine, so that an interrupted step can be repeated.
func writeNew(root *os.Root, name string, data []byte) error {
	old, found, err := readFile(root, name)
	if err != nil {
		return err
	}
	if found {
		if bytes.Equal(old, data) {
			return nil
		}
		return i18n.Err("err_exists_other_content", ErrOutsideChange, name)
	}
	return safeWrite(root, name, data)
}

// move renames a file. It refuses to replace an existing one.
func move(root *os.Root, from, to string) error {
	if _, err := root.Lstat(to); err == nil {
		return i18n.Err("err_pair", ErrOutsideChange, i18n.Err("err_already_exists", to))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := makeDirs(root, path.Dir(to)); err != nil {
		return err
	}
	if err := root.Rename(from, to); err != nil {
		return err
	}
	if err := syncDir(root, path.Dir(to)); err != nil {
		return err
	}
	return syncDir(root, path.Dir(from))
}

// removeEmptyDirs tidies up folders left empty by a move. Removing a folder
// that still has something in it fails, which is exactly what we want.
func removeEmptyDirs(root *os.Root, dir, stop string) {
	for dir != stop && dir != "." {
		if root.Remove(dir) != nil {
			return
		}
		dir = path.Dir(dir)
	}
}
