//go:build unix

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/whocan"
)

// isAdministrator says whether this program may do what the administrator may.
func isAdministrator() bool { return geteuid() == 0 }

// installedData is the data folder of the service where the installed program knows it by
// itself. Here sudo gives that program another user, whose home folder leads there.
var installedData = func(getenv func(string) string) (string, error) { return "", nil }

// holdData has nothing to do here: with sudo -u, a command may do what Fipni may, and no more.
var holdData = func(dir string) error { return nil }

// newPrivate makes a new file that only the user who runs this program can open, or gives
// fs.ErrExist when anything has the name. The administrator can open every file.
func newPrivate(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

// private says whether that is so for a file that is there.
func private(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == geteuid() && info.Mode().Perm()&0o077 == 0, nil
}

// startable finds the file "fipni run" would start for a command, and refuses
// it when someone other than the administrator and the user running fipni
// could put another program in its place. That is so when the file, or any
// folder on the way to it, belongs to someone else or can be written by its
// group or by everyone. The folders on the way are those above the file and,
// when a link leads to it, those the link and its target go through: whoever
// can change the folder a link is in can point the link at another program.
// "fipni run" starts the file returned here, which is the real file behind any
// links, so what was checked is what runs.
//
// It cannot check what the program goes on to run itself. A script handed to
// an interpreter as an argument ("bash deploy.sh") is not looked at.
func startable(command string) (string, error) {
	found, err := exec.LookPath(command)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(found) {
		here, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Not filepath.Join, which works ".." out from the words alone.
		found = here + string(filepath.Separator) + found
	}
	file, path, err := whocan.WayIn(found, os.Geteuid())
	if err != nil {
		return "", err
	}
	if path != "" {
		return "", i18n.Err("err_run_program", command, path)
	}
	return file, nil
}
