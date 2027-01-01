package service

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// This is the part of Windows that starts and watches its services, which Microsoft calls
// the Service Control Manager. It has no service files: it keeps a list. It is built on
// every system, so that its tests run there too; only windows.go uses it.
//
// Fipni as one person is no service on Windows but a task, which is an entry in another list
// of Windows' and is treated the same way here. What is different about it is in task.go.

// Where the service keeps its things on Windows, below the folders for programs and for
// what programs keep, and the user that Windows has for a service of this name.
const (
	windowsFolder  = "Fipni"
	windowsProgram = Name + ".exe"
	windowsUser    = `NT SERVICE\` + Name
	windowsTyped   = `.\` + Name // in the folder of the program, in both of Windows' shells
	windowsWords   = "_windows"
)

// entry is the service in Windows' list: what says how Fipni is run.
type entry struct {
	Command string   // the program and what it is told, as one line
	User    string   // the user that Fipni runs as
	Restart string   // what happens after an error: again, or in the words of whoever changed it
	After   []string // the services that have to run before it
	Set     []string // the variables that only Fipni gets, such as "FIPNI_LANG=en"
	Other   []string // what else a task says, each as a name, "=" and a value

	starts uint32 // one of the numbers below; when it starts is a choice, not a change
}

// again is what Fipni writes for Restart: always, and after 10 seconds. never is what is
// there when somebody took that away.
const (
	again = "10s"
	never = "no"
)

// When Windows starts a service.
const (
	withComputer = 2
	byItself     = 3 // not by itself: only when somebody starts it
	turnedOff    = 4 // and not then either
)

// moment is how the service is at one moment.
type moment struct {
	is    uint32 // one of the numbers below
	pid   int
	ended uint32 // the number it ended with, or Windows' own for one that never ran
}

// How a service can be. There are more, about pausing and going on.
const (
	isStopped  = 1
	isStarting = 2
	isStopping = 3
	isRunning  = 4
	isPaused   = 7 // only a task: its program is there, with no Fipni in it (see rest)

	neverRan = 1077 // what Windows says a service ended with that was not started yet
)

// serviceList is what this package asks of Windows' list. It knows one service.
type serviceList interface {
	find() (entry, error) // fs.ErrNotExist when it is not in the list
	now() (moment, error)
	add(entry) error     // whole or not at all
	starts(uint32) error // changes when it is started
	start() error
	stop() error // asks it to stop, and does not wait
	rest() error // the same for a task, whose program then stays: see asTask
	remove() error
	since(pid int) time.Time
}

// kind is what is not the same for the service and for a person's own task.
type kind struct {
	user    string // the one that Fipni runs as
	word    string // what the program is told
	restart string
	other   []string
	// end ends a Fipni that does not react to a wish to stop, at once. nil for the service:
	// that belongs to another user, and the person is told.
	end func(pid int) error
}

// scm is the service on Windows.
type scm struct {
	*base
	kind
	list  serviceList
	leave time.Duration // how long a Fipni that is stopped may take to end
	retry time.Duration // how long to wait for what others may hold on to for a moment
	from  int64         // where in the file of messages the last start begins
}

func newSCM(at *base, list serviceList) *installer {
	at.aside = at.Home
	return inList(at, list, kind{user: windowsUser, word: "serve", restart: again})
}

func inList(at *base, list serviceList, is kind) *installer {
	return &installer{at, &scm{base: at, kind: is, list: list, leave: 90 * time.Second, retry: 10 * time.Second}}
}

// windowsOwn are the places, below Windows' folder for programs and its folder for what
// programs keep. The commands are for PowerShell, which is what an administrator's window
// is on Windows 10 and 11.
func windowsOwn(programs, keeps string) Places {
	top, home := filepath.Join(programs, windowsFolder), filepath.Join(keeps, windowsFolder)
	log := filepath.Join(home, "fipni.log")
	return Places{Own: true, Program: filepath.Join(top, windowsProgram), File: Name, Home: home, Data: filepath.Join(home, "data"), Log: log, Top: top, Commands: Commands{
		Messages: `Get-Content "` + log + `" -Tail 50 -Encoding UTF8`,
		TurnOn:   windowsTyped + " service install",
		Delete:   "  cd \\\n  Remove-Item -Recurse \"" + top + "\"\n  Remove-Item -Recurse \"" + home + `"`,
		Firewall: `netsh advfirewall firewall add rule name="Fipni" dir=in action=allow program="` + filepath.Join(top, windowsProgram) + `" protocol=TCP localport=`,
		Warning:  "service_agents_windows",
		Words:    windowsWords,
	}}
}

// String is the entry as text, which plays the part of a service file.
func (e entry) String() string {
	var b strings.Builder
	line := func(name string, values ...string) {
		for _, value := range values {
			b.WriteString(name + "=" + value + "\n")
		}
	}
	line("Command", e.Command)
	line("User", e.User)
	line("Restart", e.Restart)
	line("After", e.After...)
	line("Environment", e.Set...)
	for _, other := range e.Other {
		b.WriteString(other + "\n")
	}
	return b.String()
}

// entryOf reads such a text.
func entryOf(text string) (e entry) {
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		name, value, _ := strings.Cut(line, "=")
		switch name {
		case "Command":
			e.Command = value
		case "User":
			e.User = value
		case "Restart":
			e.Restart = value
		case "After":
			e.After = append(e.After, value)
		case "Environment":
			e.Set = append(e.Set, value)
		default:
			e.Other = append(e.Other, line)
		}
	}
	return e
}

// drop takes a variable out of the entry and gives its value. Windows does not tell big
// letters from small ones in such a name.
func (e *entry) drop(name string) (value string) {
	e.Set = slices.DeleteFunc(e.Set, func(set string) bool {
		is, to, _ := strings.Cut(set, "=")
		if !strings.EqualFold(is, name) {
			return false
		}
		value = to
		return true
	})
	return value
}

func (w *scm) text(lang string) string {
	return entry{Command: w.command(), User: w.user, Restart: w.restart, Set: []string{"FIPNI_DATA=" + w.Data, "FIPNI_LANG=" + lang}, Other: w.other}.String()
}

// command starts the installed Fipni. The quotes matter: without them Windows would first
// look for a program at C:\Program.
func (w *scm) command() string { return `"` + w.Program + `" ` + w.word }

func (w *scm) there() error {
	_, err := w.list.find()
	return err
}

func (w *scm) read() (string, error) {
	e, err := w.list.find()
	return e.String(), err
}

func (w *scm) write(text string) error {
	e := entryOf(text)
	e.starts = withComputer
	return w.list.add(e)
}

// putAway takes the service out of the list. What a person had changed is kept as text.
func (w *scm) putAway(kept string) error {
	if kept != "" {
		text, err := w.read()
		if err != nil {
			return err
		}
		if err := replace(kept, strings.NewReader(text), 0o644); err != nil {
			return err
		}
	}
	if err := w.list.remove(); err != nil {
		return err
	}
	// Windows drops it once nobody looks at it any more, such as in its window of services.
	for end := time.Now().Add(w.retry); ; time.Sleep(w.look) {
		if err := w.there(); errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		if time.Now().After(end) {
			return errLeaving
		}
	}
}

// errLeaving says that Windows was told to drop the service, and still has it.
var errLeaving = i18n.Err("err_service_leaving")

// check has nothing to look for when it is the service: Windows takes no mistake into its
// list, and only the administrator changes what is there. A person's own task is another
// matter: whatever runs as the person can change it, and somebody else can make one of that
// name. One that starts another program, or as another user, is not started from here.
func (w *scm) check() error {
	if w.Own {
		return nil
	}
	e, err := w.list.find()
	if err == nil && (e.Command != w.command() || !strings.EqualFold(e.User, w.user)) {
		return i18n.Err("err_service_task_other", w.File)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotInstalled // it was deleted while Fipni ran
	}
	return err
}

func (w *scm) changed(text string) bool {
	theirs, mine := entryOf(text), entryOf(w.text("en"))
	for _, e := range []*entry{&theirs, &mine} {
		e.drop("FIPNI_LANG") // chosen when it was written
		if !w.Own {
			e.drop("FIPNI_DATA") // and so is a person's folder
		}
		e.User = strings.ToLower(e.User)
	}
	return !reflect.DeepEqual(theirs, mine)
}

func (w *scm) named(text string) string {
	if !w.plain(text) {
		return ""
	}
	e := entryOf(text)
	return e.drop("FIPNI_DATA")
}

// plain says whether everything in an entry stands for itself. In a task, Windows puts
// other text in the place of %TEMP% and $(Arg0), and there is no way to write those two so
// that it does not. A folder can have such a name.
func (w *scm) plain(text string) bool {
	return w.Own || !strings.Contains(text, "%") && !strings.Contains(text, "$(")
}

func (w *scm) folder(text string) string {
	// Another command may choose another folder, and another user may not get into this one.
	if e := entryOf(text); e.Command != w.command() || !strings.EqualFold(e.User, w.user) || !w.plain(text) {
		return ""
	}
	return fromTop(cmp.Or(w.named(text), w.Data)) // without a name, see InstalledData
}

func (w *scm) ask(ctx context.Context) (State, error) {
	if err := ctx.Err(); err != nil {
		return State{}, err
	}
	e, err := w.list.find()
	gone := errors.Is(err, fs.ErrNotExist)
	if err != nil && !gone {
		return State{}, err
	}
	now, err := w.list.now()
	if gone && (errors.Is(err, fs.ErrNotExist) || err == nil && now.pid == 0) {
		return State{Is: Stopped, Starts: Never}, nil
	}
	if err != nil {
		return State{}, err
	}
	// A task can be deleted while Fipni runs, which goes on running.
	state := State{Installed: true, Is: Stopped, Starts: Never, pid: now.pid}
	switch {
	case now.is == isStarting:
		state.Is = Starting
	case now.is == isPaused:
	case now.is != isStopped: // one that is stopping runs until it has ended
		state.Is = Running
		state.Since = w.list.since(now.pid)
	case now.ended == 0 || now.ended == neverRan:
	case e.Restart == never || e.starts == turnedOff:
		state.Is = Failed
	default:
		state.Is = Retrying
	}
	if e.starts == withComputer {
		state.Starts = AtLogin
		if w.Own {
			state.Starts = WithComputer
		}
	}
	return state, nil
}

// makeUser has nothing to do: Windows has a user for each service in its list.
func (w *scm) makeUser(context.Context) error { return nil }

func (w *scm) enable(context.Context) error {
	e, err := w.list.find()
	if err != nil || e.starts == withComputer {
		return err
	}
	return w.list.starts(withComputer)
}

func (w *scm) start(ctx context.Context) error {
	e, err := w.list.find()
	if err != nil {
		return err
	}
	if e.starts == turnedOff {
		return i18n.Err("err_service_turned_off", w.TurnOn)
	}
	w.from = 0
	if info, err := os.Lstat(w.Log); err == nil {
		w.from = info.Size()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Between these two there is no Fipni, and Ctrl+C must not leave it so.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*w.leave)
	defer cancel()
	if err := w.halt(ctx); err != nil {
		return err
	}
	w.sweep(ctx)
	return w.list.start()
}

// stop stops Fipni for good. It is turned off first: one that ended with an error would
// be started again in the middle of this.
func (w *scm) stop(ctx context.Context) error {
	if err := w.list.starts(turnedOff); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := w.halt(ctx); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil // it is not in the list, and nothing of it runs
}

// down stops Fipni until somebody starts it, or the computer or the login does. A service
// that was asked to stop stays stopped until then. A task is started again within a minute,
// unless its program still runs. So that one stays, and only Fipni in it stops.
//
// After an error Windows starts either again, and that cannot be called off for a while.
func (w *scm) down(ctx context.Context) error {
	e, err := w.list.find()
	if errors.Is(err, fs.ErrNotExist) {
		return w.stop(ctx) // it runs, and nothing would start it again
	}
	if err != nil {
		return err
	}
	comesBack := e.Restart != never && e.starts != turnedOff && (w.Own || e.starts != byItself)
	var said error
	for last := time.Now().Add(w.leave); ; wait(ctx, w.look) {
		now, err := w.list.now()
		if err != nil {
			return err
		}
		if now.is == isPaused {
			return nil
		}
		if now.is == isStopped {
			// A task also after it ended without one, or before it ever ran.
			if comesBack && (!w.Own || now.ended != 0 && now.ended != neverRan) {
				return i18n.Err("err_service_comes_back")
			}
			return nil
		}
		if w.Own || !comesBack {
			return w.halt(ctx)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(last) {
			return cmp.Or(said, i18n.Err("err_service_still_running", now.pid))
		}
		if now.is == isRunning {
			said = w.list.rest()
		}
	}
}

// halt asks Fipni to stop, and waits until it has. It lets a request that is running finish,
// which may take a minute. One that has not stopped after that never will by itself. systemd
// and launchd end it then, and so does this where nothing else would.
func (w *scm) halt(ctx context.Context) error {
	var said error
	end := w.end
	for last := time.Now().Add(w.leave); ; wait(ctx, w.look) {
		now, err := w.list.now()
		if err != nil || now.is == isStopped {
			if err != nil {
				return err
			}
			// Windows counts the service as stopped a moment before its program has
			// ended. Until then the program file is still in use, and the lines that
			// uninstall prints cannot delete it.
			return w.waitEnded(ctx)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(last) {
			if end == nil {
				return cmp.Or(said, i18n.Err("err_service_still_running", now.pid))
			}
			if said = end(now.pid); said != nil {
				return said
			}
			end, last = nil, time.Now().Add(w.retry)
			continue
		}
		if now.is == isRunning || now.is == isPaused { // one that is starting takes no wishes yet
			said = w.list.stop()
		}
	}
}

// sweep removes the programs that newer ones were put in the place of. Windows deletes
// none that still runs, and Fipni counts as stopped a moment before its program has
// ended. One that stays is removed the next time.
func (w *scm) sweep(ctx context.Context) {
	for end := time.Now().Add(min(w.retry, 3*time.Second)); ; wait(ctx, w.look) {
		old := setAside(w.Program)
		for _, name := range old {
			_ = os.Remove(name)
		}
		if len(old) == 0 || time.Now().After(end) || ctx.Err() != nil {
			return
		}
	}
}

// forget has nothing to do: the service is out of the list.
func (w *scm) forget(context.Context) error { return nil }

// Messages are the last lines that came into the file since Fipni was last started from
// here.
func (w *scm) Messages(context.Context, time.Time) []string {
	// Fipni's own user may put anything there, and the administrator reads it.
	if info, err := os.Lstat(w.Log); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(w.Log)
	if err != nil {
		return nil
	}
	defer f.Close()
	return lastLines(f, w.from)
}
