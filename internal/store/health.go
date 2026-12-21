package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Fipni keeps the outcome of its latest check and backups in the meta table,
// for the health page (M9; open question 11: before, a failed backup showed
// only in the log). They are facts about this install, like its ID, so they
// need no table of their own, and an older Fipni simply ignores them.
const (
	metaCheck      = "health_check"       // the latest full check
	metaBackup     = "health_backup"      // the latest backup attempt, made or failed
	metaBackupGood = "health_backup_good" // the latest backup that was made
)

// MaxStoredProblems is how many of a check's problems are kept; Total counts
// them all. A folder full of stray files should not fill the database.
const MaxStoredProblems = 100

// CheckResult is the outcome of a full check (safeguard 5).
type CheckResult struct {
	At       time.Time     `json:"at"`
	Problems []ProblemInfo `json:"problems"` // at most MaxStoredProblems
	Total    int           `json:"total"`    // how many problems there were
	// Error is set when the check could not finish, so it says nothing
	// about the files.
	Error string `json:"error,omitempty"`
}

// ProblemInfo is a Problem as it is kept.
type ProblemInfo struct {
	Kind string `json:"kind"`
	File string `json:"file"`
	ID   string `json:"id,omitempty"`
}

// BackupResult is the outcome of one backup attempt.
type BackupResult struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`           // auto or manual
	File string    `json:"file,omitempty"` // set when the backup file was made
	// Problems is how many problems the data had: such a backup is made, but
	// older ones are kept.
	Problems int `json:"problems,omitempty"`
	// Error is set when something went wrong. A backup can be made and still
	// have an error, when old ones could not be removed.
	Error string `json:"error,omitempty"`
}

// Health is what Fipni knows about its own state. A nil field means nothing is
// recorded yet (no check or backup since this version), not that all is well.
type Health struct {
	Check *CheckResult
	// Backup is the latest attempt; GoodBackup the latest that was made
	// without an error, which may be older.
	Backup, GoodBackup *BackupResult
}

// LogLines counts the lines of the activity log, everyone's together.
func (a *Access) LogLines() (n int, err error) {
	err = a.db.QueryRow("SELECT COUNT(*) FROM activity").Scan(&n)
	return n, err
}

// Health reads the latest check and backups.
func (a *Access) Health() (Health, error) {
	var h Health
	var check CheckResult
	var backup, good BackupResult
	for key, into := range map[string]any{metaCheck: &check, metaBackup: &backup, metaBackupGood: &good} {
		var value string
		err := a.db.QueryRow("SELECT value FROM meta WHERE key = ?", key).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return Health{}, err
		}
		if err := json.Unmarshal([]byte(value), into); err != nil {
			return Health{}, err
		}
		switch key {
		case metaCheck:
			h.Check = &check
		case metaBackup:
			h.Backup = &backup
		case metaBackupGood:
			h.GoodBackup = &good
		}
	}
	return h, nil
}

// recordCheck keeps the outcome of a full check.
func (s *Store) recordCheck(problems []Problem, checkErr error) error {
	r := CheckResult{At: s.now().UTC(), Problems: []ProblemInfo{}, Total: len(problems)}
	for _, p := range problems[:min(len(problems), MaxStoredProblems)] {
		r.Problems = append(r.Problems, ProblemInfo(p))
	}
	if checkErr != nil {
		r.Error = checkErr.Error()
	}
	return s.setMeta(metaCheck, r)
}

// RecordBackup keeps the outcome of a backup attempt. internal/backup calls it
// for every attempt, scheduled or asked for.
func (a *Access) RecordBackup(r BackupResult) error {
	r.At = r.At.UTC()
	if err := a.setMeta(metaBackup, r); err != nil {
		return err
	}
	if r.Error != "" || r.File == "" {
		return nil
	}
	return a.setMeta(metaBackupGood, r)
}

func (a *Access) setMeta(key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = a.db.Exec("INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, string(data))
	return err
}
