package store

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

// MeterDay is one agent's traffic through Fipni on one day, in characters.
type MeterDay struct {
	Agent    string
	Day      string // YYYY-MM-DD, on this computer's clock
	CharsIn  int64  // in what the agent sent
	CharsOut int64  // in what Fipni sent back
}

// dayLayout is how a day is written in the token meter.
const dayLayout = "2006-01-02"

// MeterEvery is how often the server saves the token meter (KeepMeter).
const MeterEvery = time.Minute

// meterKey is one agent on one day.
type meterKey struct{ agent, day string }

// meterBuffer is the token meter's counts not saved yet. Every request with
// a key adds to the meter, reads included, so the counts are added up in
// memory and saved in one write a minute, and when Fipni stops, instead of a
// write to disk at the end of every request (open question 38). mu also
// keeps a save and a read of the meter from running at once, so that a read
// never counts a number twice or misses one being saved.
type meterBuffer struct {
	mu      sync.Mutex
	pending map[meterKey]MeterDay
}

// AddToMeter adds one request's characters to an agent's count for today, as
// this computer's clock has it: the person reads the meter by their own days.
// It is kept in memory until SaveMeter.
func (a *Access) AddToMeter(agent string, charsIn, charsOut int64) error {
	key := meterKey{agent, a.now().Local().Format(dayLayout)}
	a.meter.mu.Lock()
	defer a.meter.mu.Unlock()
	if a.meter.pending == nil {
		a.meter.pending = map[meterKey]MeterDay{}
	}
	d := a.meter.pending[key]
	d.Agent, d.Day = key.agent, key.day
	d.CharsIn += charsIn
	d.CharsOut += charsOut
	a.meter.pending[key] = d
	return nil
}

// SaveMeter writes the counts kept in memory to the database, in one
// transaction. If it fails they stay in memory, for the next try.
func (a *Access) SaveMeter() error {
	a.meter.mu.Lock()
	defer a.meter.mu.Unlock()
	if len(a.meter.pending) == 0 {
		return nil
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, d := range a.meter.pending {
		if _, err := tx.Exec(`INSERT INTO token_meter (agent, day, chars_in, chars_out) VALUES (?, ?, ?, ?)
			ON CONFLICT (agent, day) DO UPDATE SET chars_in = chars_in + excluded.chars_in, chars_out = chars_out + excluded.chars_out`,
			d.Agent, d.Day, d.CharsIn, d.CharsOut); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	clear(a.meter.pending)
	return nil
}

// KeepMeter saves the token meter every `every` until ctx ends, and once more
// then. A failure is given to failed and tried again at the next save.
func (a *Access) KeepMeter(ctx context.Context, every time.Duration, failed func(error)) {
	save := func() {
		if err := a.SaveMeter(); err != nil {
			failed(err)
		}
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			save()
			return
		case <-tick.C:
			save()
		}
	}
}

// Meter returns the counts from the last `days` days, today included, newest
// day first and agents in name order within a day. It includes the counts
// not saved yet.
func (a *Access) Meter(days int) ([]MeterDay, error) {
	since := a.now().Local().AddDate(0, 0, 1-days).Format(dayLayout)
	a.meter.mu.Lock()
	defer a.meter.mu.Unlock()
	rows, err := a.db.Query("SELECT agent, day, chars_in, chars_out FROM token_meter WHERE day >= ?", since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MeterDay{}
	for rows.Next() {
		var d MeterDay
		if err := rows.Scan(&d.Agent, &d.Day, &d.CharsIn, &d.CharsOut); err != nil {
			return nil, err
		}
		if p, ok := a.meter.pending[meterKey{d.Agent, d.Day}]; ok {
			d.CharsIn += p.CharsIn
			d.CharsOut += p.CharsOut
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	saved := len(out)
	for key, p := range a.meter.pending {
		if key.day >= since && !slices.ContainsFunc(out[:saved], func(d MeterDay) bool { return d.Agent == key.agent && d.Day == key.day }) {
			out = append(out, p)
		}
	}
	// Saved counts and those not saved yet, in one order: newest day first,
	// then agents by name.
	slices.SortFunc(out, func(x, y MeterDay) int {
		if c := strings.Compare(y.Day, x.Day); c != 0 {
			return c
		}
		return strings.Compare(x.Agent, y.Agent)
	})
	return out, nil
}
