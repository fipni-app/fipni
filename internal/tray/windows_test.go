//go:build windows

package tray

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/service"
)

// ordinary has the tests run in an administrator's window too, as on the computers of GitHub.
func ordinary(t *testing.T) {
	was := tooMuch
	t.Cleanup(func() { tooMuch = was })
	tooMuch = func() bool { return false }
}

func TestTheProgramsAreWhereTheServicePutsThem(t *testing.T) {
	ordinary(t)
	d, err := thisDesktop(i18n.New("en"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		get  func() (service.Service, error)
		ours string
	}{
		{service.OwnUser, d.(pc).own},
		{func() (service.Service, error) { return service.JustMe(os.Getenv) }, d.(pc).mine},
	} {
		s, err := c.get()
		if err != nil {
			t.Fatal(err)
		}
		if at := s.Where().Program; at != c.ours {
			t.Errorf("the service puts it at %s, and the tray looks at %s", at, c.ours)
		}
	}
}

// With the administrator's rights the icon would run programs that the person can change, so it
// does not start. Where the account has no ordinary window, there is nothing better to say.
func TestNotAsTheAdministrator(t *testing.T) {
	if elevated := windows.GetCurrentProcessToken().IsElevated(); tooMuch() && !elevated {
		t.Error("an ordinary window is taken for the administrator's")
	} else {
		t.Logf("here: the administrator's rights %v, and an ordinary window next to it %v", elevated, tooMuch())
	}
	ordinary(t)
	if _, err := thisDesktop(i18n.New("en")); err != nil {
		t.Error(err)
	}
	tooMuch = func() bool { return true }
	// If it went on all the same, it would end here, and not show an icon.
	is, wait := taskbar, placeWait
	defer func() { taskbar, placeWait = is, wait }()
	taskbar, placeWait = func() bool { return false }, 100*time.Millisecond
	for lang, want := range map[string]string{
		"en": "The icon was started as the administrator. Start it as yourself: with a double-click, or in an ordinary window.\n",
		"es": "El icono se inició como administrador. Inícialo como tú: con un doble clic, o en una ventana normal.\n",
	} {
		var said strings.Builder
		if code := Main(t.Context(), nil, func(name string) string { return map[string]string{"FIPNI_LANG": lang}[name] }, &said); code != 1 || said.String() != want {
			t.Errorf("exit %d, %q", code, said.String())
		}
	}
}

// The icon's program has no black window, so after a double-click nobody would see what it says.
func TestAWindowSaysIt(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	user := windows.NewLazySystemDLL("user32.dll")
	find := func(in uintptr, class, name string) uintptr {
		c, _ := windows.UTF16PtrFromString(class)
		n, _ := windows.UTF16PtrFromString(name)
		at, _, _ := user.NewProc("FindWindowExW").Call(in, 0, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(n)))
		return at
	}
	const words = "Fipni's test says this, and closes it."
	t.Setenv("FIPNI_TEST_SAY", words)

	// Read by another program, it is written, and no window waits for somebody to close it.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if text, err := exec.CommandContext(ctx, self, "-test.run=^TestSay$").CombinedOutput(); err != nil || strings.TrimSpace(string(text)) != words {
		t.Errorf("%q, %v", text, err)
	}

	c := exec.CommandContext(ctx, self, "-test.run=^TestSay$") // what it writes goes nowhere
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }()
	for window := uintptr(0); ; time.Sleep(50 * time.Millisecond) {
		select {
		case err := <-ended:
			if windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil {
				t.Skip("this is Wine without a screen")
			}
			t.Fatalf("it ended, and no window was seen: %v", err)
		default:
		}
		// The words come into the window a moment after it is there.
		if window = find(0, "#32770", "Fipni"); window != 0 && find(window, "Static", words) != 0 {
			var pid uint32
			if _, err := windows.GetWindowThreadProcessId(windows.HWND(window), &pid); err != nil || int(pid) != c.Process.Pid {
				t.Skipf("another window has this name: %d, %v", pid, err)
			}
			const wmClose = 0x10
			_, _, _ = user.NewProc("PostMessageW").Call(window, wmClose, 0, 0)
			break
		}
	}
	if err := <-ended; err != nil {
		t.Errorf("the window was closed: %v", err)
	}
}

// TestSay is no test: others start this program again with it, as if it were Fipni.
func TestSay(t *testing.T) {
	switch os.Getenv("FIPNI_TEST_SAY") {
	case "":
		t.Skip("only for another test")
	case "7":
		os.Exit(7)
	case "yes":
	default:
		say(os.Stderr, os.Getenv("FIPNI_TEST_SAY"))
		os.Exit(0)
	}
	fmt.Println("said")
	os.Exit(0)
}

func TestRunAProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mine := program{self, false}
	t.Setenv("FIPNI_TEST_SAY", "yes")
	if text, err := (pc{}).ask(t.Context(), mine, "-test.run=^TestSay$"); err != nil || strings.TrimSpace(string(text)) != "said" {
		t.Errorf("%q, %v", text, err)
	}
	if err := (pc{}).do(mine, "-test.run=^TestSay$"); err != nil {
		t.Error(err)
	}
	t.Setenv("FIPNI_TEST_SAY", "7")
	if err := (pc{}).do(mine, "-test.run=^TestSay$"); err == nil {
		t.Error("it failed, and nobody notices")
	}
}

// Where Windows would ask in its window, nobody is there to answer. So this is only tried where
// the rights are there already, as on the computers of GitHub.
func TestRunAsTheAdministrator(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("Windows would ask a person")
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	cmd := program{filepath.Join(system, "cmd.exe"), true}
	made := filepath.Join(t.TempDir(), "made")
	if err := (pc{}).do(cmd, "/c", "mkdir", made); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(made); err != nil {
		t.Errorf("it said that it worked: %v", err)
	}
	if err := (pc{}).do(cmd, "/c", "exit", "3"); err == nil || err.Error() != "it ended with the code 3" {
		t.Errorf("it ended with 3: %v", err)
	}
	if err := (pc{}).do(program{filepath.Join(system, "not-there.exe"), true}, "x"); err == nil || errors.Is(err, errDismissed) {
		t.Errorf("there is no such program: %v", err)
	}
}

func TestWhatToType(t *testing.T) {
	if got, want := typed(program{`C:\Program Files\Fipni\fipni.exe`, true}, true, "service stop"), `& 'C:\Program Files\Fipni\fipni.exe' service stop`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if got, want := typed(program{`C:\Users\it's me\fipni.exe`, false}, true, "service stop"), `& 'C:\Users\it''s me\fipni.exe' service stop`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	const curly = `C:\Users\Sam’s ‘new‛ ‚one\fipni.exe`
	if got, want := typed(program{curly, false}, true, "service stop"), "& "+service.PowerShell(curly)+" service stop"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// The command to type begins with the character that a menu would swallow.
func TestTheMenuShowsTheCommandWhole(t *testing.T) {
	if got, want := plain(typed(program{`C:\a & b\fipni.exe`, false}, true, "service stop")), `&& 'C:\a && b\fipni.exe' service stop`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

func TestTheListForTheLogin(t *testing.T) {
	r := runList{fmt.Sprintf(`Software\Fipni-test-%d`, os.Getpid())}
	defer func() {
		for _, k := range []string{`\Run`, `\Explorer\StartupApproved\Run`, `\Explorer\StartupApproved`, `\Explorer`, ""} {
			_ = registry.DeleteKey(registry.CURRENT_USER, r.key+k)
		}
	}()
	const program = `C:\Users\it's me\fipni-tray.exe`
	is := func(when string, something, this bool) {
		t.Helper()
		if s, own := r.has(program); s != something || own != this {
			t.Errorf("%s: something %v, this %v", when, s, own)
		}
	}
	is("no list", false, false)
	if err := r.remove(); err != nil {
		t.Errorf("there is nothing to remove: %v", err)
	}
	if err := r.write(program); err != nil {
		t.Fatal(err)
	}
	is("written", true, true)
	// The Task Manager turns entries off and on in a list of its own.
	k, _, err := registry.CreateKey(registry.CURRENT_USER, r.key+`\Explorer\StartupApproved\Run`, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	for first, on := range map[byte]bool{2: true, 3: false, 6: true, 7: false} {
		if err := k.SetBinaryValue(inList, []byte{first, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}); err != nil {
			t.Fatal(err)
		}
		is(fmt.Sprintf("the Task Manager wrote %d", first), on, on)
	}
	if err := k.SetBinaryValue(inList, []byte{3}); err != nil {
		t.Fatal(err)
	}
	if err := r.write(program); err != nil {
		t.Fatal(err)
	}
	is("the tick after it was turned off there", true, true)
	if err := r.write(`C:\another.exe`); err != nil {
		t.Fatal(err)
	}
	is("another program", true, false)
	if err := r.remove(); err != nil {
		t.Error(err)
	}
	is("removed", false, false)
}

func TestOneIconOnly(t *testing.T) {
	is, wait := taskbar, placeWait
	defer func() { taskbar, placeWait = is, wait }()
	taskbar, placeWait = func() bool { return false }, 100*time.Millisecond
	for i := range 2 { // one that gave up does not keep the next one away
		if _, _, err := begin(t.Context(), i18n.New("en")); i == 0 && errors.Is(err, errAlready) {
			t.Skip("a person's own icon is here")
		} else if err == nil || err.Error() != "There is no desktop here to show an icon on." {
			t.Fatalf("there is no taskbar: %v", err)
		}
	}
	// It comes a moment later, as at a login.
	asked := 0
	taskbar, placeWait = func() bool { asked++; return asked > 2 }, time.Minute
	ctx, end, err := begin(t.Context(), i18n.New("en"))
	if err != nil {
		t.Fatal(err)
	}
	if asked != 3 {
		t.Errorf("it was looked for %d times", asked)
	}
	if _, _, err := begin(t.Context(), i18n.New("en")); !errors.Is(err, errAlready) {
		t.Errorf("a second one: %v", err)
	}
	end()
	if ctx.Err() == nil {
		t.Error("it is closed, and goes on")
	}
	if _, end, err := begin(t.Context(), i18n.New("en")); err != nil {
		t.Errorf("the first one is gone: %v", err)
	} else {
		end()
	}
}

// The icon is closed once by the person and once more by the program's end. In between, Windows
// may have given the number of what was closed to something else.
func TestItClosesOnlyItsOwn(t *testing.T) {
	is := taskbar
	defer func() { taskbar = is }()
	taskbar = func() bool { return true }
	_, end, err := begin(t.Context(), i18n.New("en"))
	if errors.Is(err, errAlready) {
		t.Skip("a person's own icon is here")
	} else if err != nil {
		t.Fatal(err)
	}
	end()
	var others []windows.Handle
	for range 50 {
		h, err := windows.CreateEvent(nil, 1, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		others = append(others, h)
	}
	end()
	for i, h := range others {
		if _, err := windows.WaitForSingleObject(h, 0); err != nil {
			t.Errorf("number %d of the others was closed: %v", i, err)
			continue
		}
		windows.CloseHandle(h)
	}
}

func TestTheLanguageOfWindows(t *testing.T) {
	none := func(string) string { return "" }
	if names, err := shownIn(); err != nil || len(names) == 0 {
		t.Errorf("Windows does not say it: %q, %v", names, err)
	}
	was := shownIn
	defer func() { shownIn = was }()
	for name, want := range map[string]string{"es-MX": "es", "es-ES": "es", "en-US": "en", "de-DE": "en", "": "en"} {
		shownIn = func() ([]string, error) { return []string{name, "es-ES"}, nil }
		if got := language(none); got != want {
			t.Errorf("Windows says %q, and it is %q", name, got)
		}
	}
	shownIn = func() ([]string, error) { return nil, errors.New("no answer") }
	if got := language(none); got != "en" {
		t.Errorf("Windows says nothing, and it is %q", got)
	}
	if got := language(func(name string) string { return map[string]string{"FIPNI_LANG": "es"}[name] }); got != "es" {
		t.Errorf("a variable names Spanish, and it is %q", got)
	}
}

func TestOpenAppLaunchesStandaloneBrowser(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "args.txt")
	fakeBrowser := filepath.Join(dir, "fake-browser.cmd")
	if err := os.WriteFile(fakeBrowser, []byte("@echo %* > \""+out+"\"\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	wasBrowser, wasOpen := appBrowser, openDefault
	defer func() { appBrowser, openDefault = wasBrowser, wasOpen }()

	// When an app-capable browser is found, it receives --app=<url> and openDefault is not called.
	var fallback string
	openDefault = func(addr string) error { fallback = addr; return nil }
	appBrowser = func() string { return fakeBrowser }
	const url = "http://127.0.0.1:8765/web/"
	if err := (pc{}).openApp(url); err != nil {
		t.Fatalf("openApp: %v", err)
	}
	var got string
	for range 100 {
		if b, err := os.ReadFile(out); err == nil && strings.TrimSpace(string(b)) != "" {
			got = strings.TrimSpace(string(b))
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if got != "--app="+url {
		t.Errorf("browser received %q, want %q", got, "--app="+url)
	}
	if fallback != "" {
		t.Errorf("fallback was called unexpectedly with %q", fallback)
	}

	// When no app-capable browser is found, openApp falls back to the default browser.
	appBrowser = func() string { return "" }
	if err := (pc{}).openApp(url); err != nil {
		t.Fatalf("openApp fallback: %v", err)
	}
	if fallback != url {
		t.Errorf("fallback got %q, want %q", fallback, url)
	}

	// When the browser fails to start, openApp also falls back to the default browser.
	fallback = ""
	appBrowser = func() string { return filepath.Join(dir, "does-not-exist.exe") }
	if err := (pc{}).openApp(url); err != nil {
		t.Fatalf("openApp start-error fallback: %v", err)
	}
	if fallback != url {
		t.Errorf("start-error fallback got %q, want %q", fallback, url)
	}
}
