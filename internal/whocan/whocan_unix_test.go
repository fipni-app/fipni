//go:build unix

package whocan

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
		if _, path, err := WayIn(program, 0); err != nil || path != want {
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
