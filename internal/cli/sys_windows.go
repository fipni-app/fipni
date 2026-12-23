//go:build windows

package cli

import (
	"os"
	"os/exec"

	"github.com/fipni-app/fipni/internal/service"
)

// programChangeable gives the first file or folder that lets somebody other than the
// administrators put another program in the place of this one, or "" when there is none.
func programChangeable() (string, error) {
	file, err := os.Executable()
	if err != nil {
		return "", err
	}
	return changeable(file)
}

// changeable is the same for a program that is not the one running now.
func changeable(file string) (string, error) { return service.Changeable(file) }

// startable finds the file "fipni run" would start for a command. Who could change that
// file is not checked on Windows.
func startable(command string) (string, error) {
	return exec.LookPath(command)
}
