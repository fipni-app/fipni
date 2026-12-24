package service

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// Main runs Fipni until it is done: as the service when Windows started it as that, as a
// person's own task when it was started as one, and otherwise as a program that somebody
// typed.
func Main(run func(context.Context) int) int {
	if len(os.Args) > 1 && os.Args[1] == taskWord {
		return asTask(run, os.Args[2:])
	}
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

// asTask runs Fipni as a person's own task, which gets its variables here.
func asTask(run func(context.Context) int, set []string) int {
	who, err := me()
	if err != nil {
		return failedWith(err)
	}
	// First of all, as "fipni service" finds this one by it.
	wish, err := newEvent(toStop, who)
	if err != nil {
		return failedWith(err)
	}
	defer windows.CloseHandle(wish)
	rest, err := newEvent(toRest, who)
	if err != nil {
		return failedWith(err)
	}
	defer windows.CloseHandle(rest)
	// Windows opens a window for a program like this one. Whoever closed it would end Fipni.
	// This closes the window's files too (ofTheWindow).
	windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole").Call()
	_, local, err := personsFolders()
	if err != nil {
		return failedWith(err)
	}
	log := windowsMine(local, "", "").Log
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		return failedWith(err)
	}
	if err := messagesTo(log); err != nil {
		return failedWith(err)
	}
	for _, one := range set {
		if name, value, ok := strings.Cut(one, "="); ok {
			if err := os.Setenv(name, value); err != nil {
				return failedWith(err)
			}
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		// When it cannot be waited for, nobody could stop this Fipni any more, so it stops.
		_, _ = windows.WaitForMultipleObjects([]windows.Handle{wish, rest}, false, windows.INFINITE)
		stop()
	}()
	os.Args = []string{os.Args[0], "serve"}
	code := run(ctx)
	if ctx.Err() == nil {
		return code
	}
	// As it was asked to, so nothing is wrong.
	if err := stay(wish, rest, who); err != nil {
		return failedWith(err)
	}
	return 0
}

// stay waits, after Fipni was only turned off, until somebody turns it on, which ends this
// program first, or the login is over. Without this program Windows would start the next one
// within a minute (everyMinute).
func stay(wish, rest windows.Handle, who *windows.SID) error {
	if is, _ := windows.WaitForSingleObject(rest, 0); is != windows.WAIT_OBJECT_0 {
		return nil
	}
	off, err := newEvent(atRest, who)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(off)
	debug.FreeOSMemory()
	_, _ = windows.WaitForSingleObject(wish, windows.INFINITE)
	return nil
}

// failedWith is the number to end with when there is nowhere to say why. Windows keeps it,
// and has words for it.
func failedWith(err error) int {
	var number syscall.Errno
	errors.As(err, &number)
	return cmp.Or(int(number), 1)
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
		return false, uint32(failedWith(err))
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

// ofTheWindow are the files that Windows opened for this program's window. Nothing uses them
// any more. They are kept for one reason: Go closes a file that nothing leads to, by its
// number. FreeConsole has closed these before (asTask), and Windows gives a number that is free
// to whatever is opened next: Fipni's data, say, or what Go itself waits with. Go would close
// that, at any moment, and Fipni would crash.
var ofTheWindow []*os.File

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
	ofTheWindow = append(ofTheWindow, os.Stdout, os.Stderr)
	os.Stdout, os.Stderr = f, f
	started = true
	// Also what Go itself writes when a program crashes, which asks Windows where to.
	return windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd()))
}
