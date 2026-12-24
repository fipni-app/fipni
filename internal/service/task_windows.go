package service

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/fipni-app/fipni/internal/i18n"
)

// This is how the Task Scheduler is asked about a person's own Fipni (task.go), and how
// that one is told to stop.

// me is the person this program runs as, by number.
func me() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return user.User.Sid, nil
}

// numberOf is the number of a user whom a task names by number or by name, or the same text
// when there is no such user.
func numberOf(user string) string {
	if _, err := windows.StringToSid(user); err == nil {
		return user
	}
	sid, _, _, err := windows.LookupSID("", user)
	if err != nil {
		return user
	}
	return sid.String()
}

// ---- the wish to stop

// A Fipni in a task has no window for Ctrl+C, and Windows would only end it, in the middle of
// whatever it does. So it makes an "event": a thing of Windows' with a name, which one
// program raises and another one waits for. The name has the number of the process in it, so
// the event also says which process is Fipni, and it is gone as soon as that has ended,
// however it ended. "Global" is for a person who is logged in twice, such as at the desk
// and from afar.
//
// There are three. What the first two ask for is in asTask; the last one is there while the
// program runs without Fipni in it.
const (
	toStop = "stop" // stop, and end the program
	toRest = "rest" // stop, and stay
	atRest = "off"
)

func eventFor(what string, user *windows.SID, pid int) *uint16 {
	name, _ := windows.UTF16PtrFromString(fmt.Sprintf(`Global\Fipni-%s-%s-%d`, what, user, pid)) // it has no zero in it
	return name
}

// newEvent makes an event for this process, which only the person, the administrators and
// Windows itself may raise. It is the person's, also when an administrator's window makes it:
// that is how Fipni's is known (madeBy).
func newEvent(what string, user *windows.SID) (windows.Handle, error) {
	sd, err := windows.SecurityDescriptorFromString(onlyFor(user, "GA"))
	if err != nil {
		return 0, err
	}
	with := windows.SecurityAttributes{SecurityDescriptor: sd}
	with.Length = uint32(unsafe.Sizeof(with))
	const stays = 1 // once it is raised, until the end
	event, err := windows.CreateEvent(&with, stays, 0, eventFor(what, user, windows.Getpid()))
	if err != nil && event != 0 { // somebody else made it before, and may not raise it
		windows.CloseHandle(event)
		return 0, err
	}
	return event, err
}

// madeBy says whether an event is this person's. Everybody on the computer can make one of any
// name, and so with the number of any process. Fipni would take that process for its own, and
// end it when it does not stop.
func madeBy(event windows.Handle, user *windows.SID) bool {
	sd, err := windows.GetSecurityInfo(event, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	return err == nil && owner != nil && owner.Equals(user)
}

// taskList is Windows' own list of tasks, for one of them.
type taskList struct {
	name    string
	user    *windows.SID
	program string // the installed one
}

// process is the Fipni of this person's that was started as a task, or 0, and how it is.
func (l taskList) process() (pid int, is uint32) {
	eachProcess(func(p *windows.SYSTEM_PROCESS_INFORMATION) bool {
		there, stopping := l.raised(toStop, int(p.UniqueProcessID))
		if !there {
			return true
		}
		pid, is = int(p.UniqueProcessID), isRunning
		_, resting := l.raised(toRest, pid)
		if off, _ := l.raised(atRest, pid); stopping || resting && !off {
			is = isStopping
		} else if off {
			is = isPaused
		}
		return false
	})
	return pid, is
}

// raised says whether an event of this person's is there for a process, and whether it was
// raised.
func (l taskList) raised(what string, pid int) (there, raised bool) {
	event, err := windows.OpenEvent(windows.SYNCHRONIZE|windows.READ_CONTROL, false, eventFor(what, l.user, pid))
	if err != nil {
		return false, false
	}
	defer windows.CloseHandle(event)
	if !madeBy(event, l.user) {
		return false, false
	}
	is, _ := windows.WaitForSingleObject(event, 0)
	return true, is == windows.WAIT_OBJECT_0
}

func (l taskList) stop() error { return l.raise(toStop) }
func (l taskList) rest() error { return l.raise(toRest) }

func (l taskList) raise(what string) error {
	pid, _ := l.process()
	if pid == 0 {
		return nil // it has ended by itself in the meantime
	}
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, eventFor(what, l.user, pid))
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	if err != nil {
		return failed("OpenEvent", err)
	}
	defer windows.CloseHandle(event)
	return failed("SetEvent", windows.SetEvent(event))
}

// end ends a Fipni that did not stop, at once.
func (l taskList) end(pid int) error {
	if pid == 0 { // Windows says that it runs, and it has not come as far as the event
		return l.with("IRegisteredTask.Stop", func(_, task *object) error { return task.call(taskStop, 0) })
	}
	process, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil // there is no such process any more
	}
	if err != nil {
		return failed("OpenProcess", err)
	}
	defer windows.CloseHandle(process)
	// Windows gives the number of a process that has ended to another one, but not while it
	// is open here. So this is asked now, and not before.
	if now, _ := l.process(); now != pid || !l.runs(pid) {
		return nil // and whoever asked for it sees that it is still there
	}
	return failed("TerminateProcess", windows.TerminateProcess(process, 1))
}

// runs says whether a process was started from the installed program, or from one that was
// there before an upgrade and is set aside now. What process found is good enough to ask it to
// stop. To end it, which is not a question, it has to be Fipni's program too: an
// administrator's window may end every process there is.
func (l taskList) runs(pid int) bool {
	for _, program := range append(setAside(l.program), l.program) {
		if info, err := os.Stat(program); err == nil && startedFrom(pid, info) {
			return true
		}
	}
	return false
}

func (taskList) since(pid int) time.Time { return startedAt(pid) }

// ---- the list

// object is a thing of Windows' that is asked through a table of functions, which Microsoft
// calls COM. Its first words are where that table is.
type object struct{ functions *[32]uintptr }

// The places of the functions in those tables, counted from 0. They are in taskschd.h, which
// Microsoft gives to everyone who writes programs for Windows, and never change.
const (
	release = 2

	serviceGetFolder = 7
	serviceConnect   = 10

	folderGetTask      = 13
	folderDeleteTask   = 15
	folderRegisterTask = 16

	taskGetState      = 9
	taskPutEnabled    = 11
	taskRun           = 12
	taskGetLastResult = 16
	taskGetXml        = 20
	taskStop          = 23
)

// call calls one of them. What goes in is kept where it is until it returns, but only when it
// is made into a number between the brackets of the call: uintptr(unsafe.Pointer(&x)). Go
// moves what a function holds when it needs more room, and a number that was put in a
// variable before would lead to where it was (TestAddressesAreMadeInTheCall).
//
//go:uintptrescapes
//go:noinline
func (o *object) call(function int, with ...uintptr) error {
	code, _, _ := syscall.SyscallN(o.functions[function], append([]uintptr{uintptr(unsafe.Pointer(o))}, with...)...)
	return answer(code)
}

// answer is what such a function says, as an error. Most of them are the usual ones of
// Windows', which have another number in front here.
func answer(code uintptr) error {
	const usual, front = 0x8007_0000, 0xffff_0000
	switch code := uint32(code); {
	case int32(code) >= 0:
		return nil
	case code&front == usual:
		return syscall.Errno(code &^ front)
	default:
		return syscall.Errno(code)
	}
}

// variant is a value of any kind. Only one without a value and a text are used.
//
// Some functions want the value itself, and get where it is. That is how 64-bit Windows hands
// over anything this large. Each value is then the function's own, so no two are the same one.
type variant struct {
	kind uint16
	_    [3]uint16
	text *uint16
	_    uintptr
}

const isText = 8 // VT_BSTR

// 32-bit Windows wants the whole value there, and would take what comes after it for the rest.
// So Fipni does not build for it: this line is the error.
const _ = unsafe.Sizeof(uintptr(0)) - 8

var (
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	oleaut32 = windows.NewLazySystemDLL("oleaut32.dll")

	createInstance = ole32.NewProc("CoCreateInstance")
	allocString    = oleaut32.NewProc("SysAllocString")
	freeString     = oleaut32.NewProc("SysFreeString")
)

// taskString is a text the way these functions take it. Free it with freeString.
func taskString(text string) (*uint16, error) {
	from, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return nil, err
	}
	var made *uint16
	at, _, _ := allocString.Call(uintptr(unsafe.Pointer(from)))
	*(*uintptr)(unsafe.Pointer(&made)) = at
	if made == nil {
		return nil, windows.ERROR_OUTOFMEMORY
	}
	return made, nil
}

func free16(text *uint16) { freeString.Call(uintptr(unsafe.Pointer(text))) }

// inFolder opens the list and does something with its main folder, where everybody may put
// a task of their own.
func (l taskList) inFolder(do func(folder *object, name *uint16) error) error {
	// These things belong to the thread that asked for them.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && !errors.Is(err, syscall.Errno(1)) { // 1: once more
		return failed("CoInitializeEx", err)
	}
	defer windows.CoUninitialize()
	var (
		taskScheduler = windows.GUID{Data1: 0x0f87369f, Data2: 0xa4e5, Data3: 0x4cfc, Data4: [8]byte{0xbd, 0x3e, 0x73, 0xe6, 0x15, 0x45, 0x72, 0xdd}}
		taskService   = windows.GUID{Data1: 0x2faba4c7, Data2: 0x4da9, Data3: 0x4013, Data4: [8]byte{0x96, 0x97, 0x20, 0xcc, 0x3f, 0xd4, 0x0f, 0x85}}
		service       *object
		folder        *object
	)
	const inThisProgram = 1 // CLSCTX_INPROC_SERVER
	code, _, _ := createInstance.Call(uintptr(unsafe.Pointer(&taskScheduler)), 0, inThisProgram, uintptr(unsafe.Pointer(&taskService)), uintptr(unsafe.Pointer(&service)))
	if err := answer(code); err != nil {
		return failed("CoCreateInstance", err)
	}
	defer service.call(release)
	// Four times nothing: this computer, as the person who asks.
	if err := service.call(serviceConnect, uintptr(unsafe.Pointer(&variant{})), uintptr(unsafe.Pointer(&variant{})),
		uintptr(unsafe.Pointer(&variant{})), uintptr(unsafe.Pointer(&variant{}))); err != nil {
		return failed("ITaskService.Connect", err)
	}
	top, err := taskString(`\`)
	if err != nil {
		return err
	}
	defer free16(top)
	if err := service.call(serviceGetFolder, uintptr(unsafe.Pointer(top)), uintptr(unsafe.Pointer(&folder))); err != nil {
		return failed("ITaskService.GetFolder", err)
	}
	defer folder.call(release)
	name, err := taskString(l.name)
	if err != nil {
		return err
	}
	defer free16(name)
	return do(folder, name)
}

// with opens the task and does something with it. When there is none, the error is an
// fs.ErrNotExist.
func (l taskList) with(what string, do func(folder, task *object) error) error {
	return l.inFolder(func(folder *object, name *uint16) error {
		var task *object
		if err := folder.call(folderGetTask, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&task))); err != nil {
			return failed("ITaskFolder.GetTask", err)
		}
		defer task.call(release)
		return failed(what, do(folder, task))
	})
}

func (l taskList) find() (e entry, err error) {
	err = l.with("IRegisteredTask.Xml", func(_, task *object) error {
		var text *uint16
		if err := task.call(taskGetXml, uintptr(unsafe.Pointer(&text))); err != nil {
			return err
		}
		defer free16(text)
		e, err = taskEntry(windows.UTF16PtrToString(text), numberOf)
		return err
	})
	return e, err
}

func (l taskList) now() (moment, error) {
	if pid, is := l.process(); pid != 0 {
		return moment{is: is, pid: pid}, nil
	}
	// The same numbers for how a task is, and for how it ended, as Microsoft gives them.
	const (
		queued  = 2
		running = 4
		notYet  = 0x41303 // SCHED_S_TASK_HAS_NOT_RUN
		runsNow = 0x41301 // SCHED_S_TASK_RUNNING
	)
	var state int32
	var last uint32
	err := l.with("IRegisteredTask.State", func(_, task *object) error {
		return errors.Join(task.call(taskGetState, uintptr(unsafe.Pointer(&state))), task.call(taskGetLastResult, uintptr(unsafe.Pointer(&last))))
	})
	if err != nil {
		return moment{}, err
	}
	switch last {
	case notYet:
		last = neverRan
	case runsNow:
		last = 0
	}
	if state == queued || state == running {
		return moment{is: isStarting}, nil // or it has ended, and Windows has not seen that yet
	}
	return moment{is: isStopped, ended: last}, nil
}

func (l taskList) add(e entry) error {
	return l.inFolder(func(folder *object, name *uint16) error {
		text, err := taskString(taskText(e))
		if err != nil {
			return err
		}
		defer free16(text)
		// Who may change the task: also the person in an ordinary window, when it was made in
		// an administrator's.
		rights, err := taskString("D:(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;" + l.user.String() + ")")
		if err != nil {
			return err
		}
		defer free16(rights)
		const (
			onlyNew  = 2 // TASK_CREATE
			loggedIn = 3 // TASK_LOGON_INTERACTIVE_TOKEN: no password, and only while they are
		)
		var task *object
		// The two that are empty are the user and the password: the user is named in the text.
		if err := folder.call(folderRegisterTask, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(text)), onlyNew,
			uintptr(unsafe.Pointer(&variant{})), uintptr(unsafe.Pointer(&variant{})), loggedIn,
			uintptr(unsafe.Pointer(&variant{kind: isText, text: rights})), uintptr(unsafe.Pointer(&task))); err != nil {
			return failed("ITaskFolder.RegisterTask", err)
		}
		return task.call(release)
	})
}

// starts turns the task on or off. What starts it is in its text.
func (l taskList) starts(when uint32) error {
	on := uintptr(0xffff) // Windows' "true" here
	if when == turnedOff {
		on = 0
	}
	return l.with("IRegisteredTask.Enabled", func(_, task *object) error { return task.call(taskPutEnabled, on) })
}

func (l taskList) start() error {
	const (
		alreadyRuns = syscall.Errno(0x8004131F) // SCHED_E_ALREADY_RUNNING
		notLoggedIn = syscall.Errno(0x80041320) // SCHED_E_USER_NOT_LOGGED_ON
	)
	name, there := l.loggedIn()
	if !there {
		return i18n.Err("err_service_not_logged_in", name)
	}
	return l.with("IRegisteredTask.Run", func(_, task *object) error {
		var run *object
		err := task.call(taskRun, uintptr(unsafe.Pointer(&variant{})), uintptr(unsafe.Pointer(&run)))
		if run != nil {
			_ = run.call(release)
		}
		switch {
		case errors.Is(err, alreadyRuns): // Windows has started it by itself in the meantime
			return nil
		case errors.Is(err, notLoggedIn):
			return i18n.Err("err_service_not_logged_in", name)
		}
		return err
	})
}

func (l taskList) remove() error {
	return l.inFolder(func(folder *object, name *uint16) error {
		return failed("ITaskFolder.DeleteTask", folder.call(folderDeleteTask, uintptr(unsafe.Pointer(name)), 0))
	})
}

var sessionInformation = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")

// loggedIn says whether the person has a desktop open on this computer, at its screen or from
// afar: Windows starts a person's task nowhere else, and does not say so. Whoever comes in
// over SSH has none, and neither has an account that was only used for one command. Where
// this cannot be found out, the answer is yes, and the start itself will show it.
func (l taskList) loggedIn() (name string, there bool) {
	name, domain, _, err := l.user.LookupAccount("")
	if err != nil {
		return l.user.String(), true
	}
	var first *windows.WTS_SESSION_INFO
	var count uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &first, &count); err != nil {
		return name, true
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(first)))
	const userName, domainName = 5, 7
	ask := func(session uint32, what uintptr) string {
		var text *uint16
		var size uint32
		if ok, _, _ := sessionInformation.Call(0, uintptr(session), what, uintptr(unsafe.Pointer(&text)), uintptr(unsafe.Pointer(&size))); ok == 0 {
			return ""
		}
		defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(text)))
		return windows.UTF16PtrToString(text)
	}
	for _, session := range unsafe.Slice(first, count) {
		if strings.EqualFold(ask(session.SessionID, userName), name) && strings.EqualFold(ask(session.SessionID, domainName), domain) {
			return name, true
		}
	}
	return name, false
}
