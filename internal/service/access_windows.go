package service

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

// accessOf reads who may do what with a file or a folder.
func accessOf(path string) (access, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return access{}, &fs.PathError{Op: "GetNamedSecurityInfo", Path: path, Err: err}
	}
	return accessIn(sd, path)
}

// openItself opens a file or a folder, and never what a link in its place leads to: the link
// is opened then. What is found out about an open one is still about the same one when it is
// changed. A name can lead somewhere else by then.
func openItself(path string, rights uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	const others = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE // nobody is kept out
	at, err := windows.CreateFile(name, rights, others, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, &fs.PathError{Op: "CreateFile", Path: path, Err: err}
	}
	return at, nil
}

// folderAccess reads who may do what with a folder, or fs.ErrNotExist. A link is no folder,
// wherever it leads.
func folderAccess(path string) (a access, folder bool, err error) {
	at, err := openItself(path, windows.READ_CONTROL)
	if err != nil {
		return access{}, false, err
	}
	defer windows.CloseHandle(at)
	return openAccess(at, path)
}

// openAccess is the same for one that is open. path is only for the errors.
func openAccess(at windows.Handle, path string) (a access, folder bool, err error) {
	var is windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(at, &is); err != nil {
		return access{}, false, &fs.PathError{Op: "GetFileInformationByHandle", Path: path, Err: err}
	}
	if is.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
		return access{}, false, nil
	}
	sd, err := windows.GetSecurityInfo(at, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return access{}, false, &fs.PathError{Op: "GetSecurityInfo", Path: path, Err: err}
	}
	a, err = accessIn(sd, path)
	return a, true, err
}

// accessIn takes that out of what Windows says.
func accessIn(sd *windows.SECURITY_DESCRIPTOR, path string) (access, error) {
	var a access
	if owner, _, err := sd.Owner(); err == nil && owner != nil {
		a.owner = owner.String()
	}
	list, _, err := sd.DACL()
	if err != nil || list == nil {
		a.none = true
		return a, nil
	}
	for i := range uint32(list.AceCount) {
		var line *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(list, i, &line); err != nil {
			return access{}, &fs.PathError{Op: "GetAce", Path: path, Err: err}
		}
		// Another list may only take away, so it is not looked at: this one is judged as if
		// nothing were.
		const allows, allowsIf, denies, deniesIf = 0, 9, 1, 10
		switch line.Header.AceType {
		case allows, allowsIf:
			who := (*windows.SID)(unsafe.Pointer(&line.SidStart))
			a.lines = append(a.lines, allowed{who.String(), uint32(line.Mask), line.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0})
		case denies, deniesIf:
		default: // a kind that files do not have
			a.lines = append(a.lines, allowed{"?", mayAnything, false})
		}
	}
	return a, nil
}

// onlyFor is the list of something of one person's: they, the administrators and Windows itself
// have these rights to it, and nobody else has any, whatever the folder's list says.
func onlyFor(user *windows.SID, rights string) string {
	list := "O:" + user.String() + "D:P"
	for _, who := range []string{windowsItself, administrators, user.String()} {
		list += "(A;;" + rights + ";;;" + who + ")"
	}
	return list
}

// NewPrivate makes a new file that only the person who runs this program can open, next to the
// administrators and Windows itself. It has its list from the first moment. Go's 0o600 does
// nothing of the kind on Windows: the file would get the folder's list, and outside a person's
// own folders that mostly lets every user read.
//
// When something has the name already, a file, a folder or a link, the error is fs.ErrExist, as
// on the other systems.
func NewPrivate(path string) (*os.File, error) {
	user, err := me()
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString(onlyFor(user, "FA"))
	if err != nil {
		return nil, &fs.PathError{Op: "SecurityDescriptorFromString", Path: path, Err: err}
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	with := windows.SecurityAttributes{SecurityDescriptor: sd}
	with.Length = uint32(unsafe.Sizeof(with))
	// As Go opens a new file: others may open it at the same time, and a link in its place
	// counts as something that is there.
	at, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, &with,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: whyNotNew(name, err)}
	}
	return os.NewFile(uintptr(at), path), nil
}

// whyNotNew is the reason that a new file could not be made. Of a folder with that name, Windows
// says only "Access is denied", as if a right were missing. (os.OpenFile looks for that too, but
// it cannot give a file its list.) The look comes after the refusal and decides nothing but the
// words: no file was made, whatever has the name by now.
func whyNotNew(name *uint16, err error) error {
	if err != windows.ERROR_ACCESS_DENIED {
		return err
	}
	if is, lookErr := windows.GetFileAttributes(name); lookErr == nil && is&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return windows.ERROR_FILE_EXISTS
	}
	return err
}

// Private says whether that is so for a file that is there. On a drive that keeps no lists, as
// most USB sticks, it never is.
func Private(path string) (bool, error) {
	user, err := me()
	if err != nil {
		return false, err
	}
	a, err := accessOf(path)
	return err == nil && !a.lets(mayAnything, user.String()), err
}

// Changeable gives the first file or folder that lets somebody other than the
// administrators put another program in the place of this one, or "" when there is none.
// The user running Fipni counts as somebody else.
func Changeable(program string) (string, error) {
	program, err := filepath.Abs(program)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(program)
	if err != nil {
		return "", err
	}
	for _, path := range slices.Compact([]string{program, real}) {
		may := uint32(mayChange) // the file, and its folder: a program also loads what lies next to it
		for i := 0; ; i++ {
			a, err := accessOf(path)
			if err != nil {
				return "", err
			}
			if i > 1 {
				may = mayReplace
			}
			if a.itself().lets(may) {
				return path, nil
			}
			up := filepath.Dir(path)
			if up == path {
				break
			}
			path = up
		}
	}
	return "", nil
}
