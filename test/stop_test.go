package test

import (
	"runtime"
	"strings"
	"testing"
)

// The kill switch, with the real program: "fipni stop" typed while the server
// runs refuses agents at once, "fipni resume" lets them back, and the server
// says at start when it is stopped.
func TestKillSwitchWhileServing(t *testing.T) {
	fipni := build(t)
	dir := dataDir(t)
	server := start(t, fipni, dir)
	if status, _, err := server.request("GET", "/api/v1/pages", nil); err != nil || status != 200 {
		t.Fatalf("before: %d %v", status, err)
	}

	if out, err := command(fipni, "stop", "--data", dir); err != nil || !strings.Contains(out, "Fipni is stopped") {
		t.Fatalf("fipni stop: %v %s", err, out)
	}
	status, body, err := server.request("GET", "/api/v1/pages", nil)
	if err != nil || status != 503 || !strings.Contains(strings.ToLower(body["error"].(map[string]any)["code"].(string)), "stopped") {
		t.Errorf("while stopped: %d %v %v", status, body, err)
	}

	// Still stopped after a restart, and the server says so.
	server.cmd.Process.Kill()
	server.cmd.Wait()
	server = start(t, fipni, dir)
	if status, _, _ := server.request("GET", "/api/v1/pages", nil); status != 503 {
		t.Errorf("after restart: %d", status)
	}

	if out, err := command(fipni, "resume", "--data", dir); err != nil || !strings.Contains(out, "running again") {
		t.Fatalf("fipni resume: %v %s", err, out)
	}
	if status, _, err := server.request("GET", "/api/v1/pages", nil); err != nil || status != 200 {
		t.Errorf("after resume: %d %v", status, err)
	}
	server.cmd.Process.Kill()
	server.cmd.Wait()
	if out := <-server.output; !strings.Contains(out, "STOPPED: the kill switch has been on") ||
		!strings.Contains(out, "Approvals: an agent's change to another agent's page waits for you") ||
		!strings.Contains(out, "Runaway brake: an agent may make at most 60 changes in 10m") ||
		// This test's copy of fipni is in a folder of the user running the test.
		(runtime.GOOS != "windows" && !strings.Contains(out, "WARNING: approvals are not protected")) {
		t.Errorf("start-up text:\n%s", out)
	}
}
