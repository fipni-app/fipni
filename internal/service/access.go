package service

import (
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

// On Windows a file has no permissions for its owner, a group and everyone. It has a list,
// with a line for each user who may do something with it, and what. This is how Fipni
// judges such a list. It is built on every system, so that its tests run there too; only
// windows.go and access_windows.go use it.

// access is who may do what with a file or a folder.
type access struct {
	owner string
	none  bool // there is no list, which means that everybody may do everything
	lines []allowed
}

// allowed is one line of the list: what somebody may do.
type allowed struct {
	who   string
	may   uint32
	below bool // it counts only for what is in this folder
}

// Users go by a number in such a list, as their names are translated.
const (
	windowsItself  = "S-1-5-18" // called SYSTEM
	administrators = "S-1-5-32-544"
	installsParts  = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464" // TrustedInstaller, whose files Windows' own are
	whoeverMakesIt = "S-1-3-0"                                                        // CREATOR OWNER: whoever makes something in a folder
	whoeverOwnsIt  = "S-1-3-4"                                                        // OWNER RIGHTS, see onlyThese
	everyone       = "S-1-1-0"
)

// What a line can allow, as numbers of Windows'.
const (
	mayAnything = 0xffffffff
	// Write to a file or put something in a folder, add to it, change what is noted about
	// it, delete what is in it, delete it or give it another name, change this list, take
	// it over, and the two that stand for all kinds of writing and for everything.
	mayChange = 0x2 | 0x4 | 0x10 | 0x100 | mayReplace
	// Of these, the ones by which somebody can put another folder in the place of one on
	// the way to a program. Everybody may put a new folder into C:\, and that is no harm.
	mayReplace = 0x40 | 0x10000 | 0x40000 | 0x80000 | 0x10000000 | 0x40000000
)

// lets says whether somebody else than Windows, the administrators and those named here
// may do any of this with the file or folder, or with what is made in it.
func (a access) lets(may uint32, known ...string) bool {
	if a.none {
		return true
	}
	known = append(known, windowsItself, administrators, installsParts, whoeverMakesIt, whoeverOwnsIt)
	return slices.ContainsFunc(a.lines, func(line allowed) bool {
		return line.may&may != 0 && !slices.Contains(known, line.who)
	}) || !slices.Contains(known, a.owner) // who may always change the list
}

// itself is the list without the lines that count only for what is in the folder.
func (a access) itself() access {
	a.lines = slices.DeleteFunc(slices.Clone(a.lines), func(line allowed) bool { return line.below })
	return a
}

// held is the list for something in a folder of Fipni's, whoever made it: a line for the
// owner holds the owner to it. It does not count for the folder itself, as somebody who made
// that may have opened it before there was a list.
//
// The owner may do what all such lines allow together. So none of them may allow more than
// the one in onlyThese, which is to read who may do what. Some of Windows' programs add to
// every line that one may wait for the file, and that is no harm.
func (a access) held() access {
	const little = 0x20000 | 0x100000 // READ_CONTROL, which is "RC" in onlyThese, and SYNCHRONIZE
	holds := false
	for _, line := range a.lines {
		if line.who != whoeverOwnsIt || line.below {
			continue
		}
		if line.may&^little != 0 {
			return a
		}
		holds = true
	}
	if holds {
		a.owner = administrators
	}
	return a
}

// onlyThese is a folder's list in the way Windows writes it: Windows and the
// administrators may do everything, the others what is said here, and nobody else
// anything, now or for what comes into the folder later. The folder is the administrators'.
//
// The line about the owner takes away what every owner may do otherwise, change the list.
// Agents often run as the person who installs Fipni, and what the administrator makes
// could be that person's.
func onlyThese(others ...string) string {
	return "O:" + administrators + "D:P(A;OICI;FA;;;" + windowsItself + ")(A;OICI;FA;;;" + administrators + ")(A;OICI;RC;;;" + whoeverOwnsIt + ")" + strings.Join(others, "")
}

// mayRead is such a line: to look into everything, and to start what is a program.
func mayRead(who string) string { return "(A;OICI;0x1200a9;;;" + who + ")" }

// mayWrite is one for a folder that somebody may do anything in, except change a list. The
// folder itself they cannot delete or give another name, and so not put a link to another
// folder in its place, where the administrator would go on working.
func mayWrite(who string) string {
	return "(A;;0x1201bf;;;" + who + ")(A;OICIIO;0x1301bf;;;" + who + ")"
}

// serviceUser is the number of the user that Windows has for a service of this name. It
// follows from the name alone, on every computer, so Fipni's folder can be closed to all
// others before the service is there.
func serviceUser(name string) string {
	var text []byte
	for _, unit := range utf16.Encode([]rune(strings.ToUpper(name))) {
		text = binary.LittleEndian.AppendUint16(text, unit)
	}
	sum, number := sha1.Sum(text), "S-1-5-80" // not a secret: this is how Windows does it
	for part := range slices.Chunk(sum[:], 4) {
		number += fmt.Sprintf("-%d", binary.LittleEndian.Uint32(part))
	}
	return number
}
