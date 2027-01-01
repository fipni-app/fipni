//go:build windows

package service

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/whocan"
)

// This is what only Windows has: lists of who may do what with a file (access.go), a list
// of services (scm.go), and its own ways to ask about a program that runs. How its list of
// tasks is asked is in task_windows.go.

// windowsPlaces are the places on this computer. Windows itself is asked where they are:
// the variables with the same answer can be set by whoever starts this program.
//
// It notes the second one as a folder on the drive that the variable SystemDrive names, and
// asks this program for that. So the variable is made right first. The folder of Windows
// itself, which is on the same drive, follows no variable.
func windowsPlaces() (Places, error) {
	itself, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return Places{}, err
	}
	if err := os.Setenv("SystemDrive", filepath.VolumeName(itself)); err != nil {
		return Places{}, err
	}
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return Places{}, err
	}
	keeps, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return Places{}, err
	}
	return windowsOwn(programs, keeps), nil
}

// OwnUser is the service that runs Fipni as a user of its own. Only an administrator can
// change it; anyone can ask for its state.
func OwnUser() (Service, error) {
	places, err := windowsPlaces()
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return newSCM(&base{places, here(self)}, windowsList{}), nil
}

// JustMe is the task that runs Fipni as the person who types this. An administrator's window
// is that person's too, so there it is the same one.
func JustMe(func(string) string) (Service, error) {
	who, err := me()
	if err != nil {
		return nil, err
	}
	home, local, err := personsFolders()
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	places := windowsMine(local, home, who.String())
	list := taskList{places.File, who, places.Program}
	at := here(self)
	at.grace = 15 * time.Second // Windows may take a moment until it starts a task
	at.own, at.ownThere = windowsUser, func(string) bool {
		_, err := windowsList{}.find()
		return !errors.Is(err, fs.ErrNotExist)
	}
	return newTask(&base{places, at}, list, who.String(), list.end), nil
}

// personsFolders are the home folder of the person this program runs as, and their folder for
// what programs keep on this computer alone. Nobody looks here whether they can be opened:
// "status" needs neither, and an install looks at what it uses (topAlone).
//
// Windows knows the first by who the person is. The second it makes out of the variable
// USERPROFILE, which can be somebody else's: a program that is started as another user may
// get the variables of whoever started it.
func personsFolders() (home, local string, err error) {
	variable, missing := os.UserHomeDir()
	home, err = windows.GetCurrentProcessToken().GetUserProfileDirectory()
	if err != nil { // Windows has made no folder for this person yet
		home, err = variable, missing
	}
	if err != nil {
		return "", "", err
	}
	// It is "" when Windows cannot say, such as before it has read the person's settings.
	told, _ := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, windows.KF_FLAG_DONT_VERIFY)
	return home, localOf(home, variable, told), nil
}

// here is this computer.
func here(self string) computer {
	return computer{
		free:    free,
		listens: listensAt,
		runs:    startedFrom,
		self:    self,
		look:    200 * time.Millisecond,
		settle:  time.Second,
		limit:   time.Minute,
	}
}

// Administrator says whether this program may do what an administrator may. Windows gives
// that to a program only when the person said so, whoever they are.
func Administrator() bool { return windows.GetCurrentProcessToken().IsElevated() }

// InstalledData is the data folder of the service, when the program that is running now is
// the installed one, and "" for another program.
func InstalledData(getenv func(string) string) (string, error) {
	places, err := windowsPlaces()
	if err != nil {
		return "", err
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return places.dataOf(self, getenv("FIPNI_DATA"))
}

// HoldData makes sure that this command works in the folder that dir names, for as long as it
// runs, when that is a folder of the service's and this is an administrator's window. Then
// the command may do everything, and Fipni's own user must not be able to lead it elsewhere.
func HoldData(dir string) error {
	if started || !Administrator() {
		return nil
	}
	places, err := windowsPlaces()
	if err != nil {
		return nil // dir is a folder that the person named: InstalledData has found none
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	inside, err := filepath.Rel(places.Home, dir)
	if err != nil || inside == "." || !filepath.IsLocal(inside) {
		return nil // not in Fipni's folder
	}
	// The folder itself, before and after: until something in it is held, it could be changed too.
	if _, err := ownFolder(places.Home); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := hold(places.Home, filepath.Join(places.Home, inside)); err != nil {
		return err
	}
	_, err = ownFolder(places.Home)
	return err
}

// ---- who may do what with a file

// makeFolder makes a folder with this list. A new one has it from the first moment: nobody can
// open it before it is closed to them.
//
// One that is there gets the list only when nobody else than those known can change it. The
// error is refused otherwise, also when somebody made it a moment ago: whoever did may still
// have it open, and Windows lets them go on with that whatever the list says later. What is
// looked at here is what gets the list, not whatever has the name by then.
func makeFolder(path, list string, refused error, known ...string) error {
	sd, err := windows.SecurityDescriptorFromString(list)
	if err != nil {
		return &fs.PathError{Op: "SecurityDescriptorFromString", Path: path, Err: err}
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	with := windows.SecurityAttributes{SecurityDescriptor: sd}
	with.Length = uint32(unsafe.Sizeof(with))
	if err := windows.CreateDirectory(name, &with); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrExist) {
		return &fs.PathError{Op: "CreateDirectory", Path: path, Err: err}
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	lines, _, err := sd.DACL()
	if err != nil {
		return err
	}
	at, err := openItself(path, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(at)
	if a, folder, err := openAccess(at, path); err != nil {
		return err
	} else if !folder || a.Lets(mayChange, known...) {
		return refused
	}
	const what = windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	if err := windows.SetSecurityInfo(at, windows.SE_FILE_OBJECT, what, owner, nil, lines, nil); err != nil {
		return &fs.PathError{Op: "SetSecurityInfo", Path: path, Err: err}
	}
	return nil
}

// ownPlace looks whether Fipni's folder is there and is what it should be: everybody may
// make a folder where it goes, and one that somebody else made or can change is not taken
// over. closed says whether it is there and nobody else can look into it.
func (s *installer) ownPlace() (makeUser, closed bool, err error) {
	if err := s.topAlone(); err != nil {
		return false, false, err
	}
	closed, err = ownFolder(s.Home)
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	}
	return false, closed, err
}

// ownFolder makes sure that Fipni's folder is one, and that only Fipni and the administrators
// can change it. closed says whether nobody else can look into it either.
func ownFolder(home string) (closed bool, err error) {
	a, folder, err := folderAccess(home)
	if err != nil {
		return false, err
	}
	fipni := serviceUser(Name)
	if !folder || a.Lets(mayChange, fipni) {
		return false, i18n.Err("err_service_folder_open", home)
	}
	return !a.Lets(mayAnything, fipni), nil
}

// known are the users who may change the installed program, next to the administrators: for
// a person's own Fipni that person, and nobody for the service.
func (s *installer) known() ([]string, error) {
	if s.Own {
		return nil, nil
	}
	who, err := me()
	if err != nil {
		return nil, err
	}
	return []string{who.String()}, nil
}

// topAlone makes sure that nobody but the administrators can change the folder of the
// program: whoever else could would choose what runs. And that nobody else can open what is
// in Fipni's own folder.
//
// A person's own Fipni is in folders that this person can change, and nobody else. The
// second one is for its messages. A link in the place of one is refused: an administrator's
// window would write to wherever it leads.
func (s *installer) topAlone() error {
	if !s.Own {
		folders := []string{s.Top, s.aside}
		if Administrator() {
			// The one above it may well be a link of the person's own, to another drive. But this
			// window may do more than whatever made that link, so it does not follow it.
			folders = append(folders, filepath.Dir(s.Top))
		}
		for _, folder := range folders {
			if err := s.mineAlone(folder); err != nil {
				return err
			}
		}
		return nil
	}
	a, folder, err := folderAccess(s.Top)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && (!folder || a.Lets(mayChange)) {
		return i18n.Err("err_service_top_open", s.Top)
	}
	open, err := openInside(s.Home)
	if err != nil {
		return err
	}
	if open != "" && open != s.Home { // the folder itself is for ownPlace, and makePlace closes it
		return i18n.Err("err_service_inside_open", open, `icacls "`+filepath.Join(s.Home, "*")+`" /reset /T`)
	}
	return nil
}

// mineAlone makes sure that a folder for a person's own Fipni is one, if it is there, and that
// nobody but this person and the administrators can change it.
func (s *installer) mineAlone(folder string) error {
	known, err := s.known()
	if err != nil {
		return err
	}
	a, is, err := folderAccess(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !is || a.Lets(mayChange, known...) {
		return i18n.Err("err_service_mine_open", folder)
	}
	return nil
}

// asideAlone is that for the folder where an uninstall writes down a changed entry.
func (s *installer) asideAlone() error {
	if !s.Own {
		return s.mineAlone(s.aside)
	}
	_, err := ownFolder(s.Home)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// asInstalled makes sure before a restart that everything is still as an install leaves it.
// An install closes a folder that others can look into, and puts its own program in the
// place of one that others can change. A restart does neither, so it stops there and says
// what does.
func (s *installer) asInstalled() error {
	again := `.\fipni.exe service install`
	if s.Own {
		_, closed, err := s.ownPlace()
		if err != nil {
			return err
		}
		if !closed { // and nobody has looked at what is in it
			return i18n.Err("err_service_home_open", s.Home, "& "+PowerShell(s.Program)+" service install")
		}
	} else {
		again += " --just-me"
		if err := s.topAlone(); err != nil {
			return err
		}
	}
	info, err := os.Lstat(s.Program)
	if err != nil {
		return err
	}
	if !s.unchangeable(info) {
		return i18n.Err("err_service_program_open", s.Program, again)
	}
	return nil
}

// openInside gives the first file or folder that others can open, of Fipni's folder and
// what is in it, or "". On Windows a closed folder does not close what is in it: whoever
// knows the name of a file gets to it by the file's own list. One that was moved there still
// has the list of its old place.
func openInside(folder string) (open string, err error) {
	fipni := serviceUser(Name)
	err = filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !d.Type().IsRegular() {
			return nil // a link, and what it leads to is not in here
		}
		var a access
		if err == nil {
			a, err = whocan.Of(path)
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil // a Fipni that runs has removed it since
		}
		if err == nil && a.Held().Lets(mayAnything, fipni) {
			open, err = path, fs.SkipAll
		}
		return err
	})
	return open, err
}

// makePlace makes the two folders, and closes Fipni's own to everyone else.
func (s *installer) makePlace(context.Context, bool, Say) error {
	// Once more: somebody may have made the folder since Install looked. And makeFolder looks
	// at one that somebody makes right after this.
	_, closed, err := s.ownPlace()
	if err != nil {
		return err
	}
	if err := makeFolder(s.Top, onlyThese(mayRead(everyone)), i18n.Err("err_service_top_open", s.Top)); err != nil {
		return err
	}
	fipni := serviceUser(Name)
	if err := makeFolder(s.Home, onlyThese(mayWrite(fipni)), i18n.Err("err_service_folder_open", s.Home), fipni); err != nil {
		return err
	}
	if !closed {
		if err := closeInside(s.Home); err != nil {
			return err
		}
	}
	_, _, err = s.ownPlace()
	return err
}

// closeInside gives everything in a folder the list that follows from the folder's own, as
// the command in err_service_inside_open does. Windows hands a folder's new list down by
// itself, but leaves out what has a list of its own and what it cannot open at that moment,
// and does not say so. So each file and folder is told by itself.
//
// One that cannot be closed is no error here: ownPlace looks at everything after this, and
// names what is still open.
func closeInside(folder string) error {
	sd, err := windows.SecurityDescriptorFromString("D:") // no line of its own, only the folder's
	if err != nil {
		return err
	}
	none, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if none == nil { // no list at all would open it to everybody
		return windows.ERROR_INVALID_ACL
	}
	const what = windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	return filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err == nil && path != folder && (d.IsDir() || d.Type().IsRegular()) { // a link leads out of here
			_ = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, what, nil, nil, none, nil)
		}
		return nil
	})
}

// unchangeable says whether the installed program is an ordinary file that nobody but the
// administrators can change, and the person whose own Fipni it is.
func (s *installer) unchangeable(info fs.FileInfo) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	known, err := s.known()
	if err != nil {
		return false
	}
	a, err := whocan.Of(s.Program)
	return err == nil && !a.Lets(mayChange, known...)
}

// ---- a program that runs

// moveOver puts a file in the place of another one. Windows does not let a program that
// runs be replaced, only be given another name. So that one is set aside, and goes on
// running; sweep removes it when it has ended.
func moveOver(from, to string) error {
	// Whoever owns a file can change who may write to it, and what an administrator makes
	// may belong to the person they are. When this does not work, unchangeable says so.
	if owner, err := windows.StringToSid(administrators); err == nil {
		_ = windows.SetNamedSecurityInfo(from, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, owner, nil, nil, nil)
	}
	first := os.Rename(from, to)
	if first == nil {
		return nil
	}
	old := filepath.Join(filepath.Dir(to), aside+strings.TrimPrefix(filepath.Base(from), ".fipni-"))
	if err := patiently(func() error { return os.Rename(to, old) }); err != nil {
		return cmp.Or(first, err)
	}
	if err := patiently(func() error { return os.Rename(from, to) }); err != nil {
		return errors.Join(err, patiently(func() error { return os.Rename(old, to) }))
	}
	_ = os.Remove(old) // works when it was not running after all
	return nil
}

// patiently tries something again for a moment: a program that looks for viruses holds on
// to each new file for as long as it reads it.
func patiently(do func() error) (err error) {
	for range 20 {
		if err = do(); err == nil || !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, fs.ErrPermission) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

// waitEnded waits until no other process is still running from the installed program.
// Windows counts the service as stopped a moment before that, and until then the file
// cannot be deleted. This command is that file too, so its own process does not count.
func (w *scm) waitEnded(ctx context.Context) error {
	info, err := os.Stat(w.Program)
	if err != nil {
		return nil
	}
	self := os.Getpid()
	for end := time.Now().Add(w.retry); ; wait(ctx, w.look) {
		pid := 0
		eachProcess(func(p *windows.SYSTEM_PROCESS_INFORMATION) bool {
			if int(p.UniqueProcessID) != self && startedFrom(int(p.UniqueProcessID), info) {
				pid = int(p.UniqueProcessID)
				return false
			}
			return true
		})
		if pid == 0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(end) {
			return i18n.Err("err_service_still_running", pid)
		}
	}
}

// startedFrom says whether a process was started from this very file. Windows says which
// file that was without a right to look into the process, which an administrator does not
// have for one of another user.
func startedFrom(pid int, file fs.FileInfo) bool {
	const most = 32 << 10 // letters, more than any path has
	name := make([]uint16, most)
	question := struct {
		pid  uintptr
		name windows.NTUnicodeString
	}{uintptr(pid), windows.NTUnicodeString{MaximumLength: 2*most - 2, Buffer: &name[0]}}
	if err := windows.NtQuerySystemInformation(windows.SystemProcessIdInformation, unsafe.Pointer(&question), uint32(unsafe.Sizeof(question)), nil); err != nil {
		return false
	}
	// It begins with the drive's own name, such as \Device\HarddiskVolume3. Wine, where the
	// tests can run too, begins it with the drive's letter.
	path, letter := strings.CutPrefix(windows.UTF16ToString(name), `\??\`)
	if letter {
		path = `\\?\` + path
	} else {
		path = `\\?\GLOBALROOT` + path
	}
	info, err := os.Stat(path)
	return err == nil && os.SameFile(info, file)
}

// startedAt is when a process was started, or zero.
func startedAt(pid int) (at time.Time) {
	eachProcess(func(p *windows.SYSTEM_PROCESS_INFORMATION) bool {
		if int(p.UniqueProcessID) != pid {
			return true
		}
		made := windows.Filetime{LowDateTime: uint32(p.CreateTime), HighDateTime: uint32(p.CreateTime >> 32)}
		at = time.Unix(0, made.Nanoseconds())
		return false
	})
	return at
}

// eachProcess goes through the processes of this computer, until look says that it has seen
// enough.
func eachProcess(look func(*windows.SYSTEM_PROCESS_INFORMATION) (more bool)) {
	for size := uint32(256 << 10); size <= 64<<20; size *= 2 {
		list := make([]uint64, size/8) // in steps that the numbers in it need
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&list[0]), size, nil)
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			continue
		}
		if err != nil {
			return
		}
		for at := unsafe.Pointer(&list[0]); ; {
			p := (*windows.SYSTEM_PROCESS_INFORMATION)(at)
			if !look(p) || p.NextEntryOffset == 0 {
				return
			}
			at = unsafe.Add(at, p.NextEntryOffset)
		}
	}
}

var tcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// listensAt gives the addresses that a process takes connections at.
func listensAt(pid int) ([]string, error) {
	var all []string
	for _, kind := range []struct{ family, row, address, port, pid int }{
		{windows.AF_INET, 24, 4, 8, 20},
		{windows.AF_INET6, 56, 0, 20, 52},
	} {
		table, err := listeners(kind.family)
		if err != nil {
			return nil, err
		}
		number := func(at int) int { return int(*(*uint32)(unsafe.Pointer(&table[at]))) }
		for i := range number(0) {
			row := 4 + i*kind.row
			if number(row+kind.pid) != pid {
				continue
			}
			long := 4
			if kind.family == windows.AF_INET6 {
				long = 16
			}
			ip, _ := netip.AddrFromSlice(table[row+kind.address : row+kind.address+long])
			port := uint16(table[row+kind.port])<<8 | uint16(table[row+kind.port+1])
			all = append(all, netip.AddrPortFrom(ip, port).String())
		}
	}
	return all, nil
}

// listeners is Windows' table of the addresses of one kind that take connections: how many
// there are, and then a row for each.
func listeners(family int) ([]byte, error) {
	const withProcess = 3 // TCP_TABLE_OWNER_PID_LISTENER
	size := uint32(16 << 10)
	for range 10 { // it can grow between two questions
		table := make([]byte, size)
		code, _, _ := tcpTable.Call(uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), withProcess, 0)
		switch syscall.Errno(code) {
		case 0:
			return table, nil
		case windows.ERROR_INSUFFICIENT_BUFFER:
			size += 4 << 10
		default:
			return nil, i18n.Err("err_service_command", "GetExtendedTcpTable", syscall.Errno(code))
		}
	}
	return nil, i18n.Err("err_service_command", "GetExtendedTcpTable", windows.ERROR_INSUFFICIENT_BUFFER)
}

// ---- the list of services

// windowsList is Windows' own list. Each question opens it with no more rights than that
// question needs, as everybody may ask, and only an administrator may change it.
type windowsList struct{}

const asks = windows.SERVICE_QUERY_CONFIG | windows.SERVICE_QUERY_STATUS

// with opens the service and does something with it.
func (windowsList) with(rights uint32, what string, do func(*mgr.Service) error) error {
	list, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return failed("OpenSCManager", err)
	}
	defer windows.CloseServiceHandle(list)
	name, _ := windows.UTF16PtrFromString(Name)
	service, err := windows.OpenService(list, name, rights)
	if err != nil {
		return failed("OpenService", err)
	}
	defer windows.CloseServiceHandle(service)
	return failed(what, do(&mgr.Service{Name: Name, Handle: service}))
}

// failed is an error of Windows' in the words of this package.
func failed(what string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST):
		return fs.ErrNotExist
	case errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE):
		return errLeaving
	}
	return i18n.Err("err_service_command", what, err)
}

func (l windowsList) find() (e entry, err error) {
	err = l.with(asks, "QueryServiceConfig", func(s *mgr.Service) error {
		is, err := s.Config()
		if err != nil {
			return err
		}
		e = entry{Command: is.BinaryPathName, User: is.ServiceStartName, After: is.Dependencies, starts: is.StartType}
		if e.Restart, err = restarts(s); err != nil {
			return err
		}
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, variablesKey, registry.QUERY_VALUE)
		if err != nil {
			return err
		}
		defer key.Close()
		if e.Set, _, err = key.GetStringsValue(variablesValue); errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	})
	return e, err
}

// The variables that a service gets are only in the registry. There is no function for them.
const (
	variablesKey   = `SYSTEM\CurrentControlSet\Services\` + Name
	variablesValue = "Environment"
)

// restarts says what Windows does when Fipni stops with an error.
func restarts(s *mgr.Service) (string, error) {
	actions, err := s.RecoveryActions()
	if err != nil {
		return "", err
	}
	errorsToo, err := s.RecoveryActionsOnNonCrashFailures()
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(actions, func(a mgr.RecoveryAction) bool { return a.Type == mgr.ServiceRestart }) {
		return never, nil
	}
	var each []string
	for _, a := range actions {
		text := a.Delay.String()
		if a.Type != mgr.ServiceRestart {
			text = never
		}
		each = append(each, text)
	}
	if !errorsToo {
		each = append(each, "crash")
	}
	return strings.Join(each, ","), nil
}

func (l windowsList) now() (m moment, err error) {
	err = l.with(asks, "QueryServiceStatus", func(s *mgr.Service) error {
		is, err := s.Query()
		m = moment{uint32(is.State), int(is.ProcessId), is.Win32ExitCode}
		return err
	})
	return m, err
}

func (l windowsList) add(e entry) error {
	list, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_CREATE_SERVICE)
	if err != nil {
		return failed("OpenSCManager", err)
	}
	defer windows.CloseServiceHandle(list)
	var words [4]*uint16
	for i, text := range []string{Name, "Fipni", e.Command, e.User} {
		if words[i], err = windows.UTF16PtrFromString(text); err != nil {
			return err
		}
	}
	made, err := windows.CreateService(list, words[0], words[1], windows.SERVICE_ALL_ACCESS, windows.SERVICE_WIN32_OWN_PROCESS,
		e.starts, windows.SERVICE_ERROR_NORMAL, words[2], nil, nil, nil, words[3], nil)
	if err != nil {
		return failed("CreateService", err)
	}
	defer windows.CloseServiceHandle(made)
	s := &mgr.Service{Name: Name, Handle: made}
	if err := complete(s, e); err != nil {
		// Half a service would count as one that a person changed.
		return errors.Join(failed("ChangeServiceConfig2", err), failed("DeleteService", s.Delete()))
	}
	return nil
}

// complete adds what a service cannot be made with.
func complete(s *mgr.Service, e entry) error {
	about, err := windows.UTF16PtrFromString("Memory, wiki and guide for AI agents. https://github.com/fipni-app/fipni")
	if err != nil {
		return err
	}
	if err := windows.ChangeServiceConfig2(s.Handle, windows.SERVICE_CONFIG_DESCRIPTION, (*byte)(unsafe.Pointer(&windows.SERVICE_DESCRIPTION{Description: about}))); err != nil {
		return err
	}
	delay, err := time.ParseDuration(e.Restart)
	if err != nil {
		return err
	}
	// Windows does the last action again for each further error, so one is enough.
	const forget = 24 * 60 * 60 // seconds without an error, after which it counts from the start
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: delay}}, forget); err != nil {
		return err
	}
	// Without this, only for a crash, and not for a Fipni that says why it cannot go on.
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, variablesKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringsValue(variablesValue, e.Set)
}

func (l windowsList) starts(when uint32) error {
	return l.with(windows.SERVICE_CHANGE_CONFIG, "ChangeServiceConfig", func(s *mgr.Service) error {
		const same = windows.SERVICE_NO_CHANGE
		return windows.ChangeServiceConfig(s.Handle, same, when, same, nil, nil, nil, nil, nil, nil, nil)
	})
}

func (l windowsList) start() error {
	return l.with(windows.SERVICE_START, "StartService", func(s *mgr.Service) error {
		// Windows may have started it again by itself in the meantime.
		if err := s.Start(); !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return err
		}
		return nil
	})
}

// rest is only for a task.
func (l windowsList) rest() error { return l.stop() }

func (l windowsList) stop() error {
	return l.with(windows.SERVICE_STOP, "ControlService", func(s *mgr.Service) error {
		// It may have ended by itself in the meantime.
		if _, err := s.Control(svc.Stop); !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return err
		}
		return nil
	})
}

func (l windowsList) remove() error {
	return l.with(windows.DELETE, "DeleteService", func(s *mgr.Service) error { return s.Delete() })
}

func (windowsList) since(pid int) time.Time { return startedAt(pid) }
