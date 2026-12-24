package whocan

import "testing"

// Who can change a file, judged by lists as Windows has them.
func TestLets(t *testing.T) {
	const (
		full, modify, read = 0x1f01ff, 0x1301bf, 0x1200a9
		person, users      = "S-1-5-21-1-2-3-1001", "S-1-5-32-545"
	)
	const fipni = "S-1-5-80-1"
	ours := []Line{{Windows, full, false}, {Administrators, full, false}, {WhoeverOwnsIt, 0x20000, false}}
	and := func(lines ...Line) List {
		return List{Owner: Administrators, Lines: append(ours[:len(ours):len(ours)], lines...)}
	}
	for _, c := range []struct {
		what                    string
		a                       List
		change, replace, anyone bool // whether somebody else may: change it, replace it, do anything
	}{
		{"only the Administrators", and(), false, false, false},
		{"Fipni's own folder", and(Line{fipni, modify, false}), false, false, false},
		{"Everyone may look", and(Line{Everyone, read, false}), false, false, true},
		{"a person may write", and(Line{person, modify, false}), true, true, true},
		{"users may add files", and(Line{users, 0x2, false}), true, false, true},
		{"users may add folders", and(Line{users, 0x4, false}), true, false, true},
		{"users may change its marks", and(Line{users, 0x100, false}), true, false, true},
		{"users may note things about it", and(Line{users, 0x10, false}), true, false, true},
		{"users may delete what is in it", and(Line{users, 0x40, false}), true, true, true},
		{"users may delete it", and(Line{users, 0x10000, false}), true, true, true},
		{"users may change the list", and(Line{users, 0x40000, false}), true, true, true},
		{"users may take it over", and(Line{users, 0x80000, false}), true, true, true},
		{"users may do everything", and(Line{users, 0x10000000, false}), true, true, true},
		{"users may do all kinds of writing", and(Line{users, 0x40000000, false}), true, true, true},
		{"users may write what is in it", and(Line{users, modify, true}), true, true, true},
		{"whoever makes something in it owns that", and(Line{WhoeverMakesIt, full, true}), false, false, false},
		{"Windows' own files", List{Owner: InstallsParts, Lines: []Line{{InstallsParts, full, false}, {users, read, false}}}, false, false, true},
		{"somebody else's", List{Owner: person, Lines: ours}, true, true, true},
		{"nobody's", List{Lines: ours}, true, true, true},
		{"without a list", List{Owner: Administrators, None: true}, true, true, true},
		{"with an empty list", List{Owner: Administrators}, false, false, false},
	} {
		if a, b, d := c.a.Lets(MayChange, fipni), c.a.Lets(MayReplace, fipni), c.a.Lets(MayAnything, fipni); a != c.change || b != c.replace || d != c.anyone {
			t.Errorf("%s: change %v, replace %v, anything %v", c.what, a, b, d)
		}
	}
	if and(Line{fipni, modify, false}).Lets(MayChange) != true {
		t.Error("Fipni's own user may change the program, and nobody is told")
	}
	// The top of a drive: users make folders there, and may do more only in those.
	top := List{Owner: InstallsParts, Lines: append(ours, Line{users, read, false}, Line{users, 0x4, false}, Line{users, modify, true})}
	if top.Itself().Lets(MayReplace) || !top.Lets(MayReplace) || len(top.Lines) != len(ours)+3 {
		t.Error("what counts only below a folder was not told apart")
	}
}

// In Fipni's folder it does not matter who made a file, when its list says so.
func TestHeld(t *testing.T) {
	line := func(may uint32, below bool) List {
		return List{Owner: "S-1-5-21-1-2-3-1001", Lines: []Line{{Administrators, 0x1f01ff, false}, {WhoeverOwnsIt, may, below}}}
	}
	and := func(a List, line Line) List {
		a.Lines = append(a.Lines, line)
		return a
	}
	for what, c := range map[string]struct {
		a    List
		want bool
	}{
		"the owner may look at the list":   {line(0x20000, false), false},
		"the owner may change the list":    {line(0x60000, false), true},
		"the owner may wait for the file":  {line(0x120000, false), false},
		"the owner may read the file":      {line(0x20001, false), true},
		"the owner may do anything":        {line(0x10000000, false), true},
		"a second line allows more":        {and(line(0x20000, false), Line{WhoeverOwnsIt, 0x1f01ff, false}), true},
		"a line before it allows more":     {and(line(0x1f01ff, false), Line{WhoeverOwnsIt, 0x20000, false}), true},
		"a second one, for what is below":  {and(line(0x20000, false), Line{WhoeverOwnsIt, 0x1f01ff, true}), false},
		"the line is for what is below it": {line(0x20000, true), true},
		"no line is about the owner":       {List{Owner: "S-1-5-21-1-2-3-1001"}, true},
	} {
		if got := c.a.Held().Lets(MayAnything); got != c.want {
			t.Errorf("%s: others may do something: %v", what, got)
		}
		if !c.a.Lets(MayAnything) {
			t.Errorf("%s: Fipni's folder itself may be somebody else's", what)
		}
	}
}
