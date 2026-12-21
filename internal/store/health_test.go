package store

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Every full check keeps its outcome for the health page: when, and what it
// found, at most MaxStoredProblems of them with the full count; a check that
// cannot finish keeps why. Nothing recorded reads as nothing, not as "all is
// well".
func TestCheckKeepsItsOutcome(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.FixedZone("EST", -5*3600))
	s.now = func() time.Time { return clock }
	if h := must[Health](t)(s.Health()); h.Check != nil || h.Backup != nil || h.GoodBackup != nil {
		t.Fatalf("a new install has a recorded health: %+v", h)
	}

	must[[]Problem](t)(s.Check())
	c := must[Health](t)(s.Health()).Check
	if c == nil || !c.At.Equal(clock) || c.At.Location() != time.UTC || c.Total != 0 || len(c.Problems) != 0 || c.Error != "" {
		t.Fatalf("a clean check: %+v", c)
	}

	for i := range MaxStoredProblems + 1 {
		if err := os.WriteFile(filepath.Join(dir, "pages", fmt.Sprintf("stray-%03d.md", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	clock = clock.Add(time.Hour)
	must[[]Problem](t)(s.Check())
	c = must[Health](t)(s.Health()).Check
	if c == nil || !c.At.Equal(clock) || c.Total != MaxStoredProblems+1 || len(c.Problems) != MaxStoredProblems ||
		c.Problems[0] != (ProblemInfo{Kind: ProblemUnknown, File: "pages/stray-000.md"}) || c.Error != "" {
		t.Fatalf("a check with problems: %+v", c)
	}

	// A folder the check cannot read: it does not finish, and says why.
	locked := filepath.Join(dir, "pages", "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o700) })
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions that apply to this user")
	}
	clock = clock.Add(time.Hour)
	if _, err := s.Check(); err == nil {
		t.Fatal("the check finished without reading a folder")
	}
	c = must[Health](t)(s.Health()).Check
	if c == nil || !c.At.Equal(clock) || c.Error == "" {
		t.Fatalf("a check that could not finish: %+v", c)
	}
}

// Every backup attempt is kept, and the latest good one apart from it: a
// failure, or a backup made with an error, never hides when the last good
// one was made.
func TestBackupOutcomesAreKept(t *testing.T) {
	s := open(t, t.TempDir())
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.FixedZone("EST", -5*3600))
	good := BackupResult{At: at, Kind: "auto", File: "/b/one.zip"}
	if err := s.RecordBackup(good); err != nil {
		t.Fatal(err)
	}
	h := must[Health](t)(s.Health())
	if h.Backup == nil || *h.Backup != (BackupResult{At: at.UTC(), Kind: "auto", File: "/b/one.zip"}) || h.Backup.At.Location() != time.UTC ||
		h.GoodBackup == nil || *h.GoodBackup != *h.Backup {
		t.Fatalf("after a good backup: %+v", h)
	}

	for _, bad := range []BackupResult{
		{At: at.Add(time.Hour), Kind: "auto", Error: "disk full"},
		{At: at.Add(2 * time.Hour), Kind: "auto", File: "/b/two.zip", Error: "old ones could not be removed"},
		{At: at.Add(3 * time.Hour), Kind: "manual"}, // no file, and no error to say why
	} {
		if err := s.RecordBackup(bad); err != nil {
			t.Fatal(err)
		}
		h = must[Health](t)(s.Health())
		if h.Backup == nil || *h.Backup != (BackupResult{At: bad.At.UTC(), Kind: bad.Kind, File: bad.File, Error: bad.Error}) ||
			h.GoodBackup == nil || h.GoodBackup.File != "/b/one.zip" {
			t.Errorf("after %+v: %+v", bad, h)
		}
	}
}
