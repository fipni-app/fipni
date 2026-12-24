package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The whole life of a person's own is tried with the real program, in
// scripts/service-test-windows.ps1. This is what can be tried without leaving something on
// the computer.

func wine() bool {
	return windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil
}

func ourselves(t *testing.T) *windows.SID {
	t.Helper()
	who, err := me()
	if err != nil {
		t.Fatal(err)
	}
	return who
}

// The list of tasks takes what Fipni writes, gives it back so that it counts as the same, and
// lets it go again.
func TestAskWindowsForATask(t *testing.T) {
	who := ourselves(t)
	list := taskList{fmt.Sprintf("Fipni-test-%d", os.Getpid()), who, ""}
	// Nothing can start this one, as there is no such program.
	s := newTask(&base{Places: windowsMine(`C:\no such folder`, `C:\a home & more`, who.String())}, list, who.String(), list.end)
	w := s.system.(*scm)
	if _, err := list.find(); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("before it is there: %v", err)
	}
	if _, err := list.now(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("how it is, before it is there: %v", err)
	}
	if state, err := s.State(t.Context()); err != nil || state.Installed || !state.NoFile {
		t.Errorf("before it is there: %+v, %v", state, err)
	}
	if err := w.write(s.text("es")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = list.remove() })
	e, err := list.find()
	if wine() { // which gives back a task with nothing in it
		if err != nil || !strings.Contains(e.String(), "Settings/Priority=5\n") {
			t.Errorf("%v:\n%s", err, e)
		}
	} else if err != nil || s.changed(e.String()) || e.starts != withComputer || w.folder(e.String()) != s.Data {
		t.Errorf("it was changed on the way, %v:\n%s\nwant\n%s", err, e, s.text("es"))
	}
	if err := s.check(); err != nil && !wine() {
		t.Errorf("it is not Fipni's: %v", err)
	}
	if err := w.write(s.text("en")); err == nil {
		t.Error("a second one of the same name")
	}
	if !wine() { // which only pretends to do these
		// A new minute may have begun since, and with it a start that finds no program.
		if now, err := list.now(); err != nil || now.is != isStopped || now.pid != 0 || now.ended != neverRan && now.ended != 0x80070002 {
			t.Errorf("one that never ran: %+v, %v", now, err)
		}
		for _, when := range []uint32{turnedOff, withComputer} {
			if err := list.starts(when); err != nil {
				t.Errorf("turned to %d: %v", when, err)
			}
			if e, err := list.find(); err != nil || e.starts != when || s.changed(e.String()) {
				t.Errorf("turned to %d: it is %d, changed %v, %v", when, e.starts, s.changed(e.String()), err)
			}
		}
		// Nothing is started, and that is not taken for a Fipni that runs.
		if err := list.start(); err == nil {
			time.Sleep(time.Second)
		}
		if now, err := list.now(); err != nil || now.pid != 0 {
			t.Errorf("started without a program: %+v, %v", now, err)
		}
	}
	if err := s.putAway(""); err != nil {
		t.Error(err)
	}
	if _, err := list.find(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after it was removed: %v", err)
	}
}

// The wish to stop is found by the process that it is for, and is gone with it.
func TestTheWishToStop(t *testing.T) {
	list := taskList{"Fipni-none", ourselves(t), ""}
	if pid, _ := list.process(); pid != 0 {
		t.Skipf("a person's own Fipni runs here (process %d)", pid)
	}
	if err := list.stop(); err != nil {
		t.Errorf("nobody is there to stop: %v", err)
	}
	wish, err := newEvent(toStop, list.user)
	if err != nil {
		t.Fatal(err)
	}
	if now, err := list.now(); err != nil || now != (moment{is: isRunning, pid: os.Getpid()}) {
		t.Errorf("it runs: %+v, %v", now, err)
	}
	if again, err := newEvent(toStop, list.user); err == nil {
		windows.CloseHandle(again)
		t.Error("one that somebody else made before is taken for its own")
	}
	if is, _ := windows.WaitForSingleObject(wish, 0); is == windows.WAIT_OBJECT_0 {
		t.Error("it is raised, and nobody has asked")
	}
	if err := list.stop(); err != nil {
		t.Error(err)
	}
	if is, _ := windows.WaitForSingleObject(wish, 5000); is != windows.WAIT_OBJECT_0 {
		t.Error("it does not come through")
	}
	if now, err := list.now(); err != nil || now != (moment{is: isStopping, pid: os.Getpid()}) {
		t.Errorf("it was asked to stop: %+v, %v", now, err)
	}
	windows.CloseHandle(wish)
	if pid, _ := list.process(); pid != 0 {
		t.Errorf("it is over, and process %d is still taken for Fipni", pid)
	}
	// Who else may raise it. Under Wine everybody may.
	if wish, err = newEvent(toStop, list.user); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(wish)
	if !wine() {
		sd, err := windows.GetSecurityInfo(wish, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		list := sd.String()
		if strings.Count(list, "(") != 3 || !strings.HasPrefix(list, "D:P") {
			t.Errorf("others may raise it: %s", list)
		}
	}
}

// A Fipni that is only turned off leaves its program there, which counts as off.
func TestTheProgramThatStays(t *testing.T) {
	list := taskList{"Fipni-none", ourselves(t), ""}
	if pid, _ := list.process(); pid != 0 {
		t.Skipf("a person's own Fipni runs here (process %d)", pid)
	}
	var both [2]windows.Handle
	for i, what := range []string{toStop, toRest} {
		event, err := newEvent(what, list.user)
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(event)
		both[i] = event
	}
	is := func(when string, want uint32) {
		t.Helper()
		if now, err := list.now(); err != nil || now != (moment{is: want, pid: os.Getpid()}) {
			t.Errorf("%s: %+v, %v, want %d", when, now, err, want)
		}
	}
	left := make(chan error, 1)
	stays := func() { go func() { left <- stay(both[0], both[1], list.user) }() }
	stays()
	if err := soon(t, "nobody turned it off, and it goes", left); err != nil {
		t.Error(err)
	}
	is("it runs", isRunning)
	if err := list.rest(); err != nil {
		t.Fatal(err)
	}
	is("it was asked, and Fipni has not stopped yet", isStopping)
	stays()
	for range 100 {
		if now, _ := list.now(); now.is == isPaused {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	is("it is off", isPaused)
	if err := list.stop(); err != nil {
		t.Fatal(err)
	}
	if err := soon(t, "it goes when it is told to stop", left); err != nil {
		t.Error(err)
	}
	is("it goes", isStopping)
}

// Everybody can make an event with the name of somebody else's Fipni, and so have any process
// taken for it. Only the person's own counts.
func TestAnEventThatSomebodyElseMade(t *testing.T) {
	me := ourselves(t)
	somebody, err := windows.StringToSid("S-1-5-21-1-2-3-4242")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []*windows.SID{me, somebody} {
		list := taskList{"Fipni-none", name, ""}
		if pid, _ := list.process(); pid != 0 {
			t.Skipf("a person's own Fipni runs here (process %d)", pid)
		}
		sd, err := windows.SecurityDescriptorFromString("O:" + me.String() + "D:(A;;GA;;;WD)")
		if err != nil {
			t.Fatal(err)
		}
		with := windows.SecurityAttributes{SecurityDescriptor: sd}
		with.Length = uint32(unsafe.Sizeof(with))
		event, err := windows.CreateEvent(&with, 1, 0, eventFor(toStop, name, os.Getpid()))
		if err != nil {
			t.Fatal(err)
		}
		pid, _ := list.process()
		windows.CloseHandle(event)
		want := 0
		if name == me {
			want = os.Getpid()
		}
		if pid != want {
			t.Errorf("an event of %s for the Fipni of %s: process %d counts as that, want %d", me, name, pid, want)
		}
	}
}

// TestWishes is no test: TestEndAFipniThatDoesNotStop starts this program again with it.
func TestWishes(t *testing.T) {
	switch os.Getenv("FIPNI_TEST_WISHES") {
	case "":
		t.Skip("only for another test")
	case "yes":
		if _, err := newEvent(toStop, ourselves(t)); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Println("ready")
	time.Sleep(time.Minute)
}

// TestAWindowOfItsOwn is no test: TestTheFilesOfTheWindow starts this program again with it.
func TestAWindowOfItsOwn(t *testing.T) {
	dir := os.Getenv("FIPNI_TEST_WINDOW")
	if dir == "" {
		t.Skip("only for another test")
	}
	// Go's own tests hold on to the first ones. Nothing in Fipni does.
	free := map[uintptr]int{os.Stdout.Fd(): 0, os.Stderr.Fd(): 0} // the numbers, and which event has got each
	os.Stdout, os.Stderr = os.NewFile(os.Stdout.Fd(), "the window"), os.NewFile(os.Stderr.Fd(), "the window")
	windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole").Call()
	// Sooner or later two of these get the numbers that are free now. Each has a name, which is
	// gone as soon as it is closed: its number would say nothing, as the next one gets that.
	name := func(n int) *uint16 {
		name, _ := windows.UTF16PtrFromString(fmt.Sprintf(`Local\Fipni-test-%d-%d`, os.Getpid(), n)) // it has no zero in it
		return name
	}
	events := 0
	for left := len(free); events < 5000 && left > 0; {
		events++
		event, err := windows.CreateEvent(nil, 0, 0, name(events))
		if err != nil {
			t.Fatal(err)
		}
		if _, is := free[uintptr(event)]; is {
			free[uintptr(event)] = events
			left--
		}
	}
	if err := messagesTo(filepath.Join(dir, "messages")); err != nil {
		t.Fatal(err)
	}
	for range 5 { // Go looks for files that nothing leads to, and closes them a moment later
		runtime.GC()
		time.Sleep(50 * time.Millisecond)
	}
	said := "every one is open"
	for n := 1; n <= events; n++ {
		event, err := windows.OpenEvent(windows.SYNCHRONIZE, false, name(n))
		if err != nil {
			said = fmt.Sprintf("Go closed event %d. The window's files had these numbers, and these events got them: %v. %v", n, free, err)
			break
		}
		windows.CloseHandle(event)
	}
	if err := os.WriteFile(filepath.Join(dir, "said"), []byte(said), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

// Fipni in a task lets go of its window, and Windows closes the window's files with it. Go must
// not close them once more: their numbers belong to something else by then.
func TestTheFilesOfTheWindow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FIPNI_TEST_WINDOW", dir)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	line, err := windows.UTF16PtrFromString(windows.EscapeArg(self) + " -test.run=^TestAWindowOfItsOwn$")
	if err != nil {
		t.Fatal(err)
	}
	// Not with os/exec, which hands files of its own over. The Task Scheduler hands over none,
	// and only then does Windows open some for the window, and close them with it.
	how := windows.StartupInfo{Flags: windows.STARTF_USESHOWWINDOW, ShowWindow: windows.SW_HIDE}
	how.Cb = uint32(unsafe.Sizeof(how))
	var is windows.ProcessInformation
	if err := windows.CreateProcess(nil, line, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, nil, &how, &is); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(is.Process)
	defer windows.CloseHandle(is.Thread)
	if ended, _ := windows.WaitForSingleObject(is.Process, 30_000); ended != windows.WAIT_OBJECT_0 {
		_ = windows.TerminateProcess(is.Process, 1)
		t.Fatal("it did not end within 30 seconds")
	}
	if said, err := os.ReadFile(filepath.Join(dir, "said")); err != nil || string(said) != "every one is open" {
		messages, _ := os.ReadFile(filepath.Join(dir, "messages"))
		t.Errorf("%s %v\n%s", said, err, messages)
	}
}

// Only Fipni itself is ended: not another program that has got its number since.
func TestEndAFipniThatDoesNotStop(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	list := taskList{"Fipni-none", ourselves(t), self}
	if pid, _ := list.process(); pid != 0 {
		t.Skipf("a person's own Fipni runs here (process %d)", pid)
	}
	child := func(program, wishes string) (*exec.Cmd, chan error) {
		c := exec.Command(program, "-test.run=^TestWishes$")
		c.Env = append(os.Environ(), "FIPNI_TEST_WISHES="+wishes)
		out, err := c.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill() })
		ready, ended := make(chan bool, 1), make(chan error, 1)
		go func() {
			said := make([]byte, 5)
			_, err := out.Read(said)
			ready <- err == nil
			ended <- c.Wait()
		}()
		if !soon(t, "the other program starts", ready) {
			t.Fatal("the other program did not start")
		}
		return c, ended
	}
	fipni, ended := child(self, "yes")
	if pid, is := list.process(); pid != fipni.Process.Pid || is != isRunning {
		t.Fatalf("Fipni is process %d, and %d was found", fipni.Process.Pid, pid)
	}
	other, otherEnded := child(self, "no")
	if err := list.end(other.Process.Pid); err != nil {
		t.Errorf("another program: %v", err)
	}
	select {
	case err := <-otherEnded:
		t.Errorf("another program was ended: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	// Nor one that takes wishes as Fipni does, and is not the installed program.
	installed := filepath.Join(t.TempDir(), "fipni.exe")
	for _, what := range []string{"there is no installed program", "another one is installed"} {
		list.program = installed
		if err := list.end(fipni.Process.Pid); err != nil {
			t.Errorf("%s: %v", what, err)
		}
		select {
		case err := <-ended:
			t.Fatalf("%s, and the process was ended: %v", what, err)
		case <-time.After(300 * time.Millisecond):
		}
		if err := os.WriteFile(installed, []byte("a program"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	list.program = self
	if err := list.end(fipni.Process.Pid); err != nil {
		t.Error(err)
	}
	soon(t, "it is ended", ended)
	if pid, _ := list.process(); pid != 0 {
		t.Errorf("it has ended, and process %d is still taken for Fipni", pid)
	}
	if err := list.end(fipni.Process.Pid); err != nil {
		t.Errorf("one that has ended already: %v", err)
	}

	// An upgrade puts the newer program in the place of the one that runs, and then has that
	// one stop.
	text, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installed, text, 0o755); err != nil {
		t.Fatal(err)
	}
	list.program = installed
	fipni, ended = child(installed, "yes")
	if err := replace(installed, strings.NewReader("a newer one"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := list.end(fipni.Process.Pid); err != nil {
		t.Error(err)
	}
	soon(t, "the one from before an upgrade is ended", ended)

	// For that one Windows may say the name from before, as above, or the one it has since.
	was := filepath.Join(filepath.Dir(installed), aside+"1.exe")
	if err := os.WriteFile(was, text, 0o755); err != nil {
		t.Fatal(err)
	}
	fipni, ended = child(was, "yes")
	if err := list.end(fipni.Process.Pid); err != nil {
		t.Error(err)
	}
	soon(t, "one that Windows calls by its new name is ended", ended)
}

func TestAnswers(t *testing.T) {
	for code, want := range map[uintptr]error{
		0: nil, 1: nil, 0x41303: nil,
		0x80070002: windows.ERROR_FILE_NOT_FOUND, 0x80070005: windows.ERROR_ACCESS_DENIED, 0xffffffff_80070005: windows.ERROR_ACCESS_DENIED,
		0x80041320: syscall.Errno(0x80041320),
	} {
		if got := answer(code); got != want {
			t.Errorf("%x: %v, want %v", code, got, want)
		}
	}
}

func TestLoggedIn(t *testing.T) {
	name, there := taskList{user: ourselves(t)}.loggedIn()
	if name == "" {
		t.Error("the person has no name")
	}
	t.Logf("%s is logged in: %v", name, there)
	system, err := windows.StringToSid("S-1-5-18") // Windows itself, which never logs in
	if err != nil {
		t.Fatal(err)
	}
	if name, there := (taskList{user: system}).loggedIn(); there && !wine() {
		t.Errorf("%s is said to be logged in", name)
	}
	if number := numberOf("S-1-5-18"); number != "S-1-5-18" {
		t.Error(number)
	}
	if number := numberOf("no such user, for sure"); number != "no such user, for sure" {
		t.Error(number)
	}
	if name, domain, _, err := ourselves(t).LookupAccount(""); err != nil || numberOf(domain+`\`+name) != ourselves(t).String() {
		t.Errorf(`%s\%s, %v, is %s`, domain, name, err, numberOf(domain+`\`+name))
	}
}

// Where a person's own is follows from who they are. The variable that names the home folder
// can be somebody else's, and Windows itself listens to it. (Wine does not, so there this
// shows less.)
func TestTheFoldersDoNotFollowAVariable(t *testing.T) {
	home, local, err := personsFolders()
	if err != nil {
		t.Fatal(err)
	}
	if usual, err := os.UserHomeDir(); err != nil || !strings.EqualFold(home, usual) || !strings.HasPrefix(strings.ToLower(local), strings.ToLower(home)+`\`) {
		t.Fatalf("the home folder is %q (%v), and these are %q and %q", usual, err, home, local)
	}
	for _, other := range []string{t.TempDir(), filepath.Join(t.TempDir(), "no such folder"), ""} {
		t.Setenv("USERPROFILE", other)
		if h, l, err := personsFolders(); h != home || !strings.EqualFold(l, local) || err != nil {
			t.Errorf("USERPROFILE is %q: %q and %q, %v; want %q and %q", other, h, l, err, home, local)
		}
		mine, err := JustMe(os.Getenv)
		if err != nil {
			t.Fatalf("USERPROFILE is %q: %v", other, err)
		}
		// Not Where, which asks for a task that is really there.
		if at := mine.(*installer).Places; at.Data != filepath.Join(home, ".fipni") || !strings.EqualFold(at.Log, filepath.Join(local, "Fipni", "fipni.log")) {
			t.Errorf("USERPROFILE is %q: the data is in %q, and the messages in %q", other, at.Data, at.Log)
		}
	}
}

// A person's own program is in a folder of theirs. Whoever else could change that would
// choose what runs as them, and a link would lead an administrator's window elsewhere.
func TestTheFoldersOfOnePerson(t *testing.T) {
	realWindows(t)
	who := ourselves(t).String()
	fresh := func() *installer {
		local := filepath.Join(t.TempDir(), "Local")
		// As Windows has it for a person: they, the administrators and Windows itself.
		give(t, local, "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;"+who+")")
		return newTask(&base{Places: windowsMine(local, local, who)}, nil, who, nil)
	}
	s := fresh()
	if err := s.topAlone(); err != nil {
		t.Errorf("nothing is there: %v", err)
	}
	for _, name := range []string{s.Program, s.unfinished()} {
		if err := replace(name, strings.NewReader("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.topAlone(); err != nil {
		t.Errorf("as Fipni makes them: %v", err)
	}
	info, err := os.Lstat(s.Program)
	if err != nil || !s.unchangeable(info) {
		t.Errorf("the person's own program counts as one that others may change: %v", err)
	}
	const users = "*S-1-5-32-545"
	if out, err := exec.Command("icacls", s.Program, "/grant", users+":M").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if s.unchangeable(info) {
		t.Error("every user may change the program")
	}
	for _, which := range []func(*installer) string{func(s *installer) string { return s.Top }, func(s *installer) string { return s.aside }} {
		s := fresh()
		folder := which(s)
		mkdir(t, folder)
		if out, err := exec.Command("icacls", folder, "/grant", users+":(OI)(CI)M").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if err := s.topAlone(); !isErr(err, "err_service_mine_open") || !strings.Contains(err.Error(), folder) {
			t.Errorf("every user may change %s: %v", folder, err)
		}
		s = fresh()
		folder = which(s)
		mkdir(t, filepath.Dir(folder))
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", folder, t.TempDir()).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if err := s.topAlone(); !isErr(err, "err_service_mine_open") {
			t.Errorf("%s is a link: %v", folder, err)
		}
	}

	// A person may have the folder for all their programs on another drive. An administrator's
	// window does not follow that link.
	s = fresh()
	programs := filepath.Dir(s.Top)
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", programs, t.TempDir()).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := s.topAlone(); isErr(err, "err_service_mine_open") != Administrator() || err != nil && !strings.Contains(err.Error(), programs) {
		t.Errorf("%s is a link, administrator %v: %v", programs, Administrator(), err)
	}
}
