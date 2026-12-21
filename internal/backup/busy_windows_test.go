//go:build windows

package backup

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// hold opens name the way a rename or a virus scanner can for an instant,
// sharing it with nobody, until the test ends or release is called.
func hold(t *testing.T, name string) (release func()) {
	t.Helper()
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	release = func() {
		if !closed {
			closed = true
			windows.CloseHandle(h)
		}
	}
	t.Cleanup(release)
	return release
}

// A file another program holds for the moment is busy; a missing one is not.
func TestBusyKnowsAHeldFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "held")
	write(t, name, "x")
	hold(t, name)
	if _, err := os.ReadFile(name); !busy(err) {
		t.Errorf("held file: busy(%v) = false", err)
	}
	if _, err := os.ReadFile(name + ".missing"); busy(err) {
		t.Errorf("missing file: busy(%v) = true", err)
	}
}

// A request that is busy when the server looks is left for its next look,
// not claimed and answered with an error.
func TestABusyRequestWaits(t *testing.T) {
	in := newInstall(t)
	s := &Scheduler{Store: in.s, Options: in.options("", 5), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Handlers: map[string]func([]byte) ([]byte, error){
			"echo": func(data []byte) ([]byte, error) { return data, nil },
		}}
	dir := filepath.Join(in.data, requestDir)
	name := filepath.Join(dir, "a"+requestSuffix)
	write(t, name, `{"kind":"echo","data":{"agent":"bob"}}`)
	release := hold(t, name)

	s.answerRequests()
	if !exists(name) {
		t.Fatal("a busy request was claimed")
	}
	if _, err := os.Stat(filepath.Join(dir, "a"+resultSuffix)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a busy request was answered: %v", err)
	}

	release()
	s.answerRequests()
	data, err := os.ReadFile(filepath.Join(dir, "a"+resultSuffix))
	if err != nil {
		t.Fatal(err)
	}
	var answer reply
	if err := json.Unmarshal(data, &answer); err != nil || answer.Error != "" || string(answer.Answer) != `{"agent":"bob"}` {
		t.Errorf("answer once free: %s %v", data, err)
	}
	if _, err := os.Stat(name); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("request after its answer: %v", err)
	}
}
