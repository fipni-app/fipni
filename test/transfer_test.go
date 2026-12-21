package test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Giving one agent's pages to another with the real program, while the server
// runs: the server does it, through the request route, as for undo.
func TestTransferOwnerWhileServing(t *testing.T) {
	fipni := build(t)
	dir := dataDir(t)
	server := start(t, fipni, dir)
	for _, path := range []string{"wiki/made", "top"} {
		if status, _, err := server.request("POST", "/api/v1/pages", map[string]any{"path": path, "title": "T", "content": "x"}); err != nil || status != 201 {
			t.Fatalf("create: %d %v", status, err)
		}
	}
	if out, err := join(fipni, server.url, invite(t, fipni, dir, "second"), filepath.Join(t.TempDir(), "key")); err != nil {
		t.Fatalf("join: %v\n%s", err, out)
	}
	owner := func(path string) any {
		t.Helper()
		status, page, err := server.request("GET", "/api/v1/pages/"+path, nil)
		if err != nil || status != 200 {
			t.Fatalf("GET %s: %d %v", path, status, err)
		}
		return page["owner"]
	}

	args := []string{"transfer-owner", "--data", dir, "--from", "tester", "--to", "second", "--folder", "wiki"}
	out, err := command(fipni, args...)
	if err != nil || !strings.Contains(out, `"wiki/made"`) || !strings.Contains(out, "Nothing has been changed yet") {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if got := owner("wiki/made"); got != "tester" {
		t.Fatalf("the dry run changed the owner: %v", got)
	}
	out, err = command(fipni, append(args, "--yes")...)
	if err != nil || !strings.Contains(out, `"wiki/made"                    done`) {
		t.Fatalf("transfer-owner --yes: %v\n%s", err, out)
	}
	if a, b := owner("wiki/made"), owner("top"); a != "second" || b != "tester" {
		t.Errorf("owners afterwards: %v, %v", a, b)
	}
	if out, err := command(fipni, "log", "--data", dir); err != nil || !strings.Contains(out, `person       transfer_owner "wiki/made" r2 ("owner tester to second")`) {
		t.Errorf("log: %v\n%s", err, out)
	}
	// What the server refuses reaches the person.
	if out, err := command(fipni, "transfer-owner", "--data", dir, "--from", "tester", "--to", "nobody", "--yes"); err == nil || !strings.Contains(out, `still has access (fipni agents lists them): "nobody"`) {
		t.Errorf("to nobody: %v\n%s", err, out)
	}
}

// A data folder made by M12, upgraded: alice's pages go to carol, the warnings
// dismissed before stay dismissed, and fipni check finds nothing wrong.
func TestTransferOwnerOnAFolderFromM12(t *testing.T) {
	fipni := build(t)
	dir := m12Data(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := command(fipni, append([]string{args[0], "--data", dir}, args[1:]...)...)
		if err != nil {
			t.Fatalf("fipni %v: %v\n%s", args, err, out)
		}
		return out
	}
	run("check") // upgrades it
	// The fact written twice was dismissed as a pair by M12, which no longer
	// counts, so it is dismissed again here. The orphan's dismissal is M12's own.
	code := regexp.MustCompile(`f-[0-9a-f]{8}`).FindString(run("tidy", "--kind", "fact_twice"))
	if code == "" {
		t.Fatal("no fact written twice")
	}
	run("tidy", "dismiss", code)
	secrets, todos, approvals := run("secrets"), run("todos"), run("approvals")

	out := run("transfer-owner", "--from", "alice", "--to", "carol", "--yes")
	if strings.Contains(out, "NOT done") || !strings.Contains(out, `"garden/plan"`) || !strings.Contains(out, `"new/moved"`) || strings.Contains(out, "trashed") {
		t.Errorf("transfer:\n%s", out)
	}
	if out := run("tidy"); strings.Contains(out, code) || strings.Contains(out, "lonely/orphan") {
		t.Errorf("a dismissed warning shows again:\n%s", out)
	}
	for _, path := range []string{"garden/plan", "lonely/orphan", "new/moved"} {
		data, err := os.ReadFile(filepath.Join(dir, "pages", path+".md"))
		if err != nil || !strings.Contains(string(data), "\nowner: carol\n") {
			t.Errorf("%s: %v\n%s", path, err, data)
		}
	}
	if run("secrets") != secrets || run("todos") != todos || run("approvals") != approvals {
		t.Error("secrets, to-dos or approval requests changed")
	}
	run("check")
}
