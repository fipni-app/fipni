package test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A backup folder that cannot be used does not stop the server (decision 6):
// it starts, serves, and says so at start. With scheduled backups off there is
// nothing to warn about. A folder inside the data folder is still refused.
func TestServeStartsAndWarnsWhenBackupsCannotBeMade(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix signals")
	}
	fipni := build(t)
	blocker := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	unusable := filepath.Join(blocker, "backups")
	for _, every := range []string{"24h", "off"} {
		t.Run(every, func(t *testing.T) {
			data := filepath.Join(t.TempDir(), "data")
			if err := os.MkdirAll(data, 0o700); err != nil {
				t.Fatal(err)
			}
			settings, _ := json.Marshal(map[string]string{"listen": "127.0.0.1:0", "backup_dir": unusable, "backup_every": every})
			writeConfig(t, data, string(settings))
			server := start(t, fipni, data)
			server.get(t, "/api/v1/index") // it serves
			if err := server.cmd.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			out := <-server.output
			if err := server.cmd.Wait(); err != nil {
				t.Fatalf("unclean stop: %v\n%s", err, out)
			}
			warned := strings.Contains(out, "WARNING: backups cannot be made in the backup folder "+unusable)
			if warned != (every != "off") {
				t.Errorf("backups %s: warned %v; the start said:\n%s", every, warned, out)
			}
			if every != "off" && !strings.Contains(out, "ReadWritePaths=") {
				t.Errorf("the warning does not name the service file's setting:\n%s", out)
			}
		})
	}

	// A backup folder inside the data folder is still refused at start: losing
	// one would lose both.
	data := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	settings, _ := json.Marshal(map[string]string{"listen": "127.0.0.1:0", "backup_dir": filepath.Join(data, "backups")})
	writeConfig(t, data, string(settings))
	if out, err := command(fipni, "serve", "--data", data); err == nil || !strings.Contains(out, "is inside the data folder") {
		t.Errorf("a backup folder inside the data folder: %v\n%s", err, out)
	}
}
