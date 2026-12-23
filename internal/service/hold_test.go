package service

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// letGo closes what a test had held. Otherwise Windows could not delete the test's folder.
func letGo() {
	for _, f := range held {
		f.Close()
	}
	held = nil
}

// linkTo makes a link to a folder: on Windows the kind that every user may make.
func linkTo(t *testing.T, target, path string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		return
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", path, target).CombinedOutput()
	if info, there := os.Lstat(path); there != nil || info.IsDir() {
		if os.Getenv("WINELOADER") != "" || err == nil {
			t.Skipf("no links here: %v, %s", err, out)
		}
		t.Fatalf("%v: %s", err, out)
	}
}

// names are the files and folders in a folder.
func names(t *testing.T, folder string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// aHome is Fipni's folder with data in it, and another folder that is none of Fipni's.
func aHome(t *testing.T) (home, data, other string) {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(letGo) // so before the folder is deleted
	home, other = filepath.Join(dir, "home"), filepath.Join(dir, "other")
	data = filepath.Join(home, "data")
	for _, folder := range []string{filepath.Join(data, "pages"), filepath.Join(home, "data-backups"), filepath.Join(other, "data"), filepath.Join(other, "tls")} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{filepath.Join(data, "config.json"), filepath.Join(home, "fipni.log"), filepath.Join(other, "data", "x")} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home, data, other
}

func TestHold(t *testing.T) {
	home, data, _ := aHome(t)
	for range 2 { // the file is not there, and then it is
		if err := hold(home, data); err != nil {
			t.Fatal(err)
		}
	}
	if len(held) != 4 || !slices.Contains(names(t, data), "lock") {
		t.Errorf("%d files are held, and in the folder are %q", len(held), names(t, data))
	}

	// Nothing is made where there is nothing, and an empty folder stays empty: "fipni restore"
	// wants one of these two.
	letGo()
	none := filepath.Join(home, "none")
	if err := hold(home, none); err != nil {
		t.Errorf("no data folder: %v", err)
	}
	if err := hold(none, filepath.Join(none, "data")); err != nil {
		t.Errorf("no folder at all: %v", err)
	}
	if _, err := os.Lstat(none); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("something was made: %v", err)
	}
	empty := filepath.Join(home, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := hold(home, empty); err != nil || len(names(t, empty)) != 0 {
		t.Errorf("an empty one: %v, and in it are %q", err, names(t, empty))
	}
	if len(held) != 0 {
		t.Errorf("%d files are held", len(held))
	}
}

// Whatever is a link in there, the command stops, and nothing is made where the link leads.
func TestHoldFollowsNoLink(t *testing.T) {
	for _, at := range []string{"data", "data-backups", filepath.Join("data", "tls"), filepath.Join("data", "pages")} {
		t.Run(filepath.Base(at), func(t *testing.T) {
			home, data, other := aHome(t)
			path := filepath.Join(home, at)
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(other, "data")
			linkTo(t, target, path)
			if err := hold(home, data); !isErr(err, "err_service_link_inside") || !strings.Contains(err.Error(), path) {
				t.Errorf("%v", err)
			}
			if got := names(t, target); !slices.Equal(got, []string{"x"}) {
				t.Errorf("where the link leads are now %q", got)
			}
		})
	}
	// A link to another folder of Fipni's leads out of nothing. It is one all the same.
	home, data, _ := aHome(t)
	if err := os.Rename(data, filepath.Join(home, "moved")); err != nil {
		t.Fatal(err)
	}
	linkTo(t, filepath.Join(home, "moved"), data)
	if err := hold(home, data); !isErr(err, "err_service_link_inside") {
		t.Errorf("a link that stays inside: %v", err)
	}
}

// The file that is held can be a link too, and lead to one that is none of Fipni's.
func TestHoldTheFileItself(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a link to a file is for administrators there")
	}
	home, data, other := aHome(t)
	there := filepath.Join(other, "lock")
	for _, what := range []string{"a file that is not there", "a file"} {
		lock := filepath.Join(data, "lock")
		if err := os.RemoveAll(lock); err != nil {
			t.Fatal(err)
		}
		linkTo(t, there, lock)
		if err := hold(home, data); err == nil {
			t.Errorf("a link to %s that leads out, and it goes on", what)
		}
		if _, err := os.Lstat(there); (err == nil) != (what == "a file") {
			t.Errorf("a link to %s: %v", what, err)
		}
		if err := os.WriteFile(there, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
