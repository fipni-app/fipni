//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The test's own program is one that somebody else than the administrator can change.
func TestProgramChangeable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as the administrator")
	}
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
