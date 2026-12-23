//go:build !windows

package test

import (
	"bytes"
	"context"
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
