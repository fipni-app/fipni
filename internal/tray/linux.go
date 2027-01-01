//go:build linux

package tray

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/fipni-app/fipni/internal/i18n"
)

// words ends the names of messages that are said in this system's own way.
const words = ""

// underlines is what a menu does not show: see plain.
const underlines = "_"

// Where Fipni under its own user is. A test compares it with internal/service.
const ownProgram = "/usr/local/bin/fipni"

// pkexec asks the person for a password in the desktop's own window, and then runs one
// command as the administrator. It asks each time: "sudo" and "systemctl" would go on for
// some minutes without, and an agent could use those.
var pkexec = "/usr/bin/pkexec"

type linux struct {
	atLogin
	own, mine string
}

func thisDesktop(text i18n.Printer) (desktop, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	settings := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(settings) {
		settings = filepath.Join(home, ".config")
	}
	folder := filepath.Join(home, ".local", "bin")
	return linux{
		atLogin{autostart{filepath.Join(settings, "autostart", "fipni-tray.desktop"), text}, filepath.Join(folder, "fipni-tray"), self},
		ownProgram, filepath.Join(folder, "fipni"),
	}, nil
}

func (l linux) programs() []program { return there(l.own, l.mine) }

func (linux) ask(ctx context.Context, p program, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, p.path, args...)
	c.WaitDelay = time.Second
	return c.Output()
}

func (linux) do(p program, args ...string) error {
	if !p.own {
		return exec.Command(p.path, args...).Run()
	}
	// Without its own way of asking, which is in a terminal that nobody sees.
	err := exec.Command(pkexec, append([]string{"--disable-internal-agent", p.path}, args...)...).Run()
	var ended *exec.ExitError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errNobody
	case errors.As(err, &ended) && ended.ExitCode() == 126:
		return errDismissed
	case errors.As(err, &ended) && ended.ExitCode() == 127:
		return errNobody // no window for it, a wrong password, or no right to be asked: it does not say
	}
	return err
}

func (linux) open(address string) error {
	c := exec.Command("xdg-open", address)
	if err := c.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }()
	select {
	case err := <-ended:
		return err // it says when there is no browser
	case <-time.After(2 * time.Second):
		return nil // on some desktops it stays until the browser is closed
	}
}

func (l linux) openApp(address string) error {
	for _, bin := range []string{"chromium", "chromium-browser", "google-chrome", "microsoft-edge"} {
		if path, err := exec.LookPath(bin); err == nil {
			c := exec.Command(path, "--app="+address)
			if err := c.Start(); err == nil {
				go func() { _ = c.Wait() }()
				return nil
			}
		}
	}
	return l.open(address)
}

// typed is what a person types to have a program do something.
func typed(p program, rights bool, args string) string {
	command := p.path
	if strings.ContainsAny(command, " '\"\\$`") {
		command = "'" + strings.ReplaceAll(command, "'", `'\''`) + "'"
	}
	if p.own && rights {
		command = "sudo " + command
	}
	return command + " " + args
}

// say tells the person why there is no icon.
func say(stderr io.Writer, text string) { fmt.Fprintln(stderr, text) }

// language is the one that the person's system is set to.
func language(getenv func(string) string) string { return i18n.Detect(getenv) }

// autostart is a file in the folder that every desktop looks into at the login.
type autostart struct {
	file string
	text i18n.Printer
}

func (a autostart) has(program string) (something, this bool) {
	text, err := os.ReadFile(a.file)
	if err != nil {
		return false, false
	}
	for line := range strings.Lines(string(text)) {
		switch line = strings.TrimSpace(line); {
		case line == "Hidden=true" || line == "X-GNOME-Autostart-enabled=false":
			return false, false // the desktop's own way to turn it off
		case strings.HasPrefix(line, "Exec="):
			something, this = true, line == startLine(program)
		}
	}
	return something, this
}

func (a autostart) write(program string) error {
	if strings.ContainsFunc(program, func(r rune) bool { return r < ' ' }) {
		return i18n.Err("err_tray_in_the_way", program)
	}
	if err := os.MkdirAll(filepath.Dir(a.file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(a.file, []byte("[Desktop Entry]\nType=Application\nName=Fipni\nComment="+a.text.T("tray_entry")+"\n"+
		startLine(program)+"\nTerminal=false\n"), 0o644)
}

func (a autostart) remove() error {
	if err := os.Remove(a.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// startLine names a program in such a file. Inside the quotes four characters need a "\",
// which itself is written as two in every value; and "%" is written as two.
func startLine(program string) string {
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`).Replace(program)
	return `Exec="` + strings.ReplaceAll(quoted, `\`, `\\`) + `"`
}

// The names on the desktop's own line between programs (D-Bus): ours, so that there is one
// icon only, and that of whatever shows the icons.
const (
	ourName   = "io.github.fipni_app.fipni.Tray"
	showsThem = "org.kde.StatusNotifierWatcher"
)

// At the login, this may start before what shows the icons.
var placeWait = 20 * time.Second

// begin makes sure that there is one icon only, and a place to show it in. What it gives back
// ends with ctx, or with the desktop.
func begin(ctx context.Context, text i18n.Printer) (context.Context, context.CancelFunc, error) {
	line, err := dbus.SessionBusPrivateNoAutoStartup()
	if err != nil {
		return nil, nil, errNoDesktop
	}
	if err := place(ctx, line, text); err != nil {
		line.Close()
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-line.Context().Done(): // the person logged out
		case <-ctx.Done():
		}
		cancel()
		line.Close()
	}()
	return ctx, cancel, nil
}

// place takes our name, and waits for what shows the icons.
func place(ctx context.Context, line *dbus.Conn, text i18n.Printer) error {
	// A line that does not work is none, or it ended with the login.
	if err := errors.Join(line.Auth(nil), line.Hello()); err != nil {
		return errNoDesktop
	}
	got, err := line.RequestName(ourName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return errNoDesktop
	}
	if got != dbus.RequestNameReplyPrimaryOwner {
		return errAlready
	}
	for end := time.Now().Add(placeWait); ; time.Sleep(placeWait / 40) {
		var there bool
		if err := line.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, showsThem).Store(&there); err != nil {
			return errNoDesktop
		}
		if there {
			return nil
		}
		// The line alone is no desktop. Every login has one, also over the network and on a
		// computer without a screen, and the library finds it by itself. What only a desktop
		// has is a screen to draw on, and it names that to every program that it starts.
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return errNoDesktop
		}
		if time.Now().After(end) {
			err := i18n.Err("err_tray_no_place")
			tell(ctx, line, text.Error(err))
			return err
		}
	}
}

// tell shows a message on the desktop, for a person who started this without a terminal.
func tell(ctx context.Context, line *dbus.Conn, message string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = line.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").CallWithContext(ctx,
		"org.freedesktop.Notifications.Notify", 0, "Fipni", uint32(0), "", "Fipni", message,
		[]string{}, map[string]dbus.Variant{}, int32(-1)).Err
}
