package service

import (
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/fipni-app/fipni/internal/whocan"
)

// On Windows a file has no permissions for its owner, a group and everyone. It has a list,
// with a line for each user who may do something with it, and what. This is how Fipni
// writes such a list. Package whocan judges them. It is built on every system, so that its tests
// run there too; only windows.go and access_windows.go use it.

const (
	windowsItself  = whocan.Windows
	administrators = whocan.Administrators
	whoeverOwnsIt  = whocan.WhoeverOwnsIt
	everyone       = whocan.Everyone
)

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
