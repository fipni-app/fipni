package backup

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// A scheduled backup is skipped only while nothing has ever happened on the
// install (decision 12). Agents, to-dos, secrets and rule packs are worth
// saving before the first page exists.
func TestAnInstallWithoutPagesIsBackedUpOnceAnythingHappened(t *testing.T) {
	in := newInstall(t)
	s := &Scheduler{Store: in.s, Every: 24 * time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Options: in.options("", 10)}
	backups := func() int {
		all, err := List(in.dir, in.s.InstallID())
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	in.clock = in.clock.Add(time.Minute)
	s.RunDue()
	if n := backups(); n != 0 {
		t.Fatalf("a new install where nothing happened: %d backups", n)
	}

	if _, err := in.s.SetRulePack("mine", "Write short pages.\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.AddTodo(store.Todo{Title: "Read the guide", CreatedBy: "alice"}, 10); err != nil {
		t.Fatal(err)
	}
	in.clock = in.clock.Add(time.Minute)
	s.RunDue()
	if n := backups(); n != 1 {
		t.Fatalf("an install with a rule pack and a to-do, no page: %d backups, want 1", n)
	}
	h, err := in.s.Health()
	if err != nil {
		t.Fatal(err)
	}
	if h.Backup == nil || h.Backup.Kind != Auto || h.Backup.Error != "" || h.Backup.File == "" {
		t.Errorf("the backup is not recorded: %+v", h.Backup)
	}
}
