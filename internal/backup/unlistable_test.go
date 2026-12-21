package backup

import (
	"io"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Before each scheduled backup Fipni lists the backup folder to see whether
// one is due. A folder that cannot be listed is recorded like a failed
// backup, so the health page shows it, not only the log.
func TestAFailedLookBeforeABackupIsRecorded(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions that apply to this user")
	}
	in := newInstall(t)
	in.fill()
	made := in.backup(Manual, 1)
	s := &Scheduler{Store: in.s, Every: 24 * time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Options: in.options("", 10)}

	// The folder can be written in, but not listed.
	if err := os.Chmod(in.dir, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(in.dir, 0o700) })
	in.clock = in.clock.Add(time.Hour)
	s.RunDue()
	h, err := in.s.Health()
	if err != nil {
		t.Fatal(err)
	}
	if h.Backup == nil || !h.Backup.At.Equal(in.clock) || h.Backup.Kind != Auto || h.Backup.File != "" ||
		!strings.Contains(h.Backup.Error, "could not tell whether a backup is due") || !strings.Contains(h.Backup.Error, "permission denied") {
		t.Fatalf("after a failed look: %+v", h.Backup)
	}
	if h.GoodBackup == nil || h.GoodBackup.File != made.File {
		t.Errorf("the latest good backup was lost: %+v", h.GoodBackup)
	}

	// It still waits before trying again, and then makes the backup once the
	// folder can be listed.
	if err := os.Chmod(in.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	in.clock = in.clock.Add(time.Minute)
	s.RunDue()
	if all, _ := List(in.dir, in.s.InstallID()); len(all) != 1 {
		t.Fatalf("tried again at once: %d backups", len(all))
	}
	in.clock = in.clock.Add(retryAfter)
	s.RunDue()
	if h, err = in.s.Health(); err != nil {
		t.Fatal(err)
	}
	if h.Backup == nil || h.Backup.Error != "" || h.Backup.Kind != Auto || h.Backup.File == "" || *h.GoodBackup != *h.Backup {
		t.Errorf("after the folder came back: %+v %+v", h.Backup, h.GoodBackup)
	}
}
