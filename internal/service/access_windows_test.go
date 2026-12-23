package service

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// realWindows skips a test under Wine, which keeps no lists of who may do what, and for an
// ordinary user, who cannot give a folder to the administrators.
func realWindows(t *testing.T) {
	t.Helper()
	if wine() {
		t.Skip("this is Wine")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("this needs an administrator")
	}
}

func TestChangeableOnWindows(t *testing.T) {
	realWindows(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if path, err := Changeable(self); err != nil || path == "" {
		t.Errorf("a program in a folder for temporary files: %q, %v", path, err)
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(system, "cmd.exe"), filepath.Join(system, "drivers", "etc", "hosts")} {
		if path, err := Changeable(name); err != nil || path != "" {
			t.Errorf("%s: %q, %v", name, path, err)
		}
	}
	if _, err := Changeable(self + ".no"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that is not there: %v", err)
	}
}

// Windows says "Access is denied" of a new file whose name a folder has. That becomes "exists",
// and nothing else does: a right that is missing is still called that. Wine says "exists" by
// itself, so the reason is also given by hand here.
func TestWhyNotNew(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path string
		err  error
		want error
	}{
		{dir, windows.ERROR_ACCESS_DENIED, fs.ErrExist},
		{dir, windows.ERROR_SHARING_VIOLATION, windows.ERROR_SHARING_VIOLATION},
		{file, windows.ERROR_ACCESS_DENIED, fs.ErrPermission},
		{file, windows.ERROR_FILE_EXISTS, fs.ErrExist},
		{filepath.Join(dir, "nothing"), windows.ERROR_ACCESS_DENIED, fs.ErrPermission},
	} {
		name, err := windows.UTF16PtrFromString(c.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := whyNotNew(name, c.err); !errors.Is(got, c.want) {
			t.Errorf("%s, %v: %v, want %v", c.path, c.err, got, c.want)
		}
	}
	for _, path := range []string{dir, file} {
		if f, err := NewPrivate(path); !errors.Is(err, fs.ErrExist) {
			t.Errorf("a new file at %s: %v", path, err)
			if err == nil {
				f.Close()
			}
		}
	}
}
