// Package whocan says who else could change a program: put another one in its place, or change
// a folder on the way to it. Fipni warns of that when it starts, "fipni run" and an install refuse
// such a program, and the icon does before it has one run as the administrator.
//
// It is a package of its own, and knows nothing of the rest of Fipni, as the icon has nothing else
// of it in its program.
package whocan

import "slices"

// On Windows a file has no permissions for its owner, a group and everyone. It has a list,
// with a line for each user who may do something with it, and what. This is how such a list is
// judged. It is built on every system, so that its tests run there too; only Windows uses it.

// List is who may do what with a file or a folder.
type List struct {
	Owner string
	None  bool // there is no list, which means that everybody may do everything
	Lines []Line
}

// Line is one line of the list: what somebody may do.
type Line struct {
	Who   string
	May   uint32
	Below bool // it counts only for what is in this folder
}

// Users go by a number in such a list, as their names are translated.
const (
	Windows        = "S-1-5-18" // called SYSTEM
	Administrators = "S-1-5-32-544"
	InstallsParts  = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464" // TrustedInstaller, whose files Windows' own are
	WhoeverMakesIt = "S-1-3-0"                                                        // CREATOR OWNER: whoever makes something in a folder
	WhoeverOwnsIt  = "S-1-3-4"                                                        // OWNER RIGHTS, see internal/service, onlyThese
	Everyone       = "S-1-1-0"
)

// What a line can allow, as numbers of Windows'.
const (
	MayAnything = 0xffffffff
	// Write to a file or put something in a folder, add to it, change what is noted about
	// it, delete what is in it, delete it or give it another name, change this list, take
	// it over, and the two that stand for all kinds of writing and for everything.
	MayChange = 0x2 | 0x4 | 0x10 | 0x100 | MayReplace
	// Of these, the ones by which somebody can put another folder in the place of one on
	// the way to a program. Everybody may put a new folder into C:\, and that is no harm.
	MayReplace = 0x40 | 0x10000 | 0x40000 | 0x80000 | 0x10000000 | 0x40000000
)

// Lets says whether somebody else than Windows, the administrators and those named here
// may do any of this with the file or folder, or with what is made in it.
func (a List) Lets(may uint32, known ...string) bool {
	if a.None {
		return true
	}
	known = append(known, Windows, Administrators, InstallsParts, WhoeverMakesIt, WhoeverOwnsIt)
	return slices.ContainsFunc(a.Lines, func(line Line) bool {
		return line.May&may != 0 && !slices.Contains(known, line.Who)
	}) || !slices.Contains(known, a.Owner) // who may always change the list
}

// Itself is the list without the lines that count only for what is in the folder.
func (a List) Itself() List {
	a.Lines = slices.DeleteFunc(slices.Clone(a.Lines), func(line Line) bool { return line.Below })
	return a
}

// Held is the list for something in a folder of Fipni's, whoever made it: a line for the
// owner holds the owner to it. It does not count for the folder itself, as somebody who made
// that may have opened it before there was a list.
//
// The owner may do what all such lines allow together. So none of them may allow more than the
// one that Fipni writes (internal/service, onlyThese), which is to read who may do what. Some of
// Windows' programs add to every line that one may wait for the file, and that is no harm.
func (a List) Held() List {
	const little = 0x20000 | 0x100000 // READ_CONTROL, which is "RC" there, and SYNCHRONIZE
	holds := false
	for _, line := range a.Lines {
		if line.Who != WhoeverOwnsIt || line.Below {
			continue
		}
		if line.May&^little != 0 {
			return a
		}
		holds = true
	}
	if holds {
		a.Owner = Administrators
	}
	return a
}
