package service

import "testing"

// Windows makes the number of a service's user from the name of the service. The first is
// known to everybody: it owns Windows' own files.
func TestServiceUser(t *testing.T) {
	for name, want := range map[string]string{
		"TrustedInstaller": installsParts,
		"trustedinstaller": installsParts,
		"fipni":            "S-1-5-80-668240058-175548961-4087268691-240791387-2092246897",
	} {
		if got := serviceUser(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// Who can change a file, judged by lists as Windows has them.
func TestAccess(t *testing.T) {
	const (
		full, modify, read = 0x1f01ff, 0x1301bf, 0x1200a9
		person, users      = "S-1-5-21-1-2-3-1001", "S-1-5-32-545"
	)
	fipni := serviceUser(Name)
	ours := []allowed{{windowsItself, full, false}, {administrators, full, false}, {whoeverOwnsIt, 0x20000, false}}
	and := func(lines ...allowed) access {
		return access{owner: administrators, lines: append(ours[:len(ours):len(ours)], lines...)}
	}
	for _, c := range []struct {
		what                    string
		a                       access
		change, replace, anyone bool // whether somebody else may: change it, replace it, do anything
	}{
		{"only the administrators", and(), false, false, false},
		{"Fipni's own folder", and(allowed{fipni, modify, false}), false, false, false},
		{"everyone may look", and(allowed{everyone, read, false}), false, false, true},
		{"a person may write", and(allowed{person, modify, false}), true, true, true},
		{"users may add files", and(allowed{users, 0x2, false}), true, false, true},
		{"users may add folders", and(allowed{users, 0x4, false}), true, false, true},
		{"users may change its marks", and(allowed{users, 0x100, false}), true, false, true},
		{"users may note things about it", and(allowed{users, 0x10, false}), true, false, true},
		{"users may delete what is in it", and(allowed{users, 0x40, false}), true, true, true},
		{"users may delete it", and(allowed{users, 0x10000, false}), true, true, true},
		{"users may change the list", and(allowed{users, 0x40000, false}), true, true, true},
		{"users may take it over", and(allowed{users, 0x80000, false}), true, true, true},
		{"users may do everything", and(allowed{users, 0x10000000, false}), true, true, true},
		{"users may do all kinds of writing", and(allowed{users, 0x40000000, false}), true, true, true},
		{"users may write what is in it", and(allowed{users, modify, true}), true, true, true},
		{"whoever makes something in it owns that", and(allowed{whoeverMakesIt, full, true}), false, false, false},
		{"Windows' own files", access{owner: installsParts, lines: []allowed{{installsParts, full, false}, {users, read, false}}}, false, false, true},
		{"somebody else's", access{owner: person, lines: ours}, true, true, true},
		{"nobody's", access{lines: ours}, true, true, true},
		{"without a list", access{owner: administrators, none: true}, true, true, true},
		{"with an empty list", access{owner: administrators}, false, false, false},
	} {
		if a, b, d := c.a.lets(mayChange, fipni), c.a.lets(mayReplace, fipni), c.a.lets(mayAnything, fipni); a != c.change || b != c.replace || d != c.anyone {
			t.Errorf("%s: change %v, replace %v, anything %v", c.what, a, b, d)
		}
	}
	if and(allowed{fipni, modify, false}).lets(mayChange) != true {
		t.Error("Fipni's own user may change the program, and nobody is told")
	}
	// The top of a drive: users make folders there, and may do more only in those.
	top := access{owner: installsParts, lines: append(ours, allowed{users, read, false}, allowed{users, 0x4, false}, allowed{users, modify, true})}
	if top.itself().lets(mayReplace) || !top.lets(mayReplace) || len(top.lines) != len(ours)+3 {
		t.Error("what counts only below a folder was not told apart")
	}
}

// In Fipni's folder it does not matter who made a file, when its list says so.
func TestAccessOfTheOwner(t *testing.T) {
	line := func(may uint32, below bool) access {
		return access{owner: "S-1-5-21-1-2-3-1001", lines: []allowed{{administrators, 0x1f01ff, false}, {whoeverOwnsIt, may, below}}}
	}
	and := func(a access, line allowed) access {
		a.lines = append(a.lines, line)
		return a
	}
	for what, c := range map[string]struct {
		a    access
		want bool
	}{
		"the owner may look at the list":   {line(0x20000, false), false},
		"the owner may change the list":    {line(0x60000, false), true},
		"the owner may wait for the file":  {line(0x120000, false), false},
		"the owner may read the file":      {line(0x20001, false), true},
		"the owner may do anything":        {line(0x10000000, false), true},
		"a second line allows more":        {and(line(0x20000, false), allowed{whoeverOwnsIt, 0x1f01ff, false}), true},
		"a line before it allows more":     {and(line(0x1f01ff, false), allowed{whoeverOwnsIt, 0x20000, false}), true},
		"a second one, for what is below":  {and(line(0x20000, false), allowed{whoeverOwnsIt, 0x1f01ff, true}), false},
		"the line is for what is below it": {line(0x20000, true), true},
		"no line is about the owner":       {access{owner: "S-1-5-21-1-2-3-1001"}, true},
	} {
		if got := c.a.held().lets(mayAnything); got != c.want {
			t.Errorf("%s: others may do something: %v", what, got)
		}
		if !c.a.lets(mayAnything) {
			t.Errorf("%s: Fipni's folder itself may be somebody else's", what)
		}
	}
}

// The two folders, in Windows' own way of writing such a list.
func TestFolderLists(t *testing.T) {
	const both = "O:S-1-5-32-544D:P(A;OICI;FA;;;S-1-5-18)(A;OICI;FA;;;S-1-5-32-544)(A;OICI;RC;;;S-1-3-4)"
	if got, want := onlyThese(mayRead(everyone)), both+"(A;OICI;0x1200a9;;;S-1-1-0)"; got != want {
		t.Errorf("the program's folder:\n%s\nwant\n%s", got, want)
	}
	// Fipni may do more in its folder than with the folder itself, which it cannot delete.
	if got, want := onlyThese(mayWrite("S-1-5-80-1")), both+"(A;;0x1201bf;;;S-1-5-80-1)(A;OICIIO;0x1301bf;;;S-1-5-80-1)"; got != want {
		t.Errorf("Fipni's folder:\n%s\nwant\n%s", got, want)
	}
}
