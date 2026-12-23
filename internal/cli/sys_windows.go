//go:build windows

package cli

import (
	"os"
	"os/exec"

	"github.com/fipni-app/fipni/internal/service"
)

// isAdministrator says whether this program may do what an administrator may. The other
// commands need no refusal as on Linux: what an administrator makes in the data folder,
// Fipni's own user can open too.
func isAdministrator() bool { return service.Administrator() }

// installedData is the data folder of the service, when the program that runs is the
// installed one, and "" for another program.
var installedData = service.InstalledData

// holdData keeps an administrator's command in the service's data folder, when that is the one
// it works in.
var holdData = service.HoldData

// newPrivate makes a new file that only the person who runs this program can open, or gives
// fs.ErrExist when anything has the name. private says whether that is so for a file.
var (
	newPrivate = service.NewPrivate
	private    = service.Private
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
