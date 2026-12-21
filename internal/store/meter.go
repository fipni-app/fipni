package store

// MeterDay is one agent's traffic through Fipni on one day, in characters.
type MeterDay struct {
	Agent    string
	Day      string // YYYY-MM-DD, on this computer's clock
	CharsIn  int64  // in what the agent sent
	CharsOut int64  // in what Fipni sent back
}

// dayLayout is how a day is written in the token meter.
const dayLayout = "2006-01-02"

// AddToMeter adds one request's characters to an agent's count for today, as
// this computer's clock has it: the person reads the meter by their own days.
func (a *Access) AddToMeter(agent string, charsIn, charsOut int64) error {
	_, err := a.db.Exec(`INSERT INTO token_meter (agent, day, chars_in, chars_out) VALUES (?, ?, ?, ?)
		ON CONFLICT (agent, day) DO UPDATE SET chars_in = chars_in + excluded.chars_in, chars_out = chars_out + excluded.chars_out`,
		agent, a.now().Local().Format(dayLayout), charsIn, charsOut)
	return err
}

// Meter returns the counts from the last `days` days, today included, newest
// day first and agents in name order within a day.
func (a *Access) Meter(days int) ([]MeterDay, error) {
	since := a.now().Local().AddDate(0, 0, 1-days).Format(dayLayout)
	rows, err := a.db.Query("SELECT agent, day, chars_in, chars_out FROM token_meter WHERE day >= ? ORDER BY day DESC, agent", since)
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
		out = append(out, d)
	}
	return out, rows.Err()
}
