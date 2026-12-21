//go:build windows

package cli

import (
	"errors"
	"os/exec"
)

// programChangeable is not checked on Windows, whose file permissions Fipni does
// not read.
func programChangeable() (string, bool, error) {
	return "", false, errors.New("not checked on Windows")
}

// startable finds the file "fipni run" would start for a command. Who could
// change that file is not checked on Windows, whose file permissions Fipni
// does not read.
func startable(command string) (string, error) {
	return exec.LookPath(command)
}
