package backup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// A person's backup from the web page: made at once by the running scheduler,
// also with scheduled backups off, as a manual one, which is never removed by
// itself. Many at once are made one after the other.
func TestBackupNow(t *testing.T) {
	in := newInstall(t)
	in.fill()
	o := in.options("", 1)
	o.Now = time.Now
	s := &Scheduler{Store: in.s, Options: o, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	early, stopEarly := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stopEarly()
	if _, err := s.BackupNow(early); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("with nobody running: %v", err)
	}

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			r, err := s.BackupNow(context.Background())
			if err != nil || !strings.HasSuffix(r.File, "-manual.zip") || !exists(r.File) || r.Problems != 0 {
				t.Errorf("%+v %v", r, err)
			}
		})
	}
	wg.Wait()
	if all, err := ListAll(in.dir); err != nil || len(all) != 3 {
		t.Errorf("%d backups, want 3: %v", len(all), err)
	}
	if h, err := in.s.Health(); err != nil || h.Backup == nil || h.Backup.Kind != Manual || h.Backup.Error != "" {
		t.Errorf("the health page's record: %+v %v", h.Backup, err)
	}

	// Once the scheduler ended, as when Fipni stops, nobody is left waiting.
	stop()
	<-done
	late, stopLate := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopLate()
	if _, err := s.BackupNow(late); !errors.Is(err, ErrEnding) {
		t.Errorf("after the end: %v", err)
	}
}

// A backup that fails says so to the person who asked, and is recorded.
func TestBackupNowFails(t *testing.T) {
	in := newInstall(t)
	in.fill()
	blocker := t.TempDir() + "/a-file"
	write(t, blocker, "")
	o := in.options("", 1)
	o.Dir = blocker + "/impossible"
	s := &Scheduler{Store: in.s, Options: o, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	if _, err := s.BackupNow(context.Background()); err == nil {
		t.Error("no error")
	}
	if h, err := in.s.Health(); err != nil || h.Backup == nil || h.Backup.Error == "" {
		t.Errorf("not recorded: %+v %v", h.Backup, err)
	}
}
