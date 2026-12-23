package service

import (
	"context"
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
// "" for any other program.
//
// Only the service itself listens to FIPNI_DATA (named), which Windows gives it from its
// list. An administrator runs the same program with the person's variables, which agents
// may set.
func (p Places) dataOf(self, named string) string {
	mine, err := os.Stat(self)
	if err != nil {
		return ""
	}
	if installed, err := os.Stat(p.Program); err != nil || !os.SameFile(mine, installed) {
		return ""
	}
	if started && named != "" {
		return named
	}
	return p.Data
}
