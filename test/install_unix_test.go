//go:build !windows

package test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func wine() bool { return false }

// Ctrl+C in the middle of the download leaves nothing behind.
func TestInstallScriptInterrupted(t *testing.T) {
	i, d, dir := installers(t)[0], published(t), t.TempDir()
	d.mu.Lock() // the server runs already
	d.wait = make(chan struct{})
	d.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := i.command(i.line(d))
	cmd.Dir, cmd.Env = dir, append(clean(), "FIPNI_DOWNLOADS="+d.url)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl+C reaches the shell and what it runs
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case <-d.wait: // the first half of the archive is on its way
	case err := <-ended:
		t.Fatalf("it ended before the download: %v\n%s", err, out.String())
	case <-ctx.Done():
		t.Fatal("no download began")
	}
	if got := names(t, dir); len(got) != 1 || !strings.HasPrefix(got[0], ".fipni-download-") {
		t.Errorf("while it works: %q", got)
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Error("it ended without an error")
		}
	case <-ctx.Done():
		t.Fatal("it did not end")
	}
	if got := names(t, dir); len(got) > 0 {
		t.Errorf("left behind: %q\n%s", got, out.String())
	}
}

// The folder that Fipni goes into can come into being while it is downloaded, by a second try
// in another window or by somebody else. Then nothing goes into it, and nothing is said to be right.
func TestInstallScriptWhenTheFolderComesMeanwhile(t *testing.T) {
	i := installers(t)[0]
	tar, err := exec.LookPath("tar")
	if err != nil {
		t.Fatal(err)
	}
	for what, comes := range map[string]string{"a folder": "mkdir", "a link to a folder": "ln -s ."} {
		// A "tar" that comes first makes it, and then goes on as the real one.
		tools := t.TempDir()
		if err := os.WriteFile(filepath.Join(tools, "tar"), []byte("#!/bin/sh\n"+comes+` fipni-v0.0.9; exec '`+tar+`' "$@"`+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		d, dir := published(t), t.TempDir()
		out, err := i.run(t, d, dir, i.line(d), "PATH="+tools+":"+os.Getenv("PATH"))
		if err == nil || strings.Contains(out, "The checksum is right") || !strings.Contains(out, "fipni-v0.0.9 is here already") {
			t.Errorf("%s: %v\n%s", what, err, out)
		}
		if got := names(t, dir); !slices.Equal(got, []string{"fipni-v0.0.9"}) {
			t.Errorf("%s: left behind: %q", what, got)
		}
		if got := names(t, filepath.Join(dir, "fipni-v0.0.9")); what == "a folder" && len(got) > 0 {
			t.Errorf("%s: in it is %q", what, got)
		}
	}
}
