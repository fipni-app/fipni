package settings

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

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

// LatestBackup is this install's newest backup in the backup folder. One dated in
// the future (the clock was wrong) does not count, as for the schedule: it would
// be the newest one until that day.
func (m *Manager) LatestBackup() (latest backup.Info, found bool, err error) {
	all, err := backup.List(m.Backups.Options.Dir, m.Backups.Store.InstallID())
	if err != nil {
		return backup.Info{}, false, err
	}
	now := m.Backups.Options.Now()
	for _, b := range slices.Backward(all) {
		if !b.Created.After(now) {
			return b, true, nil
		}
	}
	return backup.Info{}, false, nil
}

// OpenLatestBackup opens the newest backup, to send it to the person. Which
// file that is comes from Fipni's own list, never from the request, and it is
// opened inside the backup folder only: a link that leads out of it, put there
// meanwhile, is refused. All of it is checked first, and that it is this
// install's: a damaged one is an error and never an older one instead, which the
// person would take for the newest. confirmed is asked last whether what the
// person confirmed the download with still holds; its error refuses it.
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
	name := filepath.Base(latest.File)
	opened, err := root.Open(name)
	if err != nil {
		return nil, latest, err
	}
	info, err := opened.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fs.ErrInvalid
	}
	if err == nil {
		latest.Size = info.Size()
		err = m.checkBackup(opened, latest.Size, name)
	}
	if err == nil {
		err = confirmed()
	}
	if err == nil {
		err = m.Service.PersonLog("backup_downloaded", name)
	}
	if err != nil {
		opened.Close()
		return nil, latest, err
	}
	return opened, latest, nil
}

// checkBackup reads a whole backup and checks it. It gives up when Fipni is asked
// to stop.
func (m *Manager) checkBackup(file io.ReaderAt, size int64, name string) error {
	manifest, err := backup.VerifyOpen(untilStopped{file, m.Ending()}, size)
	if m.Ending().Err() != nil {
		return i18n.Err("err_backup_send_ending")
	}
	if err == nil && manifest.InstallID != m.Backups.Store.InstallID() {
		err = i18n.Err("err_backup_other_install", backup.ErrBad)
	}
	if err != nil {
		return i18n.Err("err_backup_latest_bad", name, err)
	}
	return nil
}

// untilStopped is a file that cannot be read any more once Fipni is asked to stop.
type untilStopped struct {
	io.ReaderAt
	running context.Context
}

func (u untilStopped) ReadAt(p []byte, at int64) (int, error) {
	if err := u.running.Err(); err != nil {
		return 0, err
	}
	return u.ReaderAt.ReadAt(p, at)
}
