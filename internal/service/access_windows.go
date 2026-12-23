package service

import (
	"io/fs"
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
