package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/service"
)

// On a Mac, the file with the service's messages is emptied when it is large, by a
// Fipni that starts as well as by one that has run for a year. Nobody else's is.
func TestServiceLogStaysSmall(t *testing.T) {
	large := strings.Repeat("an old message\n", mostLog/15+1)
	for _, c := range []struct {
		what, name, before string
		flags              int
		emptied            bool
	}{
		{"the service, large", service.Label, large, os.O_APPEND, true},
		{"the service, large, not written at its end", service.Label, large, 0, true},
		{"the service, small", service.Label, "an old message\n", os.O_APPEND, false},
		{"a program in a terminal", "application.com.apple.Terminal", large, os.O_APPEND, false},
		{"started by hand", "", large, os.O_APPEND, false},
	} {
		path := filepath.Join(t.TempDir(), "fipni.log")
		if err := os.WriteFile(path, []byte(c.before), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(path, os.O_RDWR|c.flags, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Seek(0, 2); err != nil {
			t.Fatal(err)
		}
		getenv := func(key string) string {
			if key == "XPC_SERVICE_NAME" {
				return c.name
			}
			return ""
		}
		// A folder it cannot use: it says so and stops, as a service that fails.
		blocked := filepath.Join(path, "data")
		if code := Run(context.Background(), []string{"serve", "--data", blocked}, getenv, strings.NewReader(""), file, file); code != exitFailed {
			t.Errorf("%s: exit %d", c.what, code)
		}
		file.Close()
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(after), "Fipni could not do that") || strings.Contains(string(after), "\x00") {
			t.Errorf("%s: the new message is not there, or not alone: %d bytes, %q", c.what, len(after), after[max(0, len(after)-200):])
		}
		if kept := strings.HasPrefix(string(after), c.before); kept == c.emptied {
			t.Errorf("%s: what was there before is kept: %v; %d bytes", c.what, kept, len(after))
		}
	}

	// It is looked at with every message, not only at the start.
	path := filepath.Join(t.TempDir(), "fipni.log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	e := env{getenv: func(string) string { return service.Label }, stdout: file, stderr: &bytes.Buffer{}}.keepSmall()
	for range 3 * mostLog / 1000 {
		if n, err := e.stdout.Write(bytes.Repeat([]byte("x"), 1000)); n != 1000 || err != nil {
			t.Fatal(n, err)
		}
	}
	if info, err := file.Stat(); err != nil || info.Size() > mostLog+1000 || info.Size() == 0 {
		t.Errorf("after 3 MB of messages: %d bytes, %v", info.Size(), err)
	}
	// What is no file is left as it is.
	if _, same := e.stderr.(*bytes.Buffer); !same {
		t.Errorf("a buffer became %T", e.stderr)
	}
}
