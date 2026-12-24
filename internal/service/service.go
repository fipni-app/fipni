// Package service makes Fipni a service: a program that the computer starts by
// itself, and starts again when it stops with an error. It does the work of
// "fipni service"; the words for the person are in internal/cli.
//
// There are two kinds. OwnUser runs Fipni as a user of its own, which agents
// cannot act as, so approvals are real; the administrator installs it. JustMe
// runs it as the person, without the administrator, and protects less.
//
// Linux with systemd has it, macOS with launchd, and Windows. What must hold on every
// system is in installer.go, what the first two have in common in unix.go, what only
// systemd does in linux.go, and what only launchd does in launchd.go. What Windows' own
// starter of services does is in scm.go, its list of tasks for JustMe in task.go, who may do
// what with a file there in access.go, and how Windows is asked in windows.go and
// task_windows.go. How Fipni runs as a service is in run.go.
package service

import (
	"context"
	_ "embed"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Name is what the service is called, and the user that Fipni gets for itself.
const Name = "fipni"

// Label is what the service is called on a Mac, where every one has a name that
// begins with its maker's.
const Label = "io.github.fipni-app.fipni"

// Where the service under its own user keeps its things on Linux. The service file
// below has the same places written in it (a test compares them).
const (
	ownProgram = "/usr/local/bin/fipni"
	ownHome    = "/var/lib/fipni"
	ownFile    = "/etc/systemd/system/" + unit
	unit       = Name + ".service"
)

// The same on a Mac: one folder that only the administrator can change. Not
// /usr/local/bin, which Homebrew gives to the person on a Mac with an Intel
// processor: whatever runs as the person could put another program there.
const (
	macTop     = "/Library/Fipni"
	macProgram = macTop + "/fipni"
	macHome    = macTop + "/home"
	macLog     = macTop + "/fipni.log"
	macFile    = "/Library/LaunchDaemons/" + Label + ".plist"
)

var (
	//go:embed fipni.service
	ownText string
	//go:embed just-me.service
	justMeText string
)

// The answers that "fipni service" tells apart.
var (
	ErrNotHere      = i18n.Err("err_service_not_here")
	ErrNotInstalled = i18n.Err("err_service_not_installed")
	ErrStopped      = i18n.Err("err_service_stopped") // Fipni was started, and stopped again
	ErrSlow         = i18n.Err("err_service_slow")    // Fipni runs, but does not answer yet
)

// Service is Fipni as a service of one kind, on this computer.
type Service interface {
	Where() Places
	State(ctx context.Context) (State, error)
	// Install puts the program and the service file in place and starts Fipni, or
	// puts a newer program in the place of the one there. It looks at everything it
	// can before it changes anything, and tells each change as it is made. data is
	// the data folder the person named, or "".
	Install(ctx context.Context, lang, data string, say Say) (Done, error)
	// Restart starts Fipni again, or for the first time, and waits until it takes
	// connections. It gives the addresses.
	Restart(ctx context.Context) ([]string, error)
	// Stop stops Fipni until somebody starts it, or until the computer does, or the
	// person's next login.
	Stop(ctx context.Context) error
	// Listens gives the addresses that a Fipni in this state takes connections at, or
	// none when that cannot be told.
	Listens(state State) []string
	// Uninstall stops Fipni for good and removes the service file, and nothing
	// else. When a person had changed that file it is kept under another name.
	Uninstall(ctx context.Context) (kept string, err error)
	// Messages are the last lines that Fipni and the system wrote since then.
	Messages(ctx context.Context, since time.Time) []string
}

// Places says where a service keeps its things.
type Places struct {
	Own     bool   // Fipni has a user of its own
	Program string // the installed program
	File    string // the service file
	Home    string // the own user's folder, which holds the data folder and the backups
	Data    string // the data folder; "" when a changed service file does not say
	Log     string // the file that Fipni's messages go to; "" where the system keeps them
	Top     string // the folder that holds all of these, or on Windows the program; "" where they are apart

	Commands
}

// Commands are what a person types about a service, in this system's own way.
type Commands struct {
	AsOwn    string // goes before a command that Fipni's own user is to run
	Messages string // shows what Fipni wrote
	TurnOn   string // has it start by itself again
	Mend     string // gives the service file back to its owner alone; "" where that does not matter
	Always   string // has a person's own one run without a login; "" where that cannot be had
	Delete   string // lines that delete what uninstalling leaves of Fipni's own user
	Firewall string // has the system let other computers in, before the port; "" where that is not needed
	Warning  string // the name of a message: what this system does not hold back; "" for nothing
	Words    string // see the function of that name
	Stays    bool   // the administrator's window is still the person's, who can have this one from there too
}

// On Linux, sudo gives the command the home folder of the user it runs as. On a Mac
// it leaves the person's, unless it is told with -H: Apple's list of what to keep has
// HOME in it. Fipni would look for its data there.
const (
	asOwn    = "sudo -u " + Name
	macAsOwn = "sudo -H -u " + Name
)

// Typed is Fipni under its own user as a person types it on this system: the
// program, and what goes before it for a command that Fipni's user is to run. On Windows
// that is nothing: the administrator runs those, in the folder of the program.
func Typed() (before, program string) {
	switch runtime.GOOS {
	case "darwin":
		return macAsOwn, macProgram
	case "windows":
		return "", windowsTyped
	}
	return asOwn, ownProgram
}

// Words ends the name of a message that says something in this system's own way, where
// that is not what the others say.
func Words() string {
	if runtime.GOOS == "windows" {
		return windowsWords
	}
	return ""
}

// State is how the service is at one moment.
type State struct {
	Installed bool
	Is        string    // one of the words below
	Since     time.Time // when it began to run; zero when it does not
	Starts    string    // one of the words below
	NoFile    bool      // its service file is not there; the system may still have the service
	pid       int
}

// What State.Is and State.Starts can be. They end the names of messages.
const (
	Running  = "running"
	Starting = "starting"
	Retrying = "retrying" // it stopped with an error, and will be started again
	Failed   = "failed"
	Stopped  = "stopped"

	WithComputer = "with_computer"
	AtLogin      = "at_login"
	Never        = "never"
)

// Done is what Install did.
type Done struct {
	New     bool     // Fipni had not run as this service before
	Same    bool     // there was nothing to do, and nothing was done
	Listens []string // the addresses Fipni takes connections at
}

// Say tells the person one thing that was done: a message and what goes in its
// blanks.
type Say func(key string, args ...any)

// Lines in a service file that hold a choice made when it was written. A file
// that differs only in these is not one that a person changed.
const (
	langLine = `Environment=FIPNI_LANG=`
	dataLine = `Environment="FIPNI_DATA=`
)

// ownUnit is the service file for the own user, in a language.
func ownUnit(lang string) string {
	return strings.Replace(ownText, langLine+"en\n", langLine+lang+"\n", 1)
}

// justMeUnit is the service file for one person.
func justMeUnit(program, data, lang string) string {
	return strings.NewReplacer("@PROGRAM@", escaped.Replace(program), "@DATA@", escaped.Replace(data),
		langLine+"en\n", langLine+lang+"\n").Replace(justMeText)
}

// Inside quotes in a service file these three have a meaning of their own, and
// stand for themselves when written so. unescaped is the way back.
var (
	escaped   = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`)
	unescaped = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `%%`, `%`)
)

// dataIn is the data folder that a service file names, or "" when it names none
// in the way Fipni writes it.
func dataIn(text string) string {
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), dataLine); ok && strings.HasSuffix(rest, `"`) {
			return unescaped.Replace(strings.TrimSuffix(rest, `"`))
		}
	}
	return ""
}

// differs says whether two service files would run Fipni differently, apart from
// the choices made when each was written. Comments and empty lines do not count.
func differs(a, b string) bool {
	return strings.Join(counting(a), "\n") != strings.Join(counting(b), "\n")
}

// directives are the lines of a service file that say something, each whole: one
// that ends with a "\" goes on in the next.
func directives(text string) []string {
	var lines []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if last := len(lines) - 1; last >= 0 && strings.HasSuffix(lines[last], `\`) {
			lines[last] = strings.TrimSuffix(lines[last], `\`) + " " + line
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

func counting(text string) []string {
	return slices.DeleteFunc(directives(text), func(line string) bool {
		// With something else on the same line, it says more than the language.
		lang := strings.HasPrefix(line, langLine) && !strings.Contains(line, " ")
		return lang || strings.HasPrefix(line, dataLine)
	})
}
