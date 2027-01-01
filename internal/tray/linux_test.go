//go:build linux

package tray

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/service"
)

func TestTheProgramsAreWhereTheServicePutsThem(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d, err := thisDesktop(i18n.New("en"))
	if err != nil {
		t.Fatal(err)
	}
	if _, program := service.Typed(); d.(linux).own != program {
		t.Errorf("under its own user it is %s, and the tray looks at %s", program, d.(linux).own)
	}
	me, err := service.JustMe(os.Getenv)
	if err != nil {
		t.Skip(err)
	}
	if at := me.Where().Program; d.(linux).mine != at {
		t.Errorf("for one person it is %s, and the tray looks at %s", at, d.(linux).mine)
	}
}

func script(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+text+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// The administrator's rights are only asked for the installed program, and with the system's
// own window.
func TestAskingForThePassword(t *testing.T) {
	was := pkexec
	defer func() { pkexec = was }()
	said := filepath.Join(t.TempDir(), "said")
	own := program{"/usr/local/bin/fipni", true}
	for code, want := range map[string]error{"0": nil, "126": errDismissed, "127": errNobody} {
		pkexec = script(t, "pkexec", `echo "$@" >'`+said+`'; exit `+code)
		if err := (linux{}).do(own, "service", "stop"); !errors.Is(err, want) {
			t.Errorf("it ended with %s: %v", code, err)
		}
	}
	if text, _ := os.ReadFile(said); string(text) != "--disable-internal-agent /usr/local/bin/fipni service stop\n" {
		t.Errorf("it was asked for %q", text)
	}
	pkexec = script(t, "pkexec", "exit 1")
	if err := (linux{}).do(own, "service", "stop"); err == nil || errors.Is(err, errDismissed) || errors.Is(err, errNobody) {
		t.Errorf("Fipni did not stop: %v", err)
	}
	pkexec = "/not/there"
	if err := (linux{}).do(own, "service", "stop"); !errors.Is(err, errNobody) {
		t.Errorf("a system without it: %v", err)
	}
	// One's own needs nobody's rights.
	os.Remove(said)
	pkexec = script(t, "pkexec", `echo asked >'`+said+`'`)
	if err := (linux{}).do(program{script(t, "fipni", `[ "$*" = "service stop --just-me" ]`), false}, "service", "stop", "--just-me"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(said); err == nil {
		t.Error("it asked for a password to stop the person's own Fipni")
	}
}

// pkexec does not tell why nobody was allowed: there is no window for it, the password was wrong
// three times, or this person may not be the administrator. So the words must fit each.
func TestTheWordsWhenNobodyWasAllowed(t *testing.T) {
	for lang, wrong := range map[string]string{"en": "No window can ask", "es": "ninguna ventana puede"} {
		text := i18n.New(lang)
		if said := text.T("tray_type", "sudo fipni service stop") + text.Error(errNobody); strings.Contains(said, wrong) || !strings.Contains(said, "sudo fipni service stop") {
			t.Errorf("%s: %s", lang, said)
		}
	}
}

// xdg-open says with its exit code that it found no browser. Where it stays until the browser is
// closed, nobody waits for that.
func TestOpenAPage(t *testing.T) {
	for text, c := range map[string]struct {
		works bool
		most  time.Duration
	}{
		`[ "$*" = http://127.0.0.1:1/web/ ]`: {true, time.Second},
		"exit 3":                             {false, time.Second},
		"sleep 0.3; exit 4":                  {false, time.Second},
		"exec sleep 10":                      {true, 4 * time.Second},
	} {
		t.Run(text, func(t *testing.T) {
			t.Setenv("PATH", filepath.Dir(script(t, "xdg-open", text))+":"+os.Getenv("PATH"))
			begun := time.Now()
			if err := (linux{}).open("http://127.0.0.1:1/web/"); (err == nil) != c.works {
				t.Errorf("%v", err)
			}
			if took := time.Since(begun); took > c.most {
				t.Errorf("it took %v", took)
			}
		})
	}
	t.Setenv("PATH", t.TempDir())
	if err := (linux{}).open("http://127.0.0.1:1/web/"); err == nil {
		t.Error("there is no xdg-open")
	}
}

func TestAskTheProgram(t *testing.T) {
	text, err := linux{}.ask(t.Context(), program{script(t, "fipni", `echo "$@"; echo a warning >&2`), true}, "service", "status", "--json")
	if err != nil || string(text) != "service status --json\n" {
		t.Errorf("%q, %v", text, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (linux{}).ask(ctx, program{script(t, "fipni", "sleep 20"), true}); err == nil {
		t.Error("it waits for one that does not answer")
	}
}

func TestWhatToType(t *testing.T) {
	for want, got := range map[string]string{
		"sudo /usr/local/bin/fipni service stop":    typed(program{"/usr/local/bin/fipni", true}, true, "service stop"),
		"/usr/local/bin/fipni service status":       typed(program{"/usr/local/bin/fipni", true}, false, "service status"),
		"/home/me/.local/bin/fipni service restart": typed(program{"/home/me/.local/bin/fipni", false}, true, "service restart"),
		`'/home/it'\''s me/fipni' service stop`:     typed(program{"/home/it's me/fipni", false}, true, "service stop"),
	} {
		if got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

func TestTheFileForTheLogin(t *testing.T) {
	a := autostart{filepath.Join(t.TempDir(), "new", "autostart", "fipni-tray.desktop"), i18n.New("en")}
	const program = `/home/me/a "b" $c 100% \d/fipni-tray`
	is := func(when string, something, this bool) {
		t.Helper()
		if s, own := a.has(program); s != something || own != this {
			t.Errorf("%s: something %v, this %v", when, s, own)
		}
	}
	is("no file", false, false)
	if err := a.remove(); err != nil {
		t.Errorf("there is nothing to remove: %v", err)
	}
	if err := a.write(program); err != nil {
		t.Fatal(err)
	}
	is("written", true, true)
	text, err := os.ReadFile(a.file)
	if err != nil || !strings.Contains(string(text), "\n"+`Exec="/home/me/a \\"b\\" \\$c 100%% \\\\d/fipni-tray"`+"\n") {
		t.Errorf("%v\n%s", err, text)
	}
	for how, change := range map[string]string{"KDE": "Hidden=true", "GNOME": "X-GNOME-Autostart-enabled=false"} {
		if err := os.WriteFile(a.file, append(text, change+"\n"...), 0o644); err != nil {
			t.Fatal(err)
		}
		is("turned off by "+how, false, false)
	}
	if err := os.WriteFile(a.file, []byte("[Desktop Entry]\nExec=/another\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	is("the person's own entry", true, false)
	if err := a.write("/home/me\nExec=/bin/evil"); err == nil {
		t.Error("a name with a line break is written into the file")
	}
	if err := a.remove(); err != nil {
		t.Error(err)
	}
	is("removed", false, false)
}

func TestNoDesktop(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/not/there")
	var said strings.Builder
	if code := Main(t.Context(), nil, func(string) string { return "" }, &said); code != 1 || said.String() != "There is no desktop here to show an icon on.\n" {
		t.Errorf("exit %d, %q", code, said.String())
	}
	said.Reset()
	if code := Main(t.Context(), []string{"--help"}, func(string) string { return "" }, &said); code != 2 || !strings.HasPrefix(said.String(), "Usage: fipni-tray [--open]\n") {
		t.Errorf("exit %d, %q", code, said.String())
	}
}

func TestOpenAppFallbackOnLinux(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "opened")
	xdg := filepath.Join(dir, "xdg-open")
	if err := os.WriteFile(xdg, []byte("#!/bin/sh\necho \"$*\" >'"+out+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Only xdg-open is on PATH (no chromium/chrome/edge): openApp falls back to xdg-open.
	t.Setenv("PATH", dir)
	if err := (linux{}).openApp("http://127.0.0.1:8765/web/"); err != nil {
		t.Fatalf("openApp fallback: %v", err)
	}
	got, err := os.ReadFile(out)
	if err != nil || string(got) != "http://127.0.0.1:8765/web/\n" {
		t.Errorf("fallback wrote %q, %v", got, err)
	}
}

// bus starts a line between programs (D-Bus) that only this test uses, and connects to it.
func bus(t *testing.T) (daemon *exec.Cmd, line *dbus.Conn) {
	t.Helper()
	path, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("this needs dbus-daemon")
	}
	at := filepath.Join(t.TempDir(), "bus")
	daemon = exec.Command(path, "--session", "--nofork", "--nopidfile", "--address=unix:path="+at)
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = daemon.Process.Kill(); _ = daemon.Wait() })
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+at)
	for range 100 {
		if line, err = dbus.Connect("unix:path=" + at); err == nil {
			t.Cleanup(func() { line.Close() })
			return daemon, line
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal(err)
	return nil, nil
}

// notes is a stand-in for what shows messages on a desktop.
type notes chan string

func (n notes) Notify(_ string, _ uint32, _, title, text string, _ []string, _ map[string]dbus.Variant, _ int32) (uint32, *dbus.Error) {
	n <- title + ": " + text
	return 1, nil
}

// A login over the network, or on a computer without a screen, has the line between programs
// too. That is no desktop, and it is said at once.
func TestALoginWithoutAScreen(t *testing.T) {
	const noDesktop = "There is no desktop here to show an icon on."
	daemon, line := bus(t)
	text := i18n.New("en")
	// The name of one that is gone is free a moment later.
	free := func() {
		t.Helper()
		for range 200 {
			var held bool
			if err := line.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, ourName).Store(&held); err != nil {
				t.Fatal(err)
			}
			if !held {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the name is still taken")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	from := time.Now()
	if _, _, err := begin(t.Context(), text); err == nil || err.Error() != noDesktop {
		t.Errorf("no screen: %v", err)
	}
	if took := time.Since(from); took > placeWait/2 {
		t.Errorf("it says so only after %v", took)
	}
	// Somebody who comes in over the network may have a desktop there, with a place for it.
	free()
	if _, err := line.RequestName(showsThem, 0); err != nil {
		t.Fatal(err)
	}
	if _, end, err := begin(t.Context(), text); err != nil {
		t.Errorf("there is a place, and no screen is named: %v", err)
	} else {
		end()
	}
	if _, err := line.ReleaseName(showsThem); err != nil {
		t.Fatal(err)
	}

	// With a screen of either kind it waits for the place. The login ends in that time.
	for i, screen := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
		t.Setenv(screen, "one")
		free()
		if i == 1 {
			go func() {
				time.Sleep(time.Second)
				_ = daemon.Process.Kill()
			}()
		}
		ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		from := time.Now()
		_, _, err := begin(ctx, text)
		cancel()
		if took := time.Since(from); err == nil || err.Error() != noDesktop || took < 500*time.Millisecond {
			t.Errorf("%s: %v after %v", screen, err, took)
		}
		t.Setenv(screen, "")
	}
}

func TestAPlaceForTheIcon(t *testing.T) {
	was := placeWait
	defer func() { placeWait = was }()
	daemon, line := bus(t)
	text := i18n.New("en")
	shown := make(notes, 1)
	if err := line.Export(shown, "/org/freedesktop/Notifications", "org.freedesktop.Notifications"); err != nil {
		t.Fatal(err)
	}
	if _, err := line.RequestName("org.freedesktop.Notifications", 0); err != nil {
		t.Fatal(err)
	}

	t.Setenv("DISPLAY", ":99")
	placeWait = 200 * time.Millisecond
	if _, _, err := begin(t.Context(), text); err == nil || !strings.Contains(err.Error(), "has no place for icons") {
		t.Fatalf("no place: %v", err)
	}
	select {
	case said := <-shown:
		if !strings.HasPrefix(said, "Fipni: This desktop has no place") {
			t.Errorf("it says %q", said)
		}
	case <-time.After(5 * time.Second):
		t.Error("nothing is said on the desktop")
	}

	// It comes a moment later, as at a login.
	placeWait = 20 * time.Second
	go func() {
		time.Sleep(300 * time.Millisecond)
		_, _ = line.RequestName(showsThem, 0)
	}()
	ctx, end, err := begin(t.Context(), text)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := begin(t.Context(), text); !errors.Is(err, errAlready) {
		t.Errorf("a second one: %v", err)
	}
	end()
	for range 100 { // the name is free a moment after the first one is gone
		if ctx, end, err = begin(t.Context(), text); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("the first one is gone: %v", err)
	}
	defer end()
	if ctx.Err() != nil {
		t.Error("it is over at once")
	}
	_ = daemon.Process.Kill()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Error("the person logged out, and it goes on")
	}
}
