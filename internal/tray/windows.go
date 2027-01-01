//go:build windows

package tray

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/fipni-app/fipni/internal/i18n"
)

// words ends the names of messages that are said in this system's own way.
const words = "_windows"

// underlines is what a menu does not show: see plain.
const underlines = "&"

type pc struct {
	atLogin
	own, mine string
}

// tooMuch says whether this has the administrator's rights although the person has an ordinary
// window too. Windows links the two. An account that is always the administrator has no other,
// as where Windows never asks. Tests replace it.
var tooMuch = func() bool {
	token := windows.GetCurrentProcessToken()
	if !token.IsElevated() {
		return false
	}
	other, err := token.GetLinkedToken()
	if err != nil {
		return false
	}
	defer other.Close()
	return !other.IsElevated()
}

func thisDesktop(i18n.Printer) (desktop, error) {
	// It runs the person's own Fipni, which the person can change, and any program of theirs too.
	// Nothing of that is to get the administrator's rights without a question.
	if tooMuch() {
		return nil, i18n.Err("err_tray_administrator")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	// Asked of Windows, and not of the variables, which whatever started this could set.
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return nil, err
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return nil, err
	}
	folder := filepath.Join(local, "Programs", "Fipni")
	return pc{
		atLogin{runList{`Software\Microsoft\Windows\CurrentVersion`}, filepath.Join(folder, "fipni-tray.exe"), self},
		filepath.Join(programs, "Fipni", "fipni.exe"), filepath.Join(folder, "fipni.exe"),
	}, nil
}

func (p pc) programs() []program { return there(p.own, p.mine) }

// hidden runs a program without the black window that it would get.
func hidden(ctx context.Context, path string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, path, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	c.WaitDelay = time.Second
	return c
}

func (pc) ask(ctx context.Context, p program, args ...string) ([]byte, error) {
	return hidden(ctx, p.path, args...).Output()
}

func (pc) do(p program, args ...string) error {
	if p.own {
		return asAdministrator(p.path, strings.Join(args, " "))
	}
	return hidden(context.Background(), p.path, args...).Run()
}

// openDefault opens a URL in the user's default browser. Tests replace it.
var openDefault = openShell

func openShell(address string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	what, err := windows.UTF16PtrFromString(address)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, what, nil, nil, windows.SW_SHOWNORMAL)
}

func (pc) open(address string) error { return openDefault(address) }

// appBrowser locates Edge or Chrome so Fipni can open in a standalone app window
// (--app=URL) with no address bar or browser tabs. Tests replace it.
var appBrowser = findAppBrowser

func findAppBrowser() string {
	var bases []string
	for _, id := range []*windows.KNOWNFOLDERID{
		windows.FOLDERID_ProgramFilesX86,
		windows.FOLDERID_ProgramFiles,
		windows.FOLDERID_LocalAppData,
	} {
		if dir, err := windows.KnownFolderPath(id, 0); err == nil && dir != "" {
			bases = append(bases, dir)
		}
	}
	candidates := []string{
		filepath.Join("Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join("Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, base := range bases {
		for _, rel := range candidates {
			full := filepath.Join(base, rel)
			if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
				return full
			}
		}
	}
	return ""
}

func (p pc) openApp(address string) error {
	if browser := appBrowser(); browser != "" {
		c := exec.Command(browser, "--app="+address)
		if err := c.Start(); err == nil {
			go func() { _ = c.Wait() }()
			return nil
		}
	}
	return p.open(address)
}

// shellExecuteInfo is SHELLEXECUTEINFOW, as Windows describes it.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	window     windows.Handle
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instance   windows.Handle
	idList     uintptr
	class      *uint16
	classKey   windows.Handle
	hotKey     uint32
	icon       windows.Handle
	process    windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// asAdministrator runs a program with the rights of the administrator, after Windows has asked
// the person in its own window, and waits for its end.
func asAdministrator(path, args string) error {
	const (
		keepProcess = 0x40  // SEE_MASK_NOCLOSEPROCESS
		wait        = 0x100 // SEE_MASK_NOASYNC
		noWindow    = 0x400 // SEE_MASK_FLAG_NO_UI: no window for an error
	)
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	parameters, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil {
		defer windows.CoUninitialize()
	}
	info := shellExecuteInfo{mask: keepProcess | wait | noWindow, verb: verb, file: file, parameters: parameters, show: windows.SW_HIDE}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errDismissed
		}
		return err
	}
	if info.process == 0 {
		return errNobody
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	if code != 0 {
		return i18n.Err("err_tray_code", code)
	}
	return nil
}

// typed is what a person types to have a program do something, in PowerShell.
func typed(p program, _ bool, args string) string {
	return "& '" + quotes.Replace(p.path) + "' " + args
}

// quotes writes each sign twice that ends a text in quotes in PowerShell, which takes four curly
// ones for the straight one. A test compares it with internal/service.
var quotes = strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’", "‚", "‚‚", "‛", "‛‛")

// say tells the person why there is no icon. This program has no black window that would show it
// (scripts/release.sh), so it opens a small one, and waits until that is closed. It writes the
// words where something reads them: a file, another program, or a window that it does have.
func say(stderr io.Writer, text string) {
	if f, ok := stderr.(*os.File); ok && !isRead(windows.Handle(f.Fd())) {
		what, err := windows.UTF16PtrFromString(text)
		title, _ := windows.UTF16PtrFromString("Fipni")
		if err == nil {
			_, _ = windows.MessageBox(0, what, title, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
		}
		return
	}
	fmt.Fprintln(stderr, text)
}

func isRead(h windows.Handle) bool {
	switch kind, err := windows.GetFileType(h); {
	case err != nil:
		return false
	case kind == windows.FILE_TYPE_DISK || kind == windows.FILE_TYPE_PIPE:
		return true
	}
	var mode uint32
	return windows.GetConsoleMode(h, &mode) == nil
}

// shownIn are the languages that Windows shows its own words in, the first one first. Tests
// replace it.
var shownIn = func() ([]string, error) {
	return windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
}

// language is the one that Windows shows its own words in, unless a variable names one.
func language(getenv func(string) string) string {
	return i18n.Detect(func(name string) string {
		if value := getenv(name); value != "" || name != "LANG" {
			return value
		}
		names, err := shownIn()
		if err != nil || len(names) == 0 {
			return ""
		}
		return names[0]
	})
}

// runList is Windows' own list of what starts at the person's login. The Task Manager can turn
// an entry off, which it writes down next to it.
type runList struct{ key string }

const inList = "Fipni"

func (r runList) has(program string) (something, this bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, r.key+`\Run`, registry.QUERY_VALUE)
	if err != nil {
		return false, false
	}
	defer k.Close()
	line, _, err := k.GetStringValue(inList)
	if err != nil {
		return false, false
	}
	if off, err := registry.OpenKey(registry.CURRENT_USER, r.key+`\Explorer\StartupApproved\Run`, registry.QUERY_VALUE); err == nil {
		defer off.Close()
		// The first byte is odd when it is turned off.
		if is, _, err := off.GetBinaryValue(inList); err == nil && len(is) > 0 && is[0]&1 == 1 {
			return false, false
		}
	}
	return true, line == `"`+program+`"`
}

func (r runList) write(program string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, r.key+`\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue(inList, `"`+program+`"`); err != nil {
		return err
	}
	return forget(r.key + `\Explorer\StartupApproved\Run`)
}

func (r runList) remove() error {
	return errors.Join(forget(r.key+`\Run`), forget(r.key+`\Explorer\StartupApproved\Run`))
}

// forget takes our entry out of a list, if it is in there.
func forget(list string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, list, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(inList); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// ourName is held while the icon is there, so that there is one only for each login.
const ourName = `Local\Fipni-tray`

var findWindow = windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowW")

// taskbar says whether there is the part of the screen that shows the icons. Tests replace it.
var taskbar = func() bool {
	name, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	is, _, _ := findWindow.Call(uintptr(unsafe.Pointer(name)), 0)
	return is != 0
}

// At the login, this may start before the taskbar.
var placeWait = 2 * time.Minute

// begin makes sure that there is one icon only, and a place to show it in.
func begin(ctx context.Context, _ i18n.Printer) (context.Context, context.CancelFunc, error) {
	name, _ := windows.UTF16PtrFromString(ourName)
	held, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(held)
		return nil, nil, errAlready
	}
	if err != nil {
		return nil, nil, err
	}
	for end := time.Now().Add(placeWait); !taskbar(); time.Sleep(250 * time.Millisecond) {
		if ctx.Err() != nil || time.Now().After(end) {
			windows.CloseHandle(held)
			return nil, nil, errNoDesktop
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	// Once: by then the number may be that of something else of this program.
	return ctx, sync.OnceFunc(func() { cancel(); windows.CloseHandle(held) }), nil
}
