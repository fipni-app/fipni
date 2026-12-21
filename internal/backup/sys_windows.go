//go:build windows

package backup

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Windows has no way to force a folder to disk.
const canSyncDirs = false

// busy says whether a file could not be opened only because another program
// has it open for the moment. On Windows a rename holds the file open for an
// instant after its new name appears, and virus scanners open new files too;
// Go opens files without sharing them with a delete or a rename, so an open
// at that moment fails. Trying again a little later works.
func busy(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}
