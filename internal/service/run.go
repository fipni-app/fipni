package service

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/signal"
	"syscall"
)

// byHand runs Fipni until it is done. Ctrl+C or a normal stop request from the system
// has it end cleanly.
func byHand(run func(context.Context) int) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx)
}

// started says that Windows started this program as the service, and that what it says
// goes to a file for that reason.
var started bool

// KeepsMessages says whether this program is the service, on a system where what a
// service says goes to a file that nobody but Fipni keeps small. On a Mac launchd gives
// its services their name.
func KeepsMessages(getenv func(string) string) bool {
	return started || getenv("XPC_SERVICE_NAME") == Label
}

// dataOf is the data folder that the program at self uses when it is the installed one, and
// "" for any other program. When that cannot be told it is an error: whoever took it for
// another program would go on in the folder that FIPNI_DATA names.
//
// Only the service itself listens to FIPNI_DATA (named), which Windows gives it from its
// list. An administrator runs the same program with the person's variables, which agents
// may set.
func (p Places) dataOf(self, named string) (string, error) {
	mine, err := os.Stat(self)
	if err != nil {
		return "", err
	}
	installed, err := os.Stat(p.Program)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// SameFile looks at the files again on Windows, and says no when it cannot. A file that it
	// can look at is the same as itself.
	if !os.SameFile(mine, mine) || !os.SameFile(installed, installed) {
		return "", &fs.PathError{Op: "SameFile", Path: p.Program, Err: fs.ErrInvalid}
	}
	if !os.SameFile(mine, installed) {
		return "", nil
	}
	if started && named != "" {
		return named, nil
	}
	return p.Data, nil
}
