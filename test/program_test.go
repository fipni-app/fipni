// Package test checks the whole program from the outside, the way a person
// uses it.
package test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// build compiles Fipni the way a release does (no C code) and returns its path.
func build(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fipni")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", path, "../cmd/fipni")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	return path
}

func TestProgram(t *testing.T) {
	fipni := build(t)

	cmd := exec.Command(fipni, "version")
	cmd.Env = append(os.Environ(), "FIPNI_LANG=es")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("fipni version: %v", err)
	}
	if !strings.HasPrefix(string(out), "Fipni versión ") {
		t.Errorf("output = %q", out)
	}

	err = exec.Command(fipni, "dance").Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Errorf("unknown command should exit with code 2, got %v", err)
	}
}
