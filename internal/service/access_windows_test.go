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
	if windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil {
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
