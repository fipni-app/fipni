package service

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// Main runs Fipni until it is done: as the service when Windows started it as that, and
// otherwise as a program that somebody typed.
func Main(run func(context.Context) int) int {
	if as, err := svc.IsWindowsService(); err != nil || !as {
		return byHand(run)
	}
	// Not through byHand. Windows tells every service when anybody logs off, and Go takes
	// that for a wish that the program ends (SIGTERM), once somebody asked for that signal.
	// Fipni would stop with the first person who logs off, and stay stopped.
	places, err := windowsPlaces()
	if err != nil {
		return 1
	}
	if err := svc.Run(Name, &told{run: run, log: places.Log}); err != nil {
		return 1
	}
	return 0
}

// told is a Fipni that does what Windows tells a service: there is no window to press
// Ctrl+C in, and no signal.
type told struct {
	run func(context.Context) int
	log string
}

// Execute runs Fipni and answers Windows meanwhile. What it returns is the number that
// Windows remembers: with any but 0 it starts Fipni again.
func (f *told) Execute(_ []string, asked <-chan svc.ChangeRequest, say chan<- svc.Status) (bool, uint32) {
	if err := messagesTo(f.log); err != nil {
		// There is nowhere to say why. Windows keeps the number, and has words for it.
		var number syscall.Errno
		errors.As(err, &number)
		return false, cmp.Or(uint32(number), 1)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ended := make(chan int, 1)
	go func() { ended <- f.run(ctx) }()
	now := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptPreShutdown}
	say <- now
	for {
		select {
		case code := <-ended:
			if ctx.Err() != nil {
				// It ends because it was asked to, so nothing is wrong, whatever happened on
				// the way: with any other number Windows would start it again.
				return false, 0
			}
			return true, uint32(code)
		case request := <-asked:
			switch request.Cmd {
			case svc.Interrogate:
				say <- now
			case svc.Stop, svc.PreShutdown: // the second when the computer is turned off
				// A request that is running may take a minute, and Fipni lets it finish.
				now = svc.Status{State: svc.StopPending, WaitHint: 75_000}
				say <- now
				stop()
			}
		}
	}
}

// messagesTo has what Fipni says go to a file from here on, as a service has no window,
// and Windows keeps nothing of it.
//
// Not with O_APPEND: Windows would then refuse to empty the file, and it would only grow.
// Nobody else writes to it, so the end of it is where this one is.
func messagesTo(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		return err
	}
	os.Stdout, os.Stderr = f, f
	started = true
	// Also what Go itself writes when a program crashes, which asks Windows where to.
	return windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd()))
}
