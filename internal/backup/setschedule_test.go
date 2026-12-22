package backup

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

// The time between backups and how many are kept can change while the
// scheduler runs: on, off, more often, and fewer kept.
func TestSetSchedule(t *testing.T) {
	in := newInstall(t)
	in.fill()
	s := &Scheduler{Store: in.s, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Options: in.options("", 10)}
	step := func(pass time.Duration, want int, why string) {
		t.Helper()
		in.clock = in.clock.Add(pass)
		s.RunDue()
		if all, err := ListAll(in.dir); err != nil || len(all) != want {
			t.Errorf("%s: %d backups, want %d: %v", why, len(all), want, err)
		}
	}
	step(time.Hour, 0, "off")
	s.SetSchedule(24*time.Hour, 10)
	step(time.Hour, 1, "turned on")
	step(6*time.Hour, 1, "not due yet")
	s.SetSchedule(6*time.Hour, 10)
	step(0, 2, "every 6 hours from now on")
	step(6*time.Hour, 3, "6 hours later")
	s.SetSchedule(6*time.Hour, 2)
	step(6*time.Hour, 2, "only 2 kept")
	s.SetSchedule(0, 2)
	step(100*time.Hour, 2, "turned off")
}

// Changing it while Run works is safe (the race detector looks at this), and
// Run follows it.
func TestSetScheduleWhileRunning(t *testing.T) {
	in := newInstall(t)
	in.fill()
	o := in.options("", 3)
	var tick int64
	base := in.clock
	o.Now = func() time.Time { tick++; return base.Add(time.Duration(tick) * time.Hour) } // only Run asks
	s := &Scheduler{Store: in.s, Options: o, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	s.SetSchedule(time.Hour, 2)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if all, err := ListAll(in.dir); err == nil && len(all) > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no backup after scheduled backups were turned on")
		}
	}
}
