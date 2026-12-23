//go:build unix

package cli

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The warning at the start is about anyone but the administrator, whoever runs
// Fipni: a program that belongs to another ordinary user is one that user can
// change. So is one reached through a folder like that, however far up.
func TestChangeable(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	named := func(what, program, want string) {
		t.Helper()
		if _, path, err := wayIn(program, 0); err != nil || path != want {
			t.Errorf("%s: %q, %v, want %q", what, path, err, want)
		}
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	named("the system's own program", sh, "")

	// The folder is made changeable by all, so that this also holds for tests
	// that run as the administrator.
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"my-sh": sh, "system": filepath.Dir(sh)} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	named("a link to it in a folder of mine", filepath.Join(dir, "my-sh"), dir)
	named("the same, reached through a folder that is a link", filepath.Join(dir, "system", filepath.Base(sh)), dir)

	if os.Geteuid() == 0 {
		t.Skip("running as the administrator")
	}
	file := filepath.Join(dir, "fipni")
	if err := os.WriteFile(file, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	named("a program that is mine, which only I may write to", file, file)
	// This test is itself such a program.
	me, err := os.Executable()
	if err == nil {
		me, err = filepath.EvalSymlinks(me)
	}
	if err != nil {
		t.Fatal(err)
	}
	if path, err := programChangeable(); err != nil || path != me {
		t.Errorf("the program running now: %q, %v, want %q", path, err, me)
	}
}

// How fipni run judges the file it is asked to start, and each folder above
// it: the owner has to be the administrator or the user running fipni, and
// neither its group nor everyone may write to it.
func TestOthersCanChange(t *testing.T) {
	const me, someone = 1000, 1001
	for _, c := range []struct {
		what  string
		owner int
		mode  fs.FileMode
		want  bool
	}{
		{"the administrator's, as programs usually are", 0, 0o755, false},
		{"the administrator's, read-only", 0, 0o555, false},
		{"mine", me, 0o755, false},
		{"mine, private", me, 0o700, false},
		{"someone else's", someone, 0o755, true},
		{"someone else's, private", someone, 0o700, true},
		{"the administrator's, written by its group", 0, 0o775, true},
		{"the administrator's, written by everyone", 0, 0o757, true},
		{"mine, written by everyone", me, 0o777, true},
		{"a folder like /tmp", 0, fs.ModeDir | fs.ModeSticky | 0o777, true},
		{"a folder of the administrator's", 0, fs.ModeDir | 0o755, false},
	} {
		if got := othersCanChange(c.owner, me, c.mode); got != c.want {
			t.Errorf("%s (owner %d, %v): %v, want %v", c.what, c.owner, c.mode, got, c.want)
		}
	}
}

// startable gives the real file that will run, and refuses one that others
// could replace, naming what they could change. A link is a way to replace a
// program too, so the folder a link is in counts like the folder the file is
// in.
func TestStartable(t *testing.T) {
	sh, err := startable("sh")
	if err != nil {
		t.Fatalf("the system's sh: %v", err)
	}
	if real, err := filepath.EvalSymlinks(sh); err != nil || real != sh || !filepath.IsAbs(sh) {
		t.Errorf("not the real file: %q (%q, %v)", sh, real, err)
	}
	if _, err := startable("no-such-program-here"); err == nil {
		t.Error("a program that is not there")
	}

	// Two folders side by side: everyone may write to open, and only this
	// user to closed. They get their permissions here, whatever the system
	// gives a new folder.
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(tmp, "base")
	open, closed := filepath.Join(base, "open"), filepath.Join(base, "closed")
	below := filepath.Join(open, "kept", "bin")
	for _, dir := range []string{base, open, closed, below} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	script := func(path string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	link := func(target, path string) string {
		t.Helper()
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// refusedFor checks that a program is refused, and that the refusal
	// names this file or folder as the one that can be changed.
	refusedFor := func(named, what, program string) {
		t.Helper()
		_, err := startable(program)
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(named)+" can be changed by someone other than the administrator") {
			t.Errorf("%s: %v", what, err)
		}
	}
	refusedForOpen := func(what, program string) {
		t.Helper()
		refusedFor(open, what, program)
	}

	// A program that everyone may write to could be changed where it is,
	// whatever folder it is in.
	loose := script(filepath.Join(closed, "loose.sh"))
	if err := os.Chmod(loose, 0o777); err != nil {
		t.Fatal(err)
	}
	refusedFor(loose, "a program everyone may write to", loose)
	// A program in the open folder could be replaced.
	refusedForOpen("a program in a folder everyone may write to", script(filepath.Join(open, "deploy.sh")))
	// So could one further down: every folder above the program counts.
	refusedForOpen("a program two folders below one everyone may write to", script(filepath.Join(below, "deploy.sh")))

	// A link in the open folder could be pointed at another program. It is
	// refused although the file it leads to today, the system's sh, is one
	// that nobody could swap.
	refusedForOpen("a link in a folder everyone may write to", link(sh, filepath.Join(open, "my-sh")))
	// That holds for every link on the way: the first, and any after it.
	link(sh, filepath.Join(closed, "last"))
	refusedForOpen("the first of two links", link("../closed/last", filepath.Join(open, "first")))
	link(sh, filepath.Join(open, "last"))
	refusedForOpen("the second of two links", link("../open/last", filepath.Join(closed, "first")))
	// And for a link that stands for a folder.
	link("../closed", filepath.Join(open, "tools"))
	refusedForOpen("a folder reached through a link", filepath.Join(open, "tools", "last"))

	// What is named in a refusal is in quotes, with nothing in it printed as
	// it is: the name of a folder, or what a link says, can be any text.
	odd := filepath.Join(base, "odd\x1b[2Jname")
	if err := os.Mkdir(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(odd, 0o777); err != nil {
		t.Fatal(err)
	}
	script(filepath.Join(odd, "deploy.sh"))
	_, err = startable(link("../odd\x1b[2Jname/deploy.sh", filepath.Join(closed, "odd-link")))
	if err == nil || strings.Contains(err.Error(), "\x1b") || !strings.Contains(err.Error(), strconv.Quote(odd)+" can be changed") {
		t.Errorf("a folder with a screen code in its name: %q", err)
	}

	// A program named from the folder you are in is judged the same way.
	t.Chdir(open)
	refusedForOpen("a program named from the folder you are in", "./deploy.sh")
}

// The way to a program is followed as the system follows it, link by link,
// and every folder a name was looked up in is given back: the folder a link
// is in as much as the folders above the file.
func TestFollowedGivesEveryFolderOnTheWay(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	in := func(parts ...string) string { return filepath.Join(append([]string{base}, parts...)...) }
	for _, dir := range []string{in("bin"), in("mid"), in("side", "deeper"), in("real", "dir")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tool := in("real", "dir", "tool")
	if err := os.WriteFile(tool, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, target := range map[string]string{
		in("bin", "tool"): "../mid/tool",                                // a path from where the link is
		in("mid", "tool"): base + "/side/deeper/../../real/./dir//tool", // a path from the top, with steps back
		in("alias"):       "real",                                       // a link that stands for a folder
		in("round"):       "round",                                      // a link to itself
		in("one"):         "two",                                        // two links to each other
		in("two"):         "one",
		in("nowhere"):     "not\x1b[2Jthere/tool", // a link to nothing, with a screen code in it
	} {
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	// above lists the folders above a path, from the top down: what a path
	// with no link in it goes through.
	above := func(path string) []string {
		var out []string
		for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
			out = append([]string{dir}, out...)
			if dir == filepath.Dir(dir) {
				return out
			}
		}
	}
	check := func(what, path string, want []string) {
		t.Helper()
		file, folders, err := followed(path)
		if err != nil || file != tool {
			t.Fatalf("%s: got to %q, %v", what, file, err)
		}
		if real, err := filepath.EvalSymlinks(path); err != nil || real != file {
			t.Errorf("%s: not where the system gets to: %q (%q, %v)", what, file, real, err)
		}
		if !slices.Equal(folders, want) {
			t.Errorf("%s: went through\n%q\nwant\n%q", what, folders, want)
		}
	}

	check("a path with no link in it", tool, above(tool))
	// Two links, one after the other. On the way are the folders above the
	// first link, then those its target goes through to the second link, then
	// those the second link's target goes through, from the top again.
	want := append(above(in("bin", "tool")), base, in("mid"))
	want = append(want, above(in("side", "deeper"))...)
	want = append(want, base, in("real"), in("real", "dir"))
	check("two links", in("bin", "tool"), want)
	check("a link that stands for a folder", in("alias", "dir", "tool"),
		append(above(in("alias")), base, in("real"), in("real", "dir")))
	check("steps back and forth in what was typed", base+"/bin/../real/./dir//tool",
		append(above(in("bin")), base, in("real"), in("real", "dir")))

	// Links in a circle end in a failure, not in a wait.
	for _, circle := range []string{in("round"), in("one")} {
		if file, _, err := followed(circle); err == nil {
			t.Errorf("%s leads to %q", circle, file)
		}
	}
	// What a link says is not printed as it is.
	_, _, err = followed(in("nowhere"))
	if err == nil || strings.Contains(err.Error(), "\x1b") || !strings.Contains(err.Error(), strconv.Quote(in("not\x1b[2Jthere"))) {
		t.Errorf("a link to nothing: %q", err)
	}
}

// What fipni run starts is the file that was checked, and the program is told
// the name it was called by.
func TestProgramCommand(t *testing.T) {
	sh, err := startable("sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := programCommand(t.Context(), sh, []string{"my-name", "-c", "true"})
	if cmd.Path != sh || strings.Join(cmd.Args, " ") != "my-name -c true" {
		t.Errorf("starts %q as %q", cmd.Path, cmd.Args)
	}
}

// wine is only ever so on Windows (wine_windows_test.go).
func wine() bool { return false }
