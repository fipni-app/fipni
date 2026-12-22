//go:build windows

package cli

import (
	"errors"
	"os/exec"
)

// programChangeable is not checked on Windows, whose file permissions Fipni does
// not read.
func programChangeable() (string, error) { return changeable("") }

// changeable is the same for a program that is not the one running now.
func changeable(string) (string, error) {
	return "", errors.New("not checked on Windows")
}

// startable finds the file "fipni run" would start for a command. Who could
// change that file is not checked on Windows, whose file permissions Fipni
// does not read.
func startable(command string) (string, error) {
	return exec.LookPath(command)
}
