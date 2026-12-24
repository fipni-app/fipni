//go:build windows

package tray

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/service"
)

func TestTheProgramsAreWhereTheServicePutsThem(t *testing.T) {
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

// TestSay is no test: others start this program again with it, as if it were Fipni.
func TestSay(t *testing.T) {
	switch os.Getenv("FIPNI_TEST_SAY") {
	case "":
		t.Skip("only for another test")
	case "7":
		os.Exit(7)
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

func TestTheLanguageOfWindows(t *testing.T) {
	none := func(string) string { return "" }
	if got := language(none); got != "en" && got != "es" {
		t.Errorf("%q", got)
	}
	if got := language(func(name string) string { return map[string]string{"FIPNI_LANG": "es"}[name] }); got != "es" {
		t.Errorf("a variable names Spanish, and it is %q", got)
	}
}
