package store

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The token meter adds up each agent's characters per day, on this
// computer's clock: at 9 pm in New York it is already the next day in UTC,
// but the person reads the meter by their own days.
func TestMeterCountsPerAgentPerLocalDay(t *testing.T) {
	saved := time.Local
	time.Local = time.FixedZone("New York", -5*3600)
	t.Cleanup(func() { time.Local = saved })

	s := open(t, t.TempDir())
	clock := time.Date(2026, 3, 1, 21, 0, 0, 0, time.Local) // 02:00 on 2 March in UTC
	s.Access.now = func() time.Time { return clock.UTC() }

	if got := must[[]MeterDay](t)(s.Meter(7)); len(got) != 0 {
		t.Fatalf("a new install has counts: %+v", got)
	}
	for _, add := range []struct {
		agent   string
		in, out int64
	}{{"bob", 10, 100}, {"alice", 1, 2}, {"bob", 5, 50}} {
		if err := s.AddToMeter(add.agent, add.in, add.out); err != nil {
			t.Fatal(err)
		}
	}
	clock = clock.Add(4 * time.Hour) // 1 am on 2 March here
	if err := s.AddToMeter("bob", 7, 70); err != nil {
		t.Fatal(err)
	}

	want := []MeterDay{
		{Agent: "bob", Day: "2026-03-02", CharsIn: 7, CharsOut: 70},
		{Agent: "alice", Day: "2026-03-01", CharsIn: 1, CharsOut: 2},
		{Agent: "bob", Day: "2026-03-01", CharsIn: 15, CharsOut: 150},
	}
	if got := must[[]MeterDay](t)(s.Meter(2)); !slices.Equal(got, want) {
		t.Errorf("two days:\n got %+v\nwant %+v", got, want)
	}
	// One day is today only.
	if got := must[[]MeterDay](t)(s.Meter(1)); !slices.Equal(got, want[:1]) {
		t.Errorf("today: %+v", got)
	}
}

// A data folder from before M9 gets the token meter.
func TestUpgradeAddsTheTokenMeter(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "fipni.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; DROP TABLE token_meter; PRAGMA user_version = 12")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	s = open(t, dir)
	if err := s.AddToMeter("alice", 1, 2); err != nil {
		t.Fatal(err)
	}
	if got := must[[]MeterDay](t)(s.Meter(1)); len(got) != 1 || got[0].CharsOut != 2 {
		t.Errorf("after the upgrade: %+v", got)
	}
}

// saved reads the token meter as the database has it, without what is kept
// in memory.
func saved(t *testing.T, a *Access) []MeterDay {
	t.Helper()
	rows, err := a.db.Query("SELECT agent, day, chars_in, chars_out FROM token_meter ORDER BY day DESC, agent")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []MeterDay
	for rows.Next() {
		var d MeterDay
		if err := rows.Scan(&d.Agent, &d.Day, &d.CharsIn, &d.CharsOut); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

// A request does not write the token meter to disk: its counts are added up
// in memory, and saved in one write. Reading the meter includes the counts
// not saved yet, and never counts one twice.
func TestMeterIsSavedInBatches(t *testing.T) {
	s := open(t, t.TempDir())
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	s.Access.now = func() time.Time { return clock }
	day := clock.Format(dayLayout)
	for range 3 {
		if err := s.AddToMeter("bob", 10, 100); err != nil {
			t.Fatal(err)
		}
	}
	if got := saved(t, s.Access); len(got) != 0 {
		t.Errorf("written to disk at once: %+v", got)
	}
	want := []MeterDay{{Agent: "bob", Day: day, CharsIn: 30, CharsOut: 300}}
	if got := must[[]MeterDay](t)(s.Meter(1)); !slices.Equal(got, want) {
		t.Errorf("before saving: %+v", got)
	}
	if err := s.SaveMeter(); err != nil {
		t.Fatal(err)
	}
	if got := saved(t, s.Access); !slices.Equal(got, want) {
		t.Errorf("saved: %+v", got)
	}
	if got := must[[]MeterDay](t)(s.Meter(1)); !slices.Equal(got, want) {
		t.Errorf("after saving: %+v", got)
	}

	// Saved and not saved add up, for an agent and a day already saved and
	// for a new one.
	if err := s.AddToMeter("bob", 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.AddToMeter("alice", 3, 4); err != nil {
		t.Fatal(err)
	}
	want = []MeterDay{{Agent: "alice", Day: day, CharsIn: 3, CharsOut: 4}, {Agent: "bob", Day: day, CharsIn: 31, CharsOut: 302}}
	if got := must[[]MeterDay](t)(s.Meter(1)); !slices.Equal(got, want) {
		t.Errorf("saved and not: %+v", got)
	}
	if err := s.SaveMeter(); err != nil {
		t.Fatal(err)
	}
	if got := saved(t, s.Access); !slices.Equal(got, want) {
		t.Errorf("saved twice: %+v", got)
	}
	// Nothing new: nothing is written.
	if err := s.SaveMeter(); err != nil {
		t.Fatal(err)
	}
	if got := saved(t, s.Access); !slices.Equal(got, want) {
		t.Errorf("saved three times: %+v", got)
	}
}

// What is not saved when Fipni stops is saved by closing the store, and by
// closing a separate Access.
func TestMeterIsSavedOnClose(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddToMeter("bob", 5, 50); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	a, err := OpenAccess(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved(t, a); len(got) != 1 || got[0].CharsOut != 50 {
		t.Errorf("after the store closed: %+v", got)
	}
	if err := a.AddToMeter("bob", 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	if got := saved(t, s.Access); len(got) != 1 || got[0].CharsOut != 51 {
		t.Errorf("after the access closed: %+v", got)
	}
}

// KeepMeter saves at every tick and once more when it stops. A save that
// fails is reported and keeps the counts for the next try.
func TestKeepMeter(t *testing.T) {
	s := open(t, t.TempDir())
	if err := s.AddToMeter("bob", 1, 10); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.KeepMeter(ctx, time.Millisecond, func(err error) { t.Errorf("save: %v", err) })
	}()
	deadline := time.Now().Add(10 * time.Second)
	for len(saved(t, s.Access)) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := saved(t, s.Access); len(got) != 1 || got[0].CharsOut != 10 {
		t.Errorf("not saved at a tick: %+v", got)
	}
	cancel()
	<-done

	// The last save happens when it stops, without waiting for a tick.
	if err := s.AddToMeter("bob", 1, 5); err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	s.KeepMeter(ctx, time.Hour, func(err error) { t.Errorf("save: %v", err) })
	if got := saved(t, s.Access); len(got) != 1 || got[0].CharsOut != 15 {
		t.Errorf("not saved when stopping: %+v", got)
	}

	// A failed save is reported, and the counts wait for the next one.
	if err := s.AddToMeter("bob", 1, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("CREATE TRIGGER no_meter BEFORE UPDATE ON token_meter BEGIN SELECT RAISE(ABORT, 'full disk'); END"); err != nil {
		t.Fatal(err)
	}
	var reported error
	s.KeepMeter(ctx, time.Hour, func(err error) { reported = err })
	if reported == nil {
		t.Error("a failed save was not reported")
	}
	if got := must[[]MeterDay](t)(s.Meter(1)); len(got) != 1 || got[0].CharsOut != 22 {
		t.Errorf("the counts were lost: %+v", got)
	}
	if _, err := s.db.Exec("DROP TRIGGER no_meter"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveMeter(); err != nil {
		t.Fatal(err)
	}
	if got := saved(t, s.Access); len(got) != 1 || got[0].CharsOut != 22 {
		t.Errorf("after the failed save: %+v", got)
	}
}

// A backup holds the token meter's counts not saved yet: it is made while
// Fipni runs, and would otherwise miss up to a minute of them.
func TestBackupHoldsTheMeterNotSavedYet(t *testing.T) {
	s := open(t, t.TempDir())
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	s.Access.now = func() time.Time { return clock }
	if err := s.AddToMeter("bob", 10, 100); err != nil {
		t.Fatal(err)
	}
	copied := t.TempDir()
	if _, err := s.Snapshot(func(name string, content io.Reader) error {
		if name != DatabaseName {
			return nil
		}
		data, err := io.ReadAll(content)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(copied, DatabaseName), data, 0o600)
	}); err != nil {
		t.Fatal(err)
	}
	backup, err := OpenAccess(copied)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	want := []MeterDay{{Agent: "bob", Day: clock.Format(dayLayout), CharsIn: 10, CharsOut: 100}}
	if got := saved(t, backup); !slices.Equal(got, want) {
		t.Errorf("in the backup: %+v", got)
	}
}
