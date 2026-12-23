package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/service"
)

// atEnd opens a file so that each message goes to its end, wherever that is by then.
//
// Not on Windows: a file opened like that may only be added to there, and emptying it is
// refused ("Access is denied"). No launchd opens Fipni's file that way there, so the
// tests open it as Windows needs it, and try everything else there too.
var atEnd = func() int {
	if runtime.GOOS == "windows" {
		return 0
	}
	return os.O_APPEND
}()

// openLog opens the file for messages the way launchd does for a service: once for
// what is said, and once more for what goes wrong. Each opening has its own place in it.
func openLog(t *testing.T, path string, flags int) (stdout, stderr *os.File) {
	t.Helper()
	var files [2]*os.File
	for i := range files {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|flags, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { file.Close() })
		if _, err := file.Seek(0, io.SeekEnd); err != nil {
			t.Fatal(err)
		}
		files[i] = file
	}
	return files[0], files[1]
}

// asService says that launchd started this program as the service called name.
func asService(name string) func(string) string {
	return func(key string) string {
		if key == "XPC_SERVICE_NAME" {
			return name
		}
		return ""
	}
}

// On a Mac, the file with the service's messages is emptied when it is large, by a
// Fipni that starts as well as by one that has run for a year. Nobody else's is.
func TestServiceLogStaysSmall(t *testing.T) {
	old := geteuid
	t.Cleanup(func() { geteuid = old })
	large := strings.Repeat("an old message\n", mostLog/15+1)
	for _, c := range []struct {
		what, name, before string
		flags              int
		emptied            bool
	}{
		{"the service, large", service.Label, large, atEnd, true},
		{"the service, large, not written at its end", service.Label, large, 0, true},
		{"the service, small", service.Label, "an old message\n", atEnd, false},
		{"a program in a terminal", "application.com.apple.Terminal", large, atEnd, false},
		{"started by hand", "", large, atEnd, false},
	} {
		for _, start := range []struct {
			what string
			args []string // LOG is the file with the messages
			user int
			code int
			says string
		}{
			{"a folder it cannot use", []string{"serve", "--data", filepath.Join("LOG", "data")}, 501, exitFailed, "Fipni could not do that"},
			// The others are mistakes in a service file that a person changed: launchd
			// tries it for ever, and Fipni stops before it is a server.
			{"an option that it does not have", []string{"serve", "--port", "1"}, 501, exitUsage, "flag provided but not defined"},
			{"a command that it does not have", []string{"srve"}, 501, exitUsage, "Unknown command"},
			{"no command", nil, 501, exitUsage, "Usage: fipni"},
			{"the administrator, as no user is named", []string{"serve"}, 0, exitFailed, "Do not run fipni as the administrator"},
		} {
			what := c.what + ", " + start.what
			path := filepath.Join(t.TempDir(), "fipni.log")
			if err := os.WriteFile(path, []byte(c.before), 0o600); err != nil {
				t.Fatal(err)
			}
			stdout, stderr := openLog(t, path, c.flags)
			var args []string
			for _, arg := range start.args {
				args = append(args, strings.Replace(arg, "LOG", path, 1))
			}
			geteuid = func() int { return start.user }
			if code := Run(context.Background(), args, asService(c.name), strings.NewReader(""), stdout, stderr); code != start.code {
				t.Errorf("%s: exit %d", what, code)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(after), start.says) || strings.Contains(string(after), "\x00") {
				t.Errorf("%s: the new message is not there, or not alone: %d bytes, %q", what, len(after), after[max(0, len(after)-200):])
			}
			if kept := strings.HasPrefix(string(after), c.before); kept == c.emptied {
				t.Errorf("%s: what was there before is kept: %v; %d bytes", what, kept, len(after))
			}
		}
	}

	// It is looked at with every message, not only at the start.
	path := filepath.Join(t.TempDir(), "fipni.log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|atEnd, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	e := env{getenv: asService(service.Label), stdout: file, stderr: &bytes.Buffer{}}.keepSmall()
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

// What Fipni says and what goes wrong land in one file, through two openings of it, and
// from many parts of Fipni at once. Whichever message finds it too large, every one
// that is still there is whole, and nothing is between them.
func TestServiceLogHasOneWriter(t *testing.T) {
	for what, flags := range map[string]int{"written at its end": atEnd, "written where each opening is": 0} {
		path := filepath.Join(t.TempDir(), "fipni.log")
		stdout, stderr := openLog(t, path, flags)
		// First one after the other. The file is too large when the first message comes, so
		// it is emptied, and the second opening is still at the old end.
		for range mostLog/1000 + 1 {
			if _, err := stdout.Write(bytes.Repeat([]byte("x"), 1000)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := stderr.Seek(0, io.SeekEnd); err != nil {
			t.Fatal(err)
		}
		e := env{getenv: asService(service.Label), stdout: stdout, stderr: stderr}.keepSmall()
		io.WriteString(e.stdout, "one\n")
		io.WriteString(e.stderr, "two\n")
		io.WriteString(e.stdout, "three\n")
		if text, err := os.ReadFile(path); err != nil || string(text) != "one\ntwo\nthree\n" {
			t.Errorf("%s: %d bytes, %.40q, %v", what, len(text), text, err)
		}
		// Then many at once.
		if err := stdout.Truncate(0); err != nil {
			t.Fatal(err)
		}
		if _, err := stdout.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		const writers, each = 8, 800
		var all sync.WaitGroup
		for i := range writers {
			to, line := e.stdout, []byte(strings.Repeat("o", 999)+"\n")
			if i%2 == 1 {
				to, line = e.stderr, []byte(strings.Repeat("e", 999)+"\n")
			}
			all.Go(func() {
				for range each {
					if n, err := to.Write(line); n != len(line) || err != nil {
						t.Error(n, err)
						return
					}
				}
			})
		}
		done := make(chan struct{})
		go func() { all.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: still writing after 30 seconds", what)
		}
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(text) == 0 || len(text) > mostLog+1000 {
			t.Errorf("%s: after %d bytes of messages the file has %d", what, writers*each*1000, len(text))
		}
		for line := range bytes.Lines(text) {
			if len(line) != 1000 || line[999] != '\n' || bytes.Count(line, line[:1]) != 999 {
				t.Errorf("%s: a message is not whole: %d bytes, %.40q", what, len(line), line)
				break
			}
		}
	}

	// Two files are two: each is emptied for itself.
	dir := t.TempDir()
	stdout, _ := openLog(t, filepath.Join(dir, "out.log"), atEnd)
	stderr, _ := openLog(t, filepath.Join(dir, "err.log"), atEnd)
	e := env{getenv: asService(service.Label), stdout: stdout, stderr: stderr}.keepSmall()
	io.WriteString(e.stdout, "said\n")
	io.WriteString(e.stderr, "wrong\n")
	for name, want := range map[string]string{"out.log": "said\n", "err.log": "wrong\n"} {
		if text, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(text) != want {
			t.Errorf("%s: %q, %v", name, text, err)
		}
	}

	// A message waits for the one before it. Without that, one could be emptied away
	// or cut by another now and then, which the writers above show only with luck.
	log, ok := e.stdout.(*smallLog)
	if !ok {
		t.Fatalf("the messages go to %T", e.stdout)
	}
	log.turn.Lock()
	written := make(chan struct{})
	go func() { io.WriteString(log, "next\n"); close(written) }()
	select {
	case <-written:
		t.Error("a message did not wait for the one before it")
	case <-time.After(50 * time.Millisecond):
	}
	log.turn.Unlock()
	select {
	case <-written:
	case <-time.After(10 * time.Second):
		t.Fatal("a message still waits after 10 seconds")
	}
}
