//go:build windows

package service

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"github.com/fipni-app/fipni/internal/whocan"
)

// The service itself is tried with the real program: scripts/service-test-windows.ps1. This
// is what can be tried without changing the computer.

// ours is a service whose folders are in the test's own.
func ours(t *testing.T) *installer {
	t.Helper()
	dir := t.TempDir()
	return newSCM(&base{Places: windowsOwn(filepath.Join(dir, "programs"), filepath.Join(dir, "keeps"))}, nil)
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// give makes a folder with any list, or gives that list to one that is there, whoever could
// change it before. makeFolder does not.
func give(t *testing.T, path, list string) {
	t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString(list)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		t.Fatal(err)
	}
	lines, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	const what = windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, what, owner, nil, lines, nil); err != nil {
		t.Fatalf("%s, %s: %v", path, list, err)
	}
}

func TestTheFoldersOnWindows(t *testing.T) {
	realWindows(t)
	s := ours(t)
	mkdir(t, filepath.Dir(s.Top))
	mkdir(t, filepath.Dir(s.Home))
	if user, closed, err := s.ownPlace(); user || closed || err != nil {
		t.Fatalf("nothing is there: %v, %v, %v", user, closed, err)
	}
	for _, what := range []string{"new", "once more"} {
		if err := s.makePlace(t.Context(), false, nil); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if _, closed, err := s.ownPlace(); !closed || err != nil {
			t.Errorf("%s: %v, %v", what, closed, err)
		}
	}
	fipni := serviceUser(Name)
	home, err := whocan.Of(s.Home)
	if err != nil || home.Owner != administrators || home.Lets(mayAnything, fipni) || !home.Lets(mayChange) {
		t.Errorf("Fipni's folder: %+v, %v", home, err)
	}
	if slices.ContainsFunc(home.Itself().Lines, func(l allowed) bool { return l.Who == fipni && l.May&mayReplace != 0 }) {
		t.Errorf("Fipni may put another folder in the place of its own: %+v", home)
	}
	// What is made in the folders has their lists.
	program, message := filepath.Join(s.Top, "x.exe"), filepath.Join(s.Home, "data", "x")
	mkdir(t, filepath.Dir(message))
	for _, name := range []string{program, message} {
		if err := replace(name, strings.NewReader("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if a, err := whocan.Of(program); err != nil || a.Lets(mayChange) || !a.Lets(mayAnything) || a.Owner != administrators {
		t.Errorf("the program: %+v, %v", a, err)
	}
	s.Program = program
	if info, err := os.Lstat(program); err != nil || !s.unchangeable(info) {
		t.Errorf("the program counts as one that others may change: %v", err)
	}
	if a, err := whocan.Of(message); err != nil || a.Lets(mayAnything, fipni) || !a.Lets(mayChange) {
		t.Errorf("in Fipni's folder: %+v, %v", a, err)
	}

	// A file that was moved there keeps the list of its old place, and its owner.
	moved := filepath.Join(s.Home, "data", "moved")
	if err := os.WriteFile(filepath.Join(filepath.Dir(s.Home), "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.asInstalled(); err != nil {
		t.Errorf("before a file was moved there: %v", err)
	}
	if err := os.Rename(filepath.Join(filepath.Dir(s.Home), "x"), moved); err != nil {
		t.Fatal(err)
	}
	for what, look := range map[string]func() error{"an install": func() error { _, _, err := s.ownPlace(); return err }, "a restart": s.asInstalled} {
		if err := look(); !isErr(err, "err_service_inside_open") || !strings.Contains(err.Error(), moved) {
			t.Errorf("%s, and a file was moved there: %v", what, err)
		}
	}
	if out, err := exec.Command("icacls", filepath.Join(s.Home, "*"), "/reset", "/T").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := s.asInstalled(); err != nil {
		t.Errorf("after the command that closes it: %v", err)
	}

	// Others may look into it, such as after somebody clicked "Continue" in a window. That
	// is closed again, and nobody is refused for it.
	const both, users = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)", "S-1-5-32-545"
	// One folder in it has a list of its own, which Windows does not change with the list of
	// the folder above. That stands for everything that Windows leaves out without a word.
	own := filepath.Join(s.Home, "data", "own")
	give(t, own, both+mayRead(users))
	inOwn := filepath.Join(own, "x")
	if err := replace(inOwn, strings.NewReader("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	give(t, s.Home, both+mayRead(users))
	for _, path := range []string{message, own, inOwn} {
		if a, err := whocan.Of(path); err != nil || !a.Lets(mayAnything, fipni) {
			t.Errorf("%s is not open, so that it is closed would show nothing: %+v, %v", path, a, err)
		}
	}
	if _, closed, err := s.ownPlace(); closed || err != nil {
		t.Errorf("others may look into it: closed %v, %v", closed, err)
	}
	if err := s.asInstalled(); !isErr(err, "err_service_home_open") || !strings.Contains(err.Error(), s.Home) {
		t.Errorf("others may look into it, and a restart says: %v", err)
	}
	if err := s.makePlace(t.Context(), false, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.asInstalled(); err != nil {
		t.Errorf("a restart after it was closed again: %v", err)
	}
	for _, path := range []string{message, own, inOwn} {
		if a, err := whocan.Of(path); err != nil || a.Lets(mayAnything, fipni) || !a.Lets(mayChange) {
			t.Errorf("%s stays open, or is closed to Fipni too: %+v, %v", path, a, err)
		}
	}

	// A restart does not replace the program, as an install does.
	if out, err := exec.Command("icacls", program, "/grant", "*"+users+":M").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := s.asInstalled(); !isErr(err, "err_service_program_open") || !strings.Contains(err.Error(), program) {
		t.Errorf("others may change the program, and a restart says: %v", err)
	}
	if err := os.Remove(program); err != nil {
		t.Fatal(err)
	}
	if err := s.asInstalled(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("there is no program, and a restart says: %v", err)
	}

	// A folder that others can change is not taken over, whoever it is that can. These two are
	// new, with nothing in them: a folder without a list hands none down, which leaves what is
	// in it with an empty one. Nobody can open that any more, and so not delete it after the
	// test. A right list for the folder does not mend it either.
	s = ours(t)
	mkdir(t, filepath.Dir(s.Top))
	mkdir(t, filepath.Dir(s.Home))
	if err := s.makePlace(t.Context(), false, nil); err != nil {
		t.Fatal(err)
	}
	for what, list := range map[string]string{
		"others may write to it":                 both + mayWrite(users),
		"others may add to it":                   both + "(A;;0x4;;;" + users + ")",
		"others may write to what is in it":      both + "(A;OICIIO;0x1301bf;;;" + users + ")",
		"it has no list, so everybody may do it": "O:BAD:NO_ACCESS_CONTROL",
	} {
		give(t, s.Home, list)
		if _, _, err := s.ownPlace(); !isErr(err, "err_service_folder_open") {
			t.Errorf("Fipni's folder, %s: %v", what, err)
		}
		if err := s.asInstalled(); !isErr(err, "err_service_folder_open") {
			t.Errorf("Fipni's folder, %s, and a restart says: %v", what, err)
		}
		give(t, s.Home, onlyThese(mayWrite(fipni)))
		give(t, s.Top, list)
		if err := s.topAlone(); !isErr(err, "err_service_top_open") {
			t.Errorf("the program's folder, %s: %v", what, err)
		}
		give(t, s.Top, onlyThese(mayRead(everyone)))
	}
	give(t, s.Top, onlyThese(mayWrite(fipni)))
	if err := s.topAlone(); !isErr(err, "err_service_top_open") {
		t.Errorf("Fipni's own user may change the program: %v", err)
	}
}

// What is not a folder counts as none, whoever may do what with it. The next test has links;
// this one needs neither links nor lists, so Wine shows it too.
func TestOnlyAFolderIsOne(t *testing.T) {
	dir, refused := t.TempDir(), errors.New("refused")
	if _, folder, err := folderAccess(dir); !folder || err != nil {
		t.Errorf("a folder: %v, %v", folder, err)
	}
	if _, folder, err := folderAccess(filepath.Join(dir, "none")); folder || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("nothing: %v, %v", folder, err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, folder, err := folderAccess(file); folder || err != nil {
		t.Errorf("a file: %v, %v", folder, err)
	}
	if err := makeFolder(file, onlyThese(), refused); err != refused {
		t.Errorf("a file is taken for a folder: %v", err)
	}
}

// Somebody makes the folder in the moment after an install has looked and found none. They may
// still have it open, so a right list would not close it to them: it is refused, and stays as
// it is. So is a link, and what it leads to.
func TestAFolderThatSomebodyMadeInBetween(t *testing.T) {
	realWindows(t)
	fipni, me := serviceUser(Name), ourselves(t).String()
	refused := errors.New("refused")
	right := onlyThese(mayWrite(fipni))
	dir := t.TempDir()
	for what, list := range map[string]string{
		"somebody else's, whom its list names too":  "O:" + me + "D:P(A;OICI;FA;;;BA)(A;OICI;FA;;;" + me + ")",
		"somebody else's, whom its list leaves out": strings.Replace(right, "O:"+administrators, "O:"+me, 1),
		"the administrators', and others may write": "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;S-1-5-32-545)",
	} {
		path := filepath.Join(dir, strings.ReplaceAll(what, " ", "_"))
		give(t, path, list)
		before, err := whocan.Of(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := makeFolder(path, right, refused, fipni); err != refused {
			t.Errorf("%s: %v", what, err)
		}
		if after, err := whocan.Of(path); err != nil || !reflect.DeepEqual(after, before) {
			t.Errorf("%s: it was changed from %+v to %+v, %v", what, before, after, err)
		}
	}

	real := filepath.Join(dir, "real")
	give(t, real, "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	before, err := whocan.Of(real)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, real).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := makeFolder(link, right, refused, fipni); err != refused {
		t.Errorf("a link: %v", err)
	}
	if after, err := whocan.Of(real); err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("what the link leads to was changed from %+v to %+v, %v", before, after, err)
	}

	// One that only the administrators can change is taken, and gets the list.
	if err := makeFolder(real, right, refused, fipni); err != nil {
		t.Error(err)
	}
	if a, folder, err := folderAccess(real); err != nil || !folder || a.Lets(mayAnything, fipni) || !a.Lets(mayChange) {
		t.Errorf("it did not get the list: %+v, %v", a, err)
	}
}

// A link in the place of a folder leads wherever whoever made it wants.
func TestALinkIsNoFolderOnWindows(t *testing.T) {
	realWindows(t)
	s := ours(t)
	real := filepath.Join(t.TempDir(), "real")
	give(t, real, onlyThese(mayWrite(serviceUser(Name))))
	for _, path := range []string{s.Home, s.Top} {
		mkdir(t, filepath.Dir(path))
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", path, real).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if _, _, err := s.ownPlace(); !isErr(err, "err_service_folder_open") && !isErr(err, "err_service_top_open") {
			t.Errorf("%s is a link: %v", path, err)
		}
	}
}

// TestWaits is no test: TestReplaceARunningProgram starts this program again with it.
func TestWaits(t *testing.T) {
	if os.Getenv("FIPNI_TEST_WAITS") == "" {
		t.Skip("only for another test")
	}
	time.Sleep(time.Minute)
}

func TestReplaceARunningProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	program := filepath.Join(dir, "fipni.exe")
	from, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	if err := replace(program, from, 0o755); err != nil {
		t.Fatal(err)
	}
	runs := exec.Command(program, "-test.run=^TestWaits$")
	runs.Env = append(os.Environ(), "FIPNI_TEST_WAITS=1")
	if err := runs.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- runs.Wait() }()
	defer runs.Process.Kill()
	s := &installer{base: &base{computer: computer{runs: startedFrom}}}
	if !s.startedFrom(runs.Process.Pid, program) {
		t.Error("it is not known that it runs from the installed file")
	}
	if s.startedFrom(os.Getpid(), program) {
		t.Error("this program counts as started from the installed file")
	}

	for _, text := range []string{"program 2", "program 3"} { // the second has nothing to set aside
		if err := replace(program, strings.NewReader(text), 0o755); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if got, err := os.ReadFile(program); err != nil || string(got) != text {
			t.Errorf("%s: %q, %v", text, got, err)
		}
	}
	if s.startedFrom(runs.Process.Pid, program) {
		t.Error("the old program counts as the newer one")
	}
	select {
	case err := <-ended:
		t.Fatalf("the program that ran has ended: %v", err)
	default:
	}
	if old := setAside(program); len(old) != 1 {
		t.Fatalf("set aside: %q", old)
	}
	w := &scm{base: &base{Places: Places{Program: program}, computer: computer{look: 10 * time.Millisecond}}, retry: 10 * time.Second}
	runs.Process.Kill()
	w.sweep(t.Context())
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

// Windows counts a service as stopped a moment before its program has ended. Uninstall
// waits for that, or the lines it prints cannot delete the program.
func TestUninstallWaitsUntilTheProgramHasEnded(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	program := filepath.Join(dir, "fipni.exe")
	from, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, from, 0o755); err != nil {
		t.Fatal(err)
	}
	runs := exec.Command(program, "-test.run=^TestWaits$")
	runs.Env = append(os.Environ(), "FIPNI_TEST_WAITS=1")
	if err := runs.Start(); err != nil {
		t.Fatal(err)
	}
	defer runs.Process.Kill()
	info, err := os.Stat(program)
	if err != nil {
		t.Fatal(err)
	}
	if !startedFrom(runs.Process.Pid, info) {
		t.Fatal("the program that runs is not known to have started from the installed file")
	}
	w := &scm{base: &base{Places: Places{Program: program}, computer: computer{look: 10 * time.Millisecond}}, retry: 2 * time.Second}
	done := make(chan error, 1)
	go func() { done <- w.waitEnded(t.Context()) }()
	select {
	case err := <-done:
		t.Fatalf("waitEnded returned while the program still ran: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := runs.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = runs.Wait()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("waitEnded did not return after the program ended")
	}
}

// When the newer program cannot take its place, the old one is where it was.
func TestReplaceNothingOnWindows(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "fipni.exe")
	if err := os.WriteFile(program, []byte("program 1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := moveOver(filepath.Join(dir, ".fipni-1"), program); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that is not there took its place: %v", err)
	}
	if got, err := os.ReadFile(program); err != nil || string(got) != "program 1" {
		t.Errorf("%q, %v", got, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

func TestAskWindowsAboutAProcess(t *testing.T) {
	want := []string{}
	for at, kind := range map[string]string{"127.0.0.1:0": "tcp4", "[::1]:0": "tcp6", "0.0.0.0:0": "tcp4"} {
		l, err := net.Listen(kind, at)
		if err != nil && kind == "tcp6" {
			continue // a computer without IPv6
		}
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		want = append(want, l.Addr().String())
	}
	got, err := listensAt(os.Getpid())
	slices.Sort(want)
	slices.Sort(got)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("it takes connections at %q, %v, want %q", got, err, want)
	}
	if got, err := listensAt(0); err != nil || len(got) != 0 {
		t.Errorf("a process that takes none: %q, %v", got, err)
	}
	if at := startedAt(os.Getpid()); time.Since(at) < 0 || time.Since(at) > time.Hour {
		t.Errorf("this program was started at %v", at)
	}
	if at := startedAt(3); !at.IsZero() { // they are all multiples of four
		t.Errorf("a process that there is not was started at %v", at)
	}
}

// Anybody may ask about the service, and a service that is not there is no error of its own.
func TestAskWindowsList(t *testing.T) {
	if _, err := (windowsList{}).find(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
	places, err := windowsPlaces()
	if err != nil || !filepath.IsAbs(places.Program) || !filepath.IsAbs(places.Data) {
		t.Errorf("%+v, %v", places, err)
	}
	if got, err := InstalledData(os.Getenv); got != "" || err != nil {
		t.Errorf("this program is not the installed one: %q, %v", got, err)
	}
}

// Whoever starts this program sets its variables. They do not say where the installed
// program and its data are.
func TestThePlacesDoNotFollowAVariable(t *testing.T) {
	want, err := windowsPlaces()
	if err != nil {
		t.Fatal(err)
	}
	drive := os.Getenv("SystemDrive")
	if !strings.EqualFold(filepath.VolumeName(want.Data), drive) || len(drive) != 2 {
		t.Fatalf("the data is in %q, and Windows on %q", want.Data, drive)
	}
	other := t.TempDir()
	for _, value := range []string{"Z:", other, "none"} {
		for _, name := range []string{"SystemDrive", "SystemRoot", "windir", "ProgramData", "ALLUSERSPROFILE", "ProgramFiles", "ProgramW6432"} {
			t.Setenv(name, value) // which also puts back what was there
			if value == "none" {
				if err := os.Unsetenv(name); err != nil {
					t.Fatal(err)
				}
			}
		}
		told, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
		t.Logf("the variables are %q: Windows alone says %q, %v", value, told, err)
		if got, err := windowsPlaces(); err != nil || got.Data != want.Data || got.Program != want.Program {
			t.Errorf("the variables are %q: %q and %q, %v; want %q and %q", value, got.Data, got.Program, err, want.Data, want.Program)
		}
		// Wine does not ask for the variable, and this shows there too that it was put right.
		if got := os.Getenv("SystemDrive"); !strings.EqualFold(got, drive) {
			t.Errorf("SystemDrive was %q, and Windows was asked with %q; want %q", value, got, drive)
		}
	}
}

// asService runs something as Execute does for a service, and gives what it answers.
func asService(t *testing.T, log string, run func(context.Context) int) (ask chan svc.ChangeRequest, said chan svc.Status, ended chan [2]uint32) {
	t.Helper()
	out, errs := os.Stdout, os.Stderr
	handle, err := windows.GetStdHandle(windows.STD_ERROR_HANDLE)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if os.Stdout != out {
			os.Stdout.Close()
		}
		os.Stdout, os.Stderr, started = out, errs, false
		_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, handle)
	})
	ask, said, ended = make(chan svc.ChangeRequest), make(chan svc.Status, 10), make(chan [2]uint32, 1)
	go func() {
		own, code := (&told{run: run, log: log}).Execute(nil, ask, said)
		is := uint32(0)
		if own {
			is = 1
		}
		ended <- [2]uint32{is, code}
	}()
	return ask, said, ended
}

func soon[T any](t *testing.T, what string, from <-chan T) (got T) {
	t.Helper()
	select {
	case got = <-from:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: nothing after 10 seconds", what)
	}
	return got
}

func TestTheServiceAnswersWindows(t *testing.T) {
	for what, stop := range map[string]svc.Cmd{"a wish to stop": svc.Stop, "the computer is turned off": svc.PreShutdown} {
		log := filepath.Join(t.TempDir(), "fipni.log")
		ask, said, ended := asService(t, log, func(ctx context.Context) int {
			<-ctx.Done() // ends with the test's own wait at the latest
			return 1     // whatever it says: it was asked to
		})
		if now := soon(t, what, said); now.State != svc.Running || now.Accepts != svc.AcceptStop|svc.AcceptPreShutdown {
			t.Errorf("%s: at first %+v", what, now)
		}
		ask <- svc.ChangeRequest{Cmd: svc.Interrogate}
		if now := soon(t, what, said); now.State != svc.Running {
			t.Errorf("%s: asked how it is: %+v", what, now)
		}
		ask <- svc.ChangeRequest{Cmd: stop}
		if now := soon(t, what, said); now.State != svc.StopPending || now.WaitHint < 60_000 {
			t.Errorf("%s: %+v", what, now)
		}
		if code := soon(t, what, ended); code != [2]uint32{0, 0} {
			t.Errorf("%s: it ended with %v, and Windows would start it again", what, code)
		}
	}
}

func TestTheServiceEndsByItself(t *testing.T) {
	log := filepath.Join(t.TempDir(), "fipni.log")
	if err := os.WriteFile(log, []byte("from the last time\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var emptied error
	_, _, ended := asService(t, log, func(context.Context) int {
		os.Stdout.WriteString("one\n")
		os.Stderr.WriteString("two\n")
		if text, err := os.ReadFile(log); err != nil || string(text) != "from the last time\none\ntwo\n" {
			t.Errorf("the messages: %q, %v", text, err)
		}
		emptied = os.Stdout.Truncate(0) // Fipni keeps the file small
		return 3
	})
	if code := soon(t, "it ends by itself", ended); code != [2]uint32{1, 3} {
		t.Errorf("it ended with %v", code)
	}
	if emptied != nil || !KeepsMessages(func(string) string { return "" }) {
		t.Errorf("the file cannot be kept small: %v", emptied)
	}
	// Without a place for its messages it does not run, and Windows is told why.
	_, _, ended = asService(t, filepath.Join(t.TempDir(), "no", "fipni.log"), func(context.Context) int {
		t.Error("it runs, and nobody can read what it says")
		return 0
	})
	if code := soon(t, "no place for messages", ended); code != [2]uint32{0, uint32(windows.ERROR_PATH_NOT_FOUND)} {
		t.Errorf("no place for messages: %v", code)
	}
}

// changedOne is a list with one entry in it, that a person has changed, and whose Fipni runs.
type changedOne struct {
	windowsList
	e       entry
	stopped *bool
}

func (l changedOne) find() (entry, error) { return l.e, nil }
func (l changedOne) now() (moment, error) { return moment{is: isRunning, pid: 1}, nil }
func (l changedOne) stop() error {
	*l.stopped = true
	return errors.New("it is asked to stop")
}

// An uninstall writes down what a person changed. It looks where that goes, and before it
// stops anything.
func TestUninstallLooksWhereItWrites(t *testing.T) {
	for _, own := range []bool{true, false} {
		dir, stopped := t.TempDir(), false
		who := ourselves(t).String()
		p := windowsOwn(filepath.Join(dir, "programs"), filepath.Join(dir, "keeps"))
		if !own {
			p = windowsMine(filepath.Join(dir, "Local"), dir, who)
		}
		with := func(list serviceList) *installer {
			b := &base{p, computer{look: time.Millisecond}}
			if own {
				return newSCM(b, list)
			}
			return newTask(b, list, who, nil)
		}
		e := entryOf(with(nil).text("en"))
		e.Restart, e.starts = "1m0s", withComputer
		s := with(changedOne{e: e, stopped: &stopped})
		text, err := s.system.read()
		if err != nil || !s.changed(text) {
			t.Fatalf("own %v: this entry counts as Fipni's own, %v:\n%s", own, err, text)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		// The folder is there, and is none.
		mkdir(t, filepath.Dir(s.aside))
		if err := os.WriteFile(s.aside, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		want := map[bool]string{true: "err_service_folder_open", false: "err_service_mine_open"}[own]
		if _, err := s.Uninstall(ctx); !isErr(err, want) || stopped {
			t.Errorf("own %v: %v, and it was told to stop: %v", own, err, stopped)
		}
		// Without the folder there is nothing to look at.
		if err := os.Remove(s.aside); err != nil {
			t.Fatal(err)
		}
		if err := s.asideAlone(); err != nil {
			t.Errorf("own %v, and there is no folder: %v", own, err)
		}
	}
}

// As long as a command runs, nobody can put another folder in the place of the one it works
// in: neither by another name for it, nor by emptying it, which Windows wants before it makes
// a link of a folder.
func TestWhatIsHeldStays(t *testing.T) {
	home, data, _ := aHome(t)
	if err := hold(home, data); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(data, filepath.Join(home, "moved")); err == nil {
		t.Error("the data folder got another name")
	}
	if err := os.Remove(filepath.Join(data, "lock")); err == nil {
		t.Error("the file that is held was deleted")
	}
	if err := os.Rename(filepath.Join(data, "lock"), filepath.Join(home, "lock")); err == nil {
		t.Error("the file that is held was moved away")
	}
	// Fipni itself opens the same file, before and after.
	f, err := os.OpenFile(filepath.Join(data, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Errorf("nobody else can open it: %v", err)
	}
	f.Close()
}

// Every other folder is the business of whoever named it.
func TestHoldDataElsewhere(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(letGo)
	if err := os.WriteFile(filepath.Join(dir, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := HoldData(dir); err != nil || len(held) != 0 || len(names(t, dir)) != 1 {
		t.Errorf("%v; %d files are held, and in the folder are %q", err, len(held), names(t, dir))
	}
}
