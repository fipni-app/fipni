package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The real program: secrets set up while the server runs are usable at once,
// and again after a restart, which reads the unlock key from its file.
func TestSecretsWithTheRealProgram(t *testing.T) {
	fipni := build(t)
	dir := dataDir(t)
	r := start(t, fipni, dir)

	if code, out, _ := r.request("POST", "/api/v1/secrets", map[string]string{"name": "X", "value": "v"}); code != 409 ||
		out["error"].(map[string]any)["code"] != "secrets_not_set_up" {
		t.Errorf("before init: %d %v", code, out)
	}
	out, err := command(fipni, "secrets", "init", "--data", dir)
	if err != nil || !strings.Contains(out, "RECOVERY KEY") {
		t.Fatalf("init: %v (a key was shown: %v; the output is not printed, it may hold one)", err, strings.Contains(out, "AGE-SECRET-KEY"))
	}
	if _, err := os.Stat(filepath.Join(dir, "secrets.key")); err != nil {
		t.Fatal(err)
	}

	value := "fake-program-value-9"
	if code, out, _ := r.request("POST", "/api/v1/secrets", map[string]string{"name": "DEPLOY_TOKEN", "value": value}); code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, out, _ := r.request("GET", "/api/v1/secrets/DEPLOY_TOKEN", nil); code != 200 || out["value"] != value {
		t.Errorf("read: %d", code)
	}
	r.cmd.Process.Kill()
	r.cmd.Wait()

	r = start(t, fipni, dir)
	if code, out, _ := r.request("GET", "/api/v1/secrets/DEPLOY_TOKEN", nil); code != 200 || out["value"] != value {
		t.Errorf("after a restart: %d", code)
	}
	r.cmd.Process.Kill()
	r.cmd.Wait()
	if printed := <-r.output; !strings.Contains(printed, "Secrets: set up and unlocked.") || strings.Contains(printed, value) {
		t.Errorf("serve said:\n%s", printed)
	}

	listed, err := command(fipni, "secrets", "--data", dir)
	if err != nil || !strings.Contains(listed, "DEPLOY_TOKEN") || strings.Contains(listed, value) {
		t.Errorf("list: %v\n%s", err, listed)
	}
}

// The real program, with three agents that each have a key of their own: the
// person names one while the server runs, and from then on it reads each new
// secret, until they take that back. Nothing needs a restart.
func TestAutomaticAccessWithTheRealProgram(t *testing.T) {
	fipni, dir := build(t), dataDir(t)
	maker := start(t, fipni, dir)
	if out, err := command(fipni, "secrets", "init", "--data", dir); err != nil {
		t.Fatalf("init: %v (the output is not printed, it may hold a key: %d bytes)", err, len(out))
	}
	agent := func(name string) *running {
		t.Helper()
		keyFile := dir + "." + name + "-key"
		if _, err := join(fipni, maker.url, invite(t, fipni, dir, name), keyFile); err != nil {
			t.Fatal(err)
		}
		key, err := os.ReadFile(keyFile)
		if err != nil {
			t.Fatal(err)
		}
		return &running{url: maker.url, token: strings.TrimSpace(string(key))}
	}
	trusted, third := agent("trusted"), agent("third")
	const value = "fake-program-value-10"
	create := func(name string) {
		t.Helper()
		if code, _, err := maker.request("POST", "/api/v1/secrets", map[string]string{"name": name, "value": value}); err != nil || code != 201 {
			t.Fatalf("create %s: %d %v", name, code, err)
		}
	}
	person := func(args ...string) {
		t.Helper()
		out, err := command(fipni, append([]string{"secrets", "--data", dir}, args...)...)
		if shown := strings.Contains(out, value); err != nil || shown {
			t.Fatalf("secrets %v: %v (shows the value: %v)", args, err, shown)
		}
	}
	create("BEFORE")
	person("auto-grant", "trusted")
	create("DURING")
	person("auto-ungrant", "trusted")
	create("AFTER")

	for _, c := range []struct {
		who  string
		r    *running
		name string
		want int
	}{
		{"the trusted agent", trusted, "BEFORE", 403},
		{"the trusted agent", trusted, "DURING", 200},
		{"the trusted agent", trusted, "AFTER", 403},
		{"a third agent", third, "DURING", 403},
		{"the maker", maker, "DURING", 200},
	} {
		code, out, err := c.r.request("GET", "/api/v1/secrets/"+c.name, nil)
		if err != nil || code != c.want || (out["value"] == value) != (c.want == 200) {
			t.Errorf("%s reads %s: %d %v, want %d", c.who, c.name, code, err, c.want)
		}
	}
}
