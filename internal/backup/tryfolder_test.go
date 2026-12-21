package backup

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// At start, Fipni tries the backup folder: it makes it, lists it and writes a
// file there. A folder that fails is recorded like a failed scheduled backup,
// so the health page shows it at once; Fipni starts all the same (decision 6).
func TestTryFolderAtStart(t *testing.T) {
	in := newInstall(t)

	// A folder that can be used: it is made, nothing is left in it, and
	// nothing is recorded.
	if err := TryFolder(in.s, in.options(Auto, 1)); err != nil {
		t.Fatalf("a usable folder: %v", err)
	}
	if entries, err := os.ReadDir(in.dir); err != nil || len(entries) != 0 {
		t.Fatalf("the folder after the try: %v %v", entries, err)
	}
	if h, err := in.s.Health(); err != nil || h.Backup != nil {
		t.Fatalf("a usable folder was recorded: %+v %v", h.Backup, err)
	}
	made := in.backup(Manual, 1)

	cases := []struct {
		name  string
		setup func(t *testing.T) string
		unix  bool
	}{
		{"cannot be made", func(t *testing.T) string {
			blocker := filepath.Join(t.TempDir(), "a-file")
			write(t, blocker, "")
			return filepath.Join(blocker, "backups")
		}, false},
		{"cannot be written", func(t *testing.T) string {
			dir := filepath.Join(t.TempDir(), "read-only")
			if err := os.Mkdir(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) })
			return dir
		}, true},
		{"cannot be listed", func(t *testing.T) string {
			dir := filepath.Join(t.TempDir(), "unlistable")
			if err := os.Mkdir(dir, 0o300); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) })
			return dir
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.unix && (runtime.GOOS == "windows" || os.Geteuid() == 0) {
				t.Skip("needs Unix permissions that apply to this user")
			}
			in.clock = in.clock.Add(time.Hour)
			o := in.options(Auto, 1)
			o.Dir = c.setup(t)
			err := TryFolder(in.s, o)
			if err == nil || !strings.Contains(err.Error(), "backups cannot be made in the backup folder "+o.Dir) {
				t.Fatalf("the try said %v", err)
			}
			h, herr := in.s.Health()
			if herr != nil {
				t.Fatal(herr)
			}
			want := store.BackupResult{At: in.clock, Kind: Auto, Error: err.Error()}
			if h.Backup == nil || *h.Backup != want {
				t.Errorf("recorded %+v, want %+v", h.Backup, want)
			}
			if h.GoodBackup == nil || h.GoodBackup.File != made.File {
				t.Errorf("the latest good backup was lost: %+v", h.GoodBackup)
			}
		})
	}
}
