package store

import (
	"database/sql"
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
	_, err = db.Exec("DROP TABLE auto_readers; DROP TABLE shared_folders; ALTER TABLE secrets DROP COLUMN run_allowed; DROP TABLE tidy_dismissed; DROP TABLE ai_chunks; DROP TABLE ai_vectors; DROP TABLE web_logins; DROP TABLE web_sessions; DROP TABLE token_meter; PRAGMA user_version = 12")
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
