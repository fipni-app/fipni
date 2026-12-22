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

// A schedule changed while a backup is being decided on or made does not count
// for that one: the time of the old schedule and the number to keep of the new one
// would together remove backups that neither of them would have.
func TestAScheduleChangedMeanwhile(t *testing.T) {
	for moment := range 4 { // at which look at the clock it changes
		in := newInstall(t)
		in.fill()
		o := in.options("", 10)
		s := &Scheduler{Store: in.s, Every: time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Options: o}
		for range 2 {
			in.clock = in.clock.Add(2 * time.Hour)
			s.RunDue()
		}
		before, err := ListAll(in.dir)
		if err != nil || len(before) != 2 {
			t.Fatalf("%d backups to begin with: %v", len(before), err)
		}
		in.clock = in.clock.Add(2 * time.Hour)
		looks := 0
		s.Options.Now = func() time.Time {
			if looks++; looks == moment+1 {
				s.SetSchedule(0, 1)
			}
			return in.clock
		}
		s.RunDue()
		if looks <= moment {
			t.Fatalf("the clock was looked at %d times only, so nothing was tested", looks)
		}
		after, err := ListAll(in.dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range before {
			if !exists(b.File) {
				t.Errorf("changed at look %d: %s is gone", moment+1, b.File)
			}
		}
		// Changed before the decision, it is off; after it, one more is made.
		if want := map[bool]int{true: 2, false: 3}[moment == 0]; len(after) != want {
			t.Errorf("changed at look %d: %d backups, want %d", moment+1, len(after), want)
		}
	}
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
