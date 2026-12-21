package test

import (
	"strings"
	"testing"
)

// Undo with the real program, while the server runs: "fipni undo --yes" cannot
// change pages itself then, so the server does it, through the request route.
func TestUndoWhileServing(t *testing.T) {
	fipni := build(t)
	dir := dataDir(t)
	server := start(t, fipni, dir)
	if status, _, err := server.request("POST", "/api/v1/pages", map[string]any{"path": "made", "title": "T", "content": "x"}); err != nil || status != 201 {
		t.Fatalf("create: %d %v", status, err)
	}

	out, err := command(fipni, "undo", "--data", dir, "--since", "1h", "tester")
	if err != nil || !strings.Contains(out, `"made"`) || !strings.Contains(out, "to the trash") || !strings.Contains(out, "Nothing has been changed yet") {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if status, _, _ := server.request("GET", "/api/v1/pages/made", nil); status != 200 {
		t.Fatalf("the dry run changed something: %d", status)
	}

	out, err = command(fipni, "undo", "--data", dir, "--since", "1h", "--yes", "tester")
	if err != nil || !strings.Contains(out, "done: to the trash") {
		t.Fatalf("undo --yes: %v\n%s", err, out)
	}
	if status, _, _ := server.request("GET", "/api/v1/pages/made", nil); status != 404 {
		t.Errorf("the page is still there: %d", status)
	}
	if out, err := command(fipni, "log", "--data", dir); err != nil || !strings.Contains(out, `person       delete "made" r1 ("undo of tester")`) {
		t.Errorf("log: %v\n%s", err, out)
	}
}
