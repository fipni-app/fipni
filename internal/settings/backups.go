package settings

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/i18n"
)

// ErrBackingUp means a "Backup now" is still at work: a second click must not
// fill the disk with a second copy of the same.
var ErrBackingUp = i18n.Err("err_backing_up")

// BackupNow makes a backup like "fipni backup" does: at one moment of the data,
// with the token meter saved first, checked before it counts, and never removed
// by itself.
func (m *Manager) BackupNow(ctx context.Context) (backup.Result, error) {
	if !m.backingUp.TryLock() {
		return backup.Result{}, ErrBackingUp
	}
	defer m.backingUp.Unlock()
	return m.Backups.BackupNow(ctx)
}

// LatestBackup is this install's newest backup in the backup folder.
func (m *Manager) LatestBackup() (latest backup.Info, found bool, err error) {
	all, err := backup.List(m.Backups.Options.Dir, m.Backups.Store.InstallID())
	if err != nil || len(all) == 0 {
		return backup.Info{}, false, err
	}
	return all[len(all)-1], true, nil
}

// OpenLatestBackup opens the newest backup, to send it to the person. Which
// file that is comes from Fipni's own list, never from the request, and it is
// opened inside the backup folder only: a link that leads out of it, put there
// meanwhile, is refused. confirmed is asked last whether what the person confirmed
// the download with still holds; its error refuses it.
func (m *Manager) OpenLatestBackup(confirmed func() error) (file fs.File, latest backup.Info, err error) {
	latest, found, err := m.LatestBackup()
	if err == nil && !found {
		err = fs.ErrNotExist
	}
	if err != nil {
		return nil, latest, err
	}
	root, err := os.OpenRoot(m.Backups.Options.Dir)
	if err != nil {
		return nil, latest, err
	}
	defer root.Close()
	opened, err := root.Open(filepath.Base(latest.File))
	if err != nil {
		return nil, latest, err
	}
	info, err := opened.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fs.ErrInvalid
	}
	if err == nil {
		latest.Size = info.Size()
		err = confirmed()
	}
	if err == nil {
		err = m.Service.PersonLog("backup_downloaded", filepath.Base(latest.File))
	}
	if err != nil {
		opened.Close()
		return nil, latest, err
	}
	return opened, latest, nil
}
