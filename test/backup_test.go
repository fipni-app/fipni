package test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func (r *running) stop(t *testing.T) {
	t.Helper()
	if err := r.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	<-r.output
	if err := r.cmd.Wait(); err != nil {
		t.Fatalf("unclean stop: %v", err)
	}
}

func (r *running) get(t *testing.T, path string) string {
	t.Helper()
	status, body, err := r.request("GET", path, nil)
	if err != nil || status != 200 {
		t.Fatalf("GET %s: %d %v", path, status, err)
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The whole M3 story with the real program: the server backs up by itself, a
// person asks for a backup while it runs, the install is wiped and restored.
func TestWipeAndRestoreTheRealProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix signals")
	}
	fipni := build(t)
	data := filepath.Join(t.TempDir(), "data")
	backups := data + "-backups" // the default place
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, data, `{"listen":"127.0.0.1:0"}`)

	server := start(t, fipni, data)
	for _, page := range []map[string]any{
		{"path": "notes/one", "title": "One", "content": "first text", "tags": []string{"t"}},
		{"path": "notes/two", "title": "Two", "content": "second text"},
	} {
		if status, _, err := server.request("POST", "/api/v1/pages", page); err != nil || status != 201 {
			t.Fatalf("create: %d %v", status, err)
		}
	}
	out, err := command(fipni, "backup", "--data", data)
	if err != nil || !strings.Contains(out, "Backup made and checked") {
		t.Fatalf("backup while serving: %v %s", err, out)
	}
	views := []string{"/api/v1/pages?recursive=true", "/api/v1/pages/notes/one", "/api/v1/pages/notes/two", "/api/v1/search?q=text", "/api/v1/index"}
	// With the helper on, the search answer changes as it counts the pages
	// in the background: take the snapshot once it is done, so the restored
	// install must give the same by_meaning too.
	waitUntilCounted(t, server, "/api/v1/search?q=text")
	var want []string
	for _, v := range views {
		want = append(want, server.get(t, v))
	}
	oldKey := server.token
	server.stop(t)

	// Started again with pages and no scheduled backup yet: it makes one.
	server = start(t, fipni, data)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if found, _ := filepath.Glob(filepath.Join(backups, "*-auto.zip")); len(found) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no scheduled backup appeared")
		}
		time.Sleep(50 * time.Millisecond)
	}
	server.stop(t)

	if err := os.RemoveAll(data); err != nil { // the wipe
		t.Fatal(err)
	}
	if out, err := command(fipni, "backups", "--data", data); err != nil || !strings.Contains(out, "-manual.zip  OK") || !strings.Contains(out, "-auto.zip  OK") {
		t.Fatalf("backups after the wipe: %v %s", err, out)
	}
	manual, _ := filepath.Glob(filepath.Join(backups, "*-manual.zip"))
	if len(manual) != 1 {
		t.Fatalf("manual backups: %v", manual)
	}
	if out, err := command(fipni, "restore", "--data", data, manual[0]); err != nil || !strings.Contains(out, "Check passed") || !strings.Contains(out, "Web page logins end too, and the web password is cleared: for a new link, run fipni web;") {
		t.Fatalf("restore: %v %s", err, out)
	}
	if out, err := command(fipni, "restore", "--data", data, manual[0]); err == nil {
		t.Errorf("restoring over data must fail: %s", out)
	}

	// The key from before the restore is dead; the agent is invited again.
	if err := os.Remove(data + ".tester-key"); err != nil {
		t.Fatal(err)
	}
	server = start(t, fipni, data)
	if server.token == oldKey {
		t.Error("expected a new key")
	}
	fresh := server.token
	server.token = oldKey
	if status, _, err := server.request("GET", "/api/v1/pages", nil); err != nil || status != 401 {
		t.Errorf("the old key still works after a restore: %d %v", status, err)
	}
	server.token = fresh
	for i, v := range views {
		if got := server.get(t, v); got != want[i] {
			t.Errorf("%s differs after restore:\n got %s\nwant %s", v, got, want[i])
		}
	}
	server.stop(t)

	exported := filepath.Join(t.TempDir(), "export")
	if out, err := command(fipni, "export", "--data", data, exported); err != nil {
		t.Fatalf("export: %v %s", err, out)
	}
	if text, err := os.ReadFile(filepath.Join(exported, "notes", "one.md")); err != nil || !strings.HasSuffix(string(text), "first text") {
		t.Errorf("exported: %q %v", text, err)
	}
}

func TestBackupCommandsNeverInventAnInstall(t *testing.T) {
	fipni := build(t)
	missing := filepath.Join(t.TempDir(), "typo")
	for _, args := range [][]string{{"backup"}, {"export"}} {
		full := append(args, "--data", missing)
		if args[0] == "export" {
			full = append(full, filepath.Join(t.TempDir(), "out"))
		}
		if out, err := command(fipni, full...); err == nil {
			t.Errorf("%v of a missing folder succeeded: %s", args, out)
		}
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("a data folder was created")
	}
}
