package cli

import (
	"archive/zip"
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/secrets"
	"github.com/fipni-app/fipni/internal/store"
)

// zipContents reads every file in a backup.
func zipContents(t *testing.T, file string) map[string][]byte {
	t.Helper()
	archive, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	out := map[string][]byte{}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name], err = io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// The M6 prompt's backup checks: a copied backup holds no secret value and no
// unlock key; restored without the recovery key, secrets cannot be read; with
// it, they come back, for the same agents only.
func TestSecretsInABackup(t *testing.T) {
	in := newInstall(t)
	_, out, _ := in.fipni("en", "secrets", "init")
	recovery := recoveryKey.FindString(out)
	unlock, err := secrets.LoadUnlockKey(in.dir)
	if err != nil || recovery == "" {
		t.Fatal("init failed")
	}
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	values := map[string]string{"DEPLOY_TOKEN": "fake-backup-value-1", "DB_PASSWORD": "fake-backup-value-2"}
	for name, value := range values {
		if _, err := in.service.CreateSecret("alice", name, value); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := core.GrantSecret(in.store.Access, func() (string, error) { return unlock, nil }, "DB_PASSWORD", "bob", 0); err != nil {
		t.Fatal(err)
	}

	backups := filepath.Join(t.TempDir(), "backups")
	made, err := backup.Create(in.store, backup.Options{DataDir: in.dir, Dir: backups, Kind: backup.Manual, Keep: 1,
		Version: "test", Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	contents := zipContents(t, made.File)
	if _, ok := contents[store.DatabaseName]; !ok {
		t.Fatalf("no database in the backup: %v", contents)
	}
	for name, data := range contents {
		if strings.Contains(name, "secrets.key") || strings.Contains(name, ".key") {
			t.Errorf("the backup holds %s", name)
		}
		for _, value := range values {
			if bytes.Contains(data, []byte(value)) {
				t.Errorf("%s holds a secret's value", name)
			}
		}
		for what, key := range map[string]string{"unlock key": unlock, "recovery key": recovery, "any private key": "AGE-SECRET-KEY-1"} {
			if bytes.Contains(data, []byte(key)) {
				t.Errorf("%s holds the %s", name, what)
			}
		}
	}

	// Restore into a new folder: the secrets come back locked.
	restored := filepath.Join(t.TempDir(), "restored")
	code, out, errs := in.fipni("en", "restore", "--data", restored, made.File)
	if code != exitOK {
		t.Fatalf("restore: %d %s", code, errs)
	}
	contains(t, "restore", out, "backups never hold the key that unlocks them, so they are locked", "fipni secrets recover")
	_, out, _ = in.fipni("en", "secrets", "--data", restored)
	contains(t, "locked", out, "Secrets: LOCKED", "DEPLOY_TOKEN", "DB_PASSWORD")

	s, err := store.Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	service := core.New(s, config.Default())
	service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(restored) })
	// A restore cancels every key: the agents join again.
	for _, name := range []string{"alice", "bob", "carol"} {
		code, _, err := core.Invite(s.Access, store.Person, name, time.Hour, false, core.AllRights)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := service.Join(code); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.ReadSecret("alice", "DEPLOY_TOKEN"); core.ErrorCode(err) != "secrets_locked" {
		t.Errorf("before recovering: %v", err)
	}

	// Not with any other key, and not with the unlock key that was lost.
	other, _, _ := secrets.NewIdentity()
	for _, wrong := range []string{other, unlock, "nonsense"} {
		code, out, errs := in.fipniInput(wrong+"\n", "en", "secrets", "recover", "--data", restored)
		if code != exitFailed || !strings.Contains(errs, "not the recovery key") || strings.Contains(out+errs, wrong) {
			t.Errorf("a wrong key: %d %q", code, errs)
		}
	}
	code, out, errs = in.fipniInput(recovery+"\n", "en", "secrets", "recover", "--data", restored)
	if code != exitOK {
		t.Fatalf("recover: %d %s", code, errs)
	}
	contains(t, "recovered", out, "Secrets unlocked: 2 locked again")
	if strings.Contains(out+errs, recovery) {
		t.Error("the recovery key was shown")
	}
	for who, want := range map[string]map[string]string{
		"alice": values,
		"bob":   {"DB_PASSWORD": values["DB_PASSWORD"]},
	} {
		for name, value := range want {
			if got, err := service.ReadSecret(who, name); err != nil || got != value {
				t.Errorf("%s reading %s: %v", who, name, err)
			}
		}
	}
	for _, name := range []string{"DEPLOY_TOKEN", "DB_PASSWORD"} {
		if _, err := service.ReadSecret("carol", name); core.ErrorCode(err) != "forbidden" {
			t.Errorf("carol reading %s: %v", name, err)
		}
	}
	if _, err := service.ReadSecret("bob", "DEPLOY_TOKEN"); core.ErrorCode(err) != "forbidden" {
		t.Errorf("bob reading DEPLOY_TOKEN: %v", err)
	}
	// Recovering again is refused: nothing is locked.
	if code, _, errs := in.fipniInput(recovery+"\n", "en", "secrets", "recover", "--data", restored); code != exitFailed || !strings.Contains(errs, "not locked") {
		t.Errorf("again: %d %q", code, errs)
	}
}

// Without the recovery key, restored secrets cannot be read by anyone. The
// person can remove them and set secrets up afresh.
func TestLosingTheRecoveryKey(t *testing.T) {
	in := newInstall(t)
	in.fipni("en", "secrets", "init")
	in.service.UseUnlockKey(func() (string, error) { return secrets.LoadUnlockKey(in.dir) })
	if _, err := in.service.CreateSecret("alice", "DEPLOY_TOKEN", "fake-lost-value"); err != nil {
		t.Fatal(err)
	}
	made, err := backup.Create(in.store, backup.Options{DataDir: in.dir, Dir: filepath.Join(t.TempDir(), "b"), Kind: backup.Manual,
		Keep: 1, Version: "test", Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "restored")
	if code, _, errs := in.fipni("en", "restore", "--data", restored, made.File); code != exitOK {
		t.Fatalf("restore: %s", errs)
	}
	code, _, errs := in.fipni("en", "secrets", "init", "--data", restored)
	if code != exitFailed || !strings.Contains(errs, "If the recovery key is lost") {
		t.Errorf("init while locked secrets are left: %d %q", code, errs)
	}
	if code, _, _ := in.fipni("en", "secrets", "remove", "DEPLOY_TOKEN", "--data", restored); code != exitOK {
		t.Fatal("remove failed")
	}
	code, out, _ := in.fipni("en", "secrets", "init", "--data", restored)
	if code != exitOK || !recoveryKey.MatchString(out) {
		t.Fatalf("init again: %d", code)
	}
	_, out, _ = in.fipni("en", "secrets", "--data", restored)
	contains(t, "fresh", out, "Secrets: set up and unlocked.")
	// The working install is not touched by any of this.
	_, out, _ = in.fipni("en", "secrets")
	contains(t, "original", out, "Secrets: set up and unlocked.", "DEPLOY_TOKEN")
}
