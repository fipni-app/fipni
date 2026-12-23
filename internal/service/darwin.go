//go:build darwin

package service

import (
	"io/fs"
	"os"
	"time"
)

// here is this Mac. A program is started by its path here, and there is no other way
// to the file it was started from, so an install makes sure that what it opens there
// is still the same one.
func here() (computer, error) {
	self, err := os.Executable()
	if err != nil {
		return computer{}, err
	}
	return computer{
		run:     asAdministrator, // a person's own services need none of the surroundings either
		account: account,
		free:    free,
		listens: func(pid int) ([]string, error) { return lsofListens(asAdministrator, pid) },
		runs:    func(pid int, file fs.FileInfo) bool { return lsofRuns(asAdministrator, pid, file) },
		self:    self,
		own:     macFile,
		look:    200 * time.Millisecond,
		settle:  time.Second,
		limit:   time.Minute,
		grace:   15 * time.Second, // launchd may let 10 pass between two starts

		ownThere: fileThere,
	}, nil
}

// OwnUser is the service that runs Fipni as a user of its own. Only the
// administrator can change it; anyone can ask for its state.
func OwnUser() (Service, error) {
	mac, err := here()
	if err != nil {
		return nil, err
	}
	return newLaunchd(&base{macOwn(), mac}), nil
}

// JustMe is the service that runs Fipni as the person who asks.
func JustMe(func(string) string) (Service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	mac, err := here()
	if err != nil {
		return nil, err
	}
	return newLaunchd(&base{macMine(home), mac}), nil
}
