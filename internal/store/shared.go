package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// ErrNotShared means a folder was not shared with that agent.
var ErrNotShared = i18n.Err("err_not_shared")

// SharedFolder says that a person shared a folder with an agent.
type SharedFolder struct {
	Folder string // its path, without a closing "/"
	Agent  string
	Since  time.Time
}

// SharedFolders lists every shared folder and agent, by folder, then by agent.
func (a *Access) SharedFolders() ([]SharedFolder, error) {
	rows, err := a.db.Query("SELECT folder, agent, since FROM shared_folders ORDER BY folder, agent")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SharedFolder{}
	for rows.Next() {
		var f SharedFolder
		var since int64
		if err := rows.Scan(&f.Folder, &f.Agent, &since); err != nil {
			return nil, err
		}
		f.Since = fromNanos(since)
		out = append(out, f)
	}
	return out, rows.Err()
}

// ShareFolder shares a folder with an agent, and logs it. It says whether that
// changed anything. internal/core has checked the folder and the agent.
func (a *Access) ShareFolder(folder, agent string) (changed bool, err error) {
	err = a.change(func(tx *sql.Tx) error {
		now := a.now()
		result, err := tx.Exec("INSERT INTO shared_folders (folder, agent, since) VALUES (?, ?, ?) ON CONFLICT DO NOTHING",
			folder, agent, now.UnixNano())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		changed = true
		return logEntry(tx, now, Entry{Agent: Person, Action: "share_on", Path: folder, Detail: agent})
	})
	return changed, err
}

// UnshareFolder stops sharing a folder with an agent, and logs it.
func (a *Access) UnshareFolder(folder, agent string) error {
	return a.change(func(tx *sql.Tx) error {
		result, err := tx.Exec("DELETE FROM shared_folders WHERE folder = ? AND agent = ?", folder, agent)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrNotShared, err)
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "share_off", Path: folder, Detail: agent})
	})
}
