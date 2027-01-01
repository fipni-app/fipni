package test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// panel is a stand-in for the part of a desktop that shows icons.
type panel chan dbus.Sender

func (p panel) RegisterStatusNotifierItem(_ string, from dbus.Sender) *dbus.Error {
	p <- from
	return nil
}

// layout is a menu as it goes over the line: a number, what it says, and what is in it.
type layout struct {
	ID    int32
	Has   map[string]dbus.Variant
	Items []dbus.Variant
}

// tray is a running icon, as the desktop sees it.
type tray struct {
	t    *testing.T
	item dbus.BusObject
	menu dbus.BusObject
}

func (r tray) items() []layout {
	r.t.Helper()
	var number uint32
	var top layout
	if err := r.menu.Call("com.canonical.dbusmenu.GetLayout", 0, int32(0), int32(-1), []string{}).Store(&number, &top); err != nil {
		r.t.Fatal(err)
	}
	var all []layout
	for _, v := range top.Items {
		var one layout
		if err := dbus.Store([]any{v.Value()}, &one); err != nil {
			r.t.Fatal(err)
		}
		all = append(all, one)
	}
	return all
}

// text is the menu as a person sees it, a line for each entry. What cannot be clicked is in
// brackets.
func (r tray) text() string {
	r.t.Helper()
	var all []string
	for _, i := range r.items() {
		if v, ok := i.Has["visible"]; ok && v.Value() == false {
			continue
		}
		label, _ := i.Has["label"].Value().(string)
		label = shownInMenu.Replace(label)
		switch {
		case i.Has["type"].Value() == "separator":
			label = "--"
		case i.Has["enabled"].Value() == false:
			label = "(" + label + ")"
		case i.Has["toggle-type"].Value() == "checkmark":
			label = fmt.Sprintf("[%v] %s", i.Has["toggle-state"].Value(), label)
		}
		all = append(all, label)
	}
	return strings.Join(all, "\n")
}

// shownInMenu is what a desktop makes of the text of an entry.
var shownInMenu = strings.NewReplacer("__", "_", "_", "")

func (r tray) click(label string) {
	r.t.Helper()
	for _, i := range r.items() {
		if i.Has["label"].Value() == label {
			if err := r.menu.Call("com.canonical.dbusmenu.Event", 0, i.ID, "clicked", dbus.MakeVariant(0), uint32(0)).Err; err != nil {
				r.t.Fatal(err)
			}
			return
		}
	}
	r.t.Fatalf("there is no %q in the menu:\n%s", label, r.text())
}

func (r tray) picture() []byte {
	r.t.Helper()
	v, err := r.item.GetProperty("org.kde.StatusNotifierItem.IconPixmap")
	if err != nil {
		r.t.Fatal(err)
	}
	var all []struct {
		W, H int32
		Pix  []byte
	}
	if err := dbus.Store([]any{v.Value()}, &all); err != nil || len(all) != 1 || all[0].W != 64 {
		r.t.Fatalf("the picture: %v, %d of them", err, len(all))
	}
	return all[0].Pix
}

// until waits for something that comes by itself.
func until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: not after 20 seconds", what)
		}
	}
}

// The real icon on a line of its own, with a desktop, a browser and an installed Fipni that
// are stand-ins: everything in the menu is clicked once.
func TestTheIconAndItsMenu(t *testing.T) {
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil && os.Getenv("GITHUB_ACTIONS") != "" {
		t.Fatal("this needs dbus-daemon, and would be left out here without a word")
	}
	if err != nil {
		t.Skip("this needs dbus-daemon")
	}
	if _, err := os.Stat("/usr/local/bin/fipni"); err == nil {
		t.Skip("a real Fipni is installed here, and would be shown and turned off")
	}
	// With a name that a menu would show in another way: "_" underlines what comes next.
	home := filepath.Join(t.TempDir(), "my_home")
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// It is off for as long as the file "off" is there.
	write(filepath.Join(bin, "fipni"), `#!/bin/sh
cd "`+home+`"
case "$*" in
"service status --json")
	if [ -e failed ]; then echo '[{"own":false,"is":"failed","starts":"at_login"}]'
	elif [ -e off ]; then echo '[{"own":false,"is":"stopped","starts":"at_login"}]'
	else echo '[{"own":false,"is":"running","since":"2020-02-03T04:05:06Z","starts":"at_login","listens":["127.0.0.1:4321"]}]'; fi ;;
"service stop --just-me") echo "$*" >>did; touch off ;;
"service restart --just-me") echo "$*" >>did; rm -f off failed ;;
*) echo "$*" >>did; exit 2 ;;
esac
`)
	tools := filepath.Join(home, "tools")
	if err := os.Mkdir(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(tools, "xdg-open"), "#!/bin/sh\necho \"$*\" >'"+home+"/opened'\n")
	write(filepath.Join(tools, "chromium"), "#!/bin/sh\necho \"$*\" >'"+home+"/opened-app'\n")

	program := filepath.Join(home, "fipni-tray")
	cmd := exec.Command("go", "build", "-o", program, "../cmd/fipni-tray")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}

	at := "unix:path=" + filepath.Join(home, "bus")
	desk := exec.Command(daemon, "--session", "--nofork", "--nopidfile", "--address="+at)
	if err := desk.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = desk.Process.Kill(); _ = desk.Wait() }()
	var line *dbus.Conn
	until(t, "the line is there", func() bool { line, err = dbus.Connect(at); return err == nil })
	defer line.Close()
	came := make(panel, 4)
	if err := line.Export(came, "/StatusNotifierWatcher", "org.kde.StatusNotifierWatcher"); err != nil {
		t.Fatal(err)
	}
	if _, err := line.RequestName("org.kde.StatusNotifierWatcher", 0); err != nil {
		t.Fatal(err)
	}

	// Each icon has a place of its own for its words: two that write at the same moment into one is a race.
	start := func() (*exec.Cmd, *bytes.Buffer) {
		c := exec.Command(program)
		c.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME=", "FIPNI_LANG=en", "TZ=UTC",
			"DBUS_SESSION_BUS_ADDRESS="+at, "PATH="+tools+":"+os.Getenv("PATH"))
		said := new(bytes.Buffer)
		c.Stderr = said
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		return c, said
	}
	icon, said := start()
	over := make(chan error, 1)
	go func() { over <- icon.Wait() }()
	defer func() { _ = icon.Process.Kill() }()
	var r tray
	select {
	case from := <-came:
		r = tray{t, line.Object(string(from), "/StatusNotifierItem"), line.Object(string(from), "/StatusNotifierItem/menu")}
	case <-time.After(20 * time.Second):
		t.Fatal("no icon came")
	}

	is := func(when, want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
			if got = r.text(); got == want {
				return
			}
		}
		t.Fatalf("%s: the menu is\n%s\n\nwant\n%s", when, got, want)
	}
	const rest = "\n[0] Start when I log in\n--\nClose this icon"
	const on = "(Fipni is running, since 2020-02-03 04:05)\n--\nOpen the web page\nOpen in app window\nTurn Fipni off" + rest
	is("it runs", on)
	// The library loses what it is given in its first moments, now and then: see menu.again.
	time.Sleep(2500 * time.Millisecond)
	pictures := map[string][]byte{"on": r.picture()}
	if v, err := r.item.GetProperty("org.kde.StatusNotifierItem.ToolTip"); err != nil || !strings.Contains(fmt.Sprint(v), "Fipni is running, since") {
		t.Errorf("the words at the icon: %v, %v", v, err)
	}

	r.click("Open the web page")
	until(t, "the page opens", func() bool {
		text, _ := os.ReadFile(filepath.Join(home, "opened"))
		return string(text) == "http://127.0.0.1:4321/web/\n"
	})
	r.click("Open in app window")
	until(t, "the page opens in app window", func() bool {
		text, _ := os.ReadFile(filepath.Join(home, "opened-app"))
		return string(text) == "--app=http://127.0.0.1:4321/web/\n"
	})
	r.click("Turn Fipni off")
	is("it is off", "(Fipni is off)\n--\n(Open the web page)\n(Open in app window)\nTurn Fipni on"+rest)
	pictures["off"] = r.picture()
	r.click("Turn Fipni on")
	is("it is on again", on)

	write(filepath.Join(home, "failed"), "")
	is("it stopped by itself", "(Fipni stopped by itself, with an error)\n(To see why, type in a terminal: "+bin+"/fipni service status)\n--\n(Open the web page)\n(Open in app window)\nTurn Fipni on"+rest)
	pictures["stopped"] = r.picture()
	if bytes.Equal(pictures["on"], pictures["off"]) || bytes.Equal(pictures["on"], pictures["stopped"]) || bytes.Equal(pictures["off"], pictures["stopped"]) {
		t.Error("two of the three pictures are the same")
	}
	r.click("Turn Fipni on")
	is("it is on once more", on)

	entry := filepath.Join(home, ".config", "autostart", "fipni-tray.desktop")
	r.click("Start when I log in")
	is("the tick", strings.Replace(on, "[0]", "[1]", 1))
	if text := read(t, entry); !strings.Contains(text, "\nExec=\""+bin+"/fipni-tray\"\n") {
		t.Errorf("the entry says\n%s", text)
	}
	if read(t, filepath.Join(bin, "fipni-tray")) != read(t, program) {
		t.Error("the copy is another program")
	}
	r.click("Start when I log in")
	is("no tick", on)
	if _, err := os.Stat(entry); err == nil {
		t.Error("the entry is still there")
	}

	second, secondSaid := start()
	ended := make(chan error, 1)
	go func() { ended <- second.Wait() }()
	select {
	case err := <-ended:
		if err != nil || !strings.Contains(secondSaid.String(), "The icon is there already.") {
			t.Errorf("a second icon: %v, %q", err, secondSaid.String())
		}
	case <-time.After(10 * time.Second):
		_ = second.Process.Kill()
		t.Error("there are two icons")
	}

	// The terminal that it was started from is closed.
	if err := icon.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	is("the terminal is closed", on)

	r.click("Close this icon")
	select {
	case err := <-over:
		if err != nil {
			t.Errorf("it is closed: %v\n%s", err, said.String())
		}
	case <-time.After(10 * time.Second):
		t.Error("the icon does not close")
	}
	if did := read(t, filepath.Join(home, "did")); did != "service stop --just-me\nservice restart --just-me\nservice restart --just-me\n" {
		t.Errorf("Fipni was told\n%s", did)
	}
}
