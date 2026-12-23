package service

import "slices"

// On Windows a file has no permissions for its owner, a group and everyone. It has a list,
// with a line for each user who may do something with it, and what. This is how Fipni
// judges such a list. It is built on every system, so that its tests run there too; only
// access_windows.go uses it.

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
	whoeverOwnsIt  = "S-1-3-4"                                                        // OWNER RIGHTS: whoever owns the file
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
