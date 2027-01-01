//go:build linux || windows

package tray

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/logo"
)

var (
	errAlready   = i18n.Err("err_tray_already") // no mistake: what the person wanted is there
	errNoDesktop = i18n.Err("err_tray_no_desktop")
)

// How long the icon may take to come, once there is a place for it.
const readyWait = 15 * time.Second

// parseArgs reads fipni-tray's command-line options. Only an optional --open is accepted.
func parseArgs(args []string) (openOnStart, ok bool) {
	switch len(args) {
	case 0:
		return false, true
	case 1:
		return args[0] == "--open", args[0] == "--open"
	default:
		return false, false
	}
}

// openWhenAlready handles launching fipni-tray when an icon is already running.
// With --open it opens Fipni's web page directly when Fipni is running; otherwise
// it tells the person the icon is already there.
func openWhenAlready(ctx context.Context, desk desktop, answers func(context.Context) bool, openOnStart bool, text i18n.Printer, stderr io.Writer) int {
	if openOnStart {
		if st := look(ctx, desk, answers); st.web != "" {
			if err := desk.open(st.web); err != nil {
				say(stderr, text.T("tray_open_failed", st.web))
				return 1
			}
			return 0
		}
	}
	say(stderr, text.T(text.Pick("err_tray_already", words)))
	return 0
}

// Main shows the icon until the person closes it, or logs out. It gives the exit code.
func Main(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	text := i18n.New(language(getenv))
	openOnStart, ok := parseArgs(args)
	if !ok {
		say(stderr, text.T("tray_usage"))
		return 2
	}
	failed := func(err error) int {
		say(stderr, text.Error(err))
		return 1
	}
	desk, err := thisDesktop(text)
	if err != nil {
		return failed(err)
	}
	ctx, end, err := begin(ctx, text)
	if errors.Is(err, errAlready) {
		return openWhenAlready(ctx, desk, answers, openOnStart, text, stderr)
	}
	if err != nil {
		if errors.Is(err, errNoDesktop) {
			fmt.Fprintln(stderr, text.Error(err)) // nobody would see a window there either
			return 1
		}
		return failed(err)
	}
	defer end()
	if err := desk.renew(); err != nil {
		fmt.Fprintln(stderr, text.Error(err)) // the older copy goes on, and so does this
	}

	clicks := make(chan click, 1)
	a := &app{desk: desk, text: text, now: time.Now, answers: answers, openOnStart: openOnStart}
	ready := make(chan bool)
	go func() {
		// Without a place for it, the library waits for ever, with no icon and no word. And one
		// that nobody sees would keep the next one away.
		if !inTime(ctx, ready) {
			if ctx.Err() != nil {
				os.Exit(0) // the person did not want to wait
			}
			fmt.Fprintln(stderr, text.Error(errNoDesktop))
			os.Exit(1)
		}
	}()
	systray.SetTitle("Fipni") // before the rest: it is also what the desktop knows the icon by
	systray.Run(func() {
		close(ready)
		m := newMenu(text, clicks, end)
		go a.run(ctx, clicks, m.show)
		go func() {
			// What is set while the library still connects to the desktop is lost now and then.
			time.Sleep(2 * time.Second)
			m.again()
		}()
		go func() {
			<-ctx.Done()
			systray.Quit()
		}()
	}, nil)
	return 0
}

// inTime waits for the icon, but not for ever, and not longer than the person wants.
func inTime(ctx context.Context, ready <-chan bool) bool {
	select {
	case <-ready:
		return true
	case <-ctx.Done():
	case <-time.After(readyWait):
	}
	return false
}

// answers says whether a Fipni takes connections at the usual address. It is in this file, as
// on a Mac nothing asks yet.
func answers(ctx context.Context) bool { return answersAt(ctx, "http://"+usual) }

// menu is what the desktop shows. Only what changed is given to it, as an open menu may
// flicker or close otherwise.
type menu struct {
	text i18n.Printer

	mu                                   sync.Mutex
	last                                 view
	line, note, web, webApp, turn, login *systray.MenuItem
}

func newMenu(text i18n.Printer, clicks chan<- click, end func()) *menu {
	m := &menu{text: text, last: view{icon: logo.Off, line: text.T("tray_asking")}}
	m.line = systray.AddMenuItem(m.last.line, "")
	m.line.Disable()
	m.note = systray.AddMenuItem("", "")
	m.note.Disable()
	m.note.Hide()
	systray.AddSeparator()
	m.web = systray.AddMenuItem(text.T("tray_open"), "")
	m.web.Disable()
	m.webApp = systray.AddMenuItem(text.T("tray_open_app"), "")
	m.webApp.Disable()
	m.turn = systray.AddMenuItem(text.T("tray_turn_on"), "")
	m.turn.Disable()
	m.login = systray.AddMenuItemCheckbox(text.T("tray_login"), "", false)
	systray.AddSeparator()
	closing := systray.AddMenuItem(text.T("tray_close"), "")
	setIcon(m.last.icon)
	systray.SetTooltip(m.last.line)

	// The library drops a click that nobody waits for. So each has its own that does.
	on := func(from <-chan struct{}, what click) {
		for range from {
			select {
			case clicks <- what:
			case <-time.After(time.Second): // whoever takes them is gone
			}
		}
	}
	go on(m.web.ClickedCh, clickWeb)
	go on(m.webApp.ClickedCh, clickWebApp)
	go on(m.turn.ClickedCh, clickTurn)
	go on(m.login.ClickedCh, clickLogin)
	go on(systray.TrayOpenedCh, opened)
	go func() {
		<-closing.ClickedCh
		end()
	}()
	return m
}

func (m *menu) show(v view) {
	m.mu.Lock()
	defer m.mu.Unlock()
	was := m.last
	m.last = v
	if v.icon != was.icon {
		setIcon(v.icon)
	}
	if v.line != was.line {
		m.line.SetTitle(plain(v.line))
		systray.SetTooltip(v.line)
	}
	if v.note != was.note {
		m.note.SetTitle(plain(v.note))
		if v.note == "" {
			m.note.Hide()
		} else {
			m.note.Show()
		}
	}
	able(m.web, v.web != "")
	able(m.webApp, v.web != "")
	if v.turn != "" && v.turn != was.turn {
		m.turn.SetTitle(m.text.T(map[string]string{turnOn: "tray_turn_on", turnOff: "tray_turn_off"}[v.turn]))
	}
	able(m.turn, v.turn != "" && !v.busy)
	if v.login != m.login.Checked() {
		if v.login {
			m.login.Check()
		} else {
			m.login.Uncheck()
		}
	}
}

// again gives the desktop the picture and its words once more.
func (m *menu) again() {
	m.mu.Lock()
	defer m.mu.Unlock()
	setIcon(m.last.icon)
	systray.SetTooltip(m.last.line)
}

// plain has a menu show a text as it is. In a menu, one character has the next one underlined,
// and is not shown itself: it could be one of a command that the person is to type.
func plain(text string) string { return strings.ReplaceAll(text, underlines, underlines+underlines) }

func able(item *systray.MenuItem, is bool) {
	switch {
	case is && item.Disabled():
		item.Enable()
	case !is && !item.Disabled():
		item.Disable()
	}
}

func setIcon(name string) {
	if runtime.GOOS == "windows" {
		systray.SetIcon(logo.ICO(name))
		return
	}
	systray.SetIcon(logo.PNG(name))
}

// there are those of the two programs that are installed.
func there(own, mine string) []program {
	var all []program
	for _, p := range []program{{own, true}, {mine, false}} {
		if is, err := os.Stat(p.path); err == nil && is.Mode().IsRegular() {
			all = append(all, p)
		}
	}
	return all
}
