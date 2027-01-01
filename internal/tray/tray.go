// Package tray is the icon in the corner of the screen: it shows whether Fipni runs, opens the
// web page, and turns Fipni on and off.
//
// It is a program of its own, fipni-tray, and holds no key and nothing else of Fipni's: it
// cannot approve, read or write anything (a test compares what is built into it with a short
// list). It asks the installed program, as a person would who types the command, and what it
// shows is what that one says.
//
// How Fipni is and what the menu then says is in this file and in fipni.go, the tick for the
// login in login.go, the menu in menu.go, and what each system does in its own way in linux.go
// and windows.go. On a Mac there is no icon yet.
package tray

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/whocan"
	"github.com/fipni-app/fipni/logo"
)

// The words that the installed program is asked with, to turn Fipni on and off.
const (
	turnOn  = "restart"
	turnOff = "stop"
)

// view is what the icon and its menu show.
type view struct {
	icon  string // which picture of the logo
	line  string // how Fipni is
	note  string // what else there is to say; "" for nothing
	web   string // the address of the web page; "" when there is none to open
	turn  string // what a click would do, one of the words above; "" when it cannot do that
	busy  bool   // it is being done
	login bool   // the icon starts with the login
}

// How often Fipni is asked how it is. It is also asked when somebody opens the menu, where the
// system tells that.
const every = 10 * time.Second

// What a person can click on.
type click int

const (
	opened click = iota // the menu itself
	clickWeb
	clickWebApp
	clickTurn
	clickLogin
)

// desktop is what differs from system to system.
type desktop interface {
	// programs are the places where an installed Fipni is, the one under its own user first.
	programs() []program
	// ask runs an installed program and gives what it printed.
	ask(ctx context.Context, p program, args ...string) ([]byte, error)
	// do runs an installed program and waits for its end. For the one under its own user, the
	// system asks the person for a password first, or whether they agree.
	do(p program, args ...string) error
	// open shows an address in the person's browser.
	open(address string) error
	// openApp shows an address in a standalone browser app window when available,
	// falling back to open.
	openApp(address string) error
	login
}

// login is whether the system starts the icon when the person logs in.
type login interface {
	starts() bool
	setStarts(on bool) error
	renew() error
}

// What desktop.do says when it is not the program that failed.
var (
	errDismissed = i18n.Err("tray_dismissed") // the person closed the window: that is an answer
	errNobody    = i18n.Err("tray_nobody")    // nothing here can ask for a password, or it was refused
)

// changeable gives the first file or folder that lets somebody other than the administrator put
// another program in the place of this one, or "" when there is none. Tests replace it.
var changeable = whocan.Changeable

// openToOthers is why the installed program was not run as the administrator: this can be
// changed by somebody else.
type openToOthers string

func (o openToOthers) Error() string { return string(o) }

// app is the tray while it runs. Only run changes it.
type app struct {
	desk desktop
	text i18n.Printer
	now  func() time.Time
	// answers says whether a Fipni takes connections at the usual address.
	answers func(ctx context.Context) bool

	is          status
	doing       string // what is being done: one of the words above
	note        string // what came of the last click, when there is something to say
	want        string // how Fipni is when that note is out of date
	openOnStart bool   // open the web page once as soon as Fipni is found running
}

// run asks how Fipni is, over and over, does what is clicked, and shows each change. It ends
// with ctx.
func (a *app) run(ctx context.Context, clicks <-chan click, show func(view)) {
	looked, done := make(chan status, 1), make(chan error, 1)
	looking := false // it is being asked now
	again := false   // and once more after that
	old := false     // Fipni was turned on or off since it was asked
	look := func() {
		// Not while it is being turned on or off: the answer would be old when it comes.
		if a.doing != "" {
			return
		}
		if looking {
			again = true
			return
		}
		looking = true
		go func() { looked <- look(ctx, a.desk, a.answers) }()
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	var last view
	look()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !looking { // an answer may take longer than that, and is shown all the same
				look()
			}
		case is := <-looked:
			late, more := old, again
			looking, again, old = false, false, false
			if more {
				look()
			}
			if late {
				continue
			}
			a.is = is
			if a.want != "" && is.state.Is == a.want {
				a.note, a.want = "", ""
			}
			if a.openOnStart && is.web != "" {
				a.openOnStart = false
				a.openPage()
			}
		case err := <-done:
			a.ended(err)
			look()
		case c := <-clicks:
			switch c {
			case opened:
				look()
			case clickWeb:
				a.openPage()
			case clickWebApp:
				a.openAppPage()
			case clickTurn:
				if a.begin() {
					old = looking
					word, p := a.doing, a.is.program
					go func() { done <- a.do(p, word) }()
				}
			case clickLogin:
				a.note, a.want = "", ""
				if err := a.desk.setStarts(!a.desk.starts()); err != nil {
					a.note = a.text.T("tray_login_failed", a.text.Error(err))
				}
			}
		}
		if v := a.view(); v != last {
			last = v
			show(v)
		}
	}
}

// do has the installed program turn Fipni on or off. The one under Fipni's own user is run as the
// administrator for that, so it must be the program that the administrator put there. It is
// looked at each time, just before.
func (a *app) do(p program, word string) error {
	if p.own {
		if path, err := changeable(p.path); err != nil {
			return err
		} else if path != "" {
			return openToOthers(path)
		}
	}
	return a.desk.do(p, a.command(p, word)...)
}

// command is what the installed program is told.
func (a *app) command(p program, word string) []string {
	args := []string{"service", word}
	if !p.own {
		args = append(args, "--just-me")
	}
	return args
}

func (a *app) openPage() {
	v := a.view()
	if v.web == "" {
		return
	}
	a.note, a.want = "", ""
	if err := a.desk.open(v.web); err != nil {
		a.note = a.text.T("tray_open_failed", v.web)
	}
}

func (a *app) openAppPage() {
	v := a.view()
	if v.web == "" {
		return
	}
	a.note, a.want = "", ""
	if err := a.desk.openApp(v.web); err != nil {
		a.note = a.text.T("tray_open_failed", v.web)
	}
}

// begin takes the wish to turn Fipni on or off, unless there is none to do that with, or it is
// being done.
func (a *app) begin() bool {
	turn := a.view().turn
	if turn == "" || a.doing != "" {
		return false
	}
	a.doing, a.note, a.want = turn, "", ""
	return true
}

// ended says what came of it. That it worked is not said: the icon shows how Fipni is.
func (a *app) ended(err error) {
	word := a.doing
	a.doing = ""
	if err == nil || errors.Is(err, errDismissed) {
		return
	}
	a.want = map[string]string{turnOn: isRunning, turnOff: isStopped}[word]
	var others openToOthers
	if errors.As(err, &others) {
		a.note = a.text.T("tray_changeable", string(others)) // and not what to type: that would be the same
		return
	}
	key := "tray_failed"
	if errors.Is(err, errNobody) {
		key = "tray_type"
	}
	a.note = a.text.T(a.pick(key), a.typed(a.is.program, word))
}

// view is what there is to show now.
func (a *app) view() view {
	v := view{icon: logo.Off, note: a.note, login: a.desk.starts(), web: a.is.web}
	state := a.is.state
	switch state.Is {
	case isRunning:
		v.icon, v.turn = logo.On, turnOff
		v.line = a.text.T("tray_running", since(state.Since, a.now()))
		if state.Since.IsZero() {
			v.line = a.text.T("tray_runs")
		}
	case isStarting:
		v.line, v.turn = a.text.T("tray_starting"), turnOff
	case isRetrying, isFailed:
		v.icon, v.line, v.turn = logo.Stopped, a.text.T("tray_stopped"), turnOn
		if v.note == "" {
			v.note = a.text.T(a.pick("tray_why"), a.typed(a.is.program, "status"))
		}
	case isStopped:
		v.line, v.turn = a.text.T("tray_off"), turnOn
	case byHand: // or in Docker: there is nothing here to turn it off with
		v.icon, v.line = logo.On, a.text.T("tray_by_hand")
	case notThere:
		v.line = a.text.T("tray_none")
	case notKnown:
		v.line = a.text.T("tray_unknown")
		if v.note == "" {
			v.note = a.text.T(a.pick("tray_why"), a.typed(a.is.program, "status"))
		}
	default:
		v.line = a.text.T("tray_asking")
	}
	switch a.doing {
	case turnOn:
		v.line, v.busy, v.web = a.text.T("tray_turning_on"), true, ""
	case turnOff:
		v.line, v.busy, v.web = a.text.T("tray_turning_off"), true, ""
	}
	return v
}

// typed is what a person would type for the same.
func (a *app) typed(p program, word string) string {
	args := a.command(p, word)
	if word == "status" {
		args = args[:2]
	}
	return typed(p, word != "status", strings.Join(args, " "))
}

// pick is the name of a message in this system's words, where it has its own.
func (a *app) pick(key string) string {
	if a.is.program.own {
		return a.text.Pick(key, words)
	}
	return key
}

// since is when Fipni began to run, on the person's own clock: the time, and the day when that
// was not today.
func since(t, now time.Time) string {
	t = t.In(now.Location())
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("2006-01-02 15:04")
}
