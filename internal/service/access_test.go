package service

import "testing"

// Who can change a file, judged by lists as Windows has them.
func TestAccess(t *testing.T) {
	const (
		full, modify, read = 0x1f01ff, 0x1301bf, 0x1200a9
		person, users      = "S-1-5-21-1-2-3-1001", "S-1-5-32-545"
	)
	const fipni = "S-1-5-80-1-2-3-4-5"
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
