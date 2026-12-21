//go:build unix

package store

import (
	"errors"
	"os"
	"syscall"
)

// syncDir forces a folder to disk, so that a new or renamed file in it survives
// a power cut.
func syncDir(root *os.Root, dir string) error {
	f, err := root.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// lockFile takes the "one writer" lock. The operating system releases it when
// the program ends, even if it crashes, so no stale lock is ever left behind.
func lockFile(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrInUse
	}
	return err
}
