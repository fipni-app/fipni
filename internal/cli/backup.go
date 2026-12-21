package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// backupOptions reads the backup settings for a data folder.
func backupOptions(dir string) (config.Config, backup.Options, error) {
	settings, err := config.Load(dir)
	if err != nil {
		return settings, backup.Options{}, err
	}
	folder, err := settings.BackupFolder(dir)
	return settings, backup.Options{DataDir: dir, Dir: folder, Keep: settings.BackupKeep, Version: Version(), Now: time.Now}, err
}

func (e env) backedUp(r backup.Result) {
	e.say("backup_done", r.File)
	if r.Problems > 0 {
		e.say("backup_problems", r.Problems)
	}
}

// backupNow is "fipni backup".
func (e env) backupNow(ctx context.Context, args []string) int {
	dir, _, ok := e.parse("backup", args, 0)
	if !ok {
		return exitUsage
	}
	s, err := openExisting(dir)
	var result backup.Result
	switch {
	case errors.Is(err, store.ErrInUse):
		// A server is running: ask it to make the backup.
		result, err = backup.Request(ctx, dir, 15*time.Second)
	case err == nil:
		defer s.Close()
		var o backup.Options
		if _, o, err = backupOptions(dir); err == nil {
			o.Kind = backup.Manual
			result, err = backup.Create(s, o)
		}
	}
	if errors.Is(err, backup.ErrNoAnswer) {
		fmt.Fprintln(e.stderr, e.text.T("backup_no_answer"))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	e.backedUp(result)
	return exitOK
}

// backups is "fipni backups": what is in the backup folder, each one checked.
// It works while the server runs, and after the data folder is gone.
func (e env) backups(args []string) int {
	dir, _, ok := e.parse("backups", args, 0)
	if !ok {
		return exitUsage
	}
	_, o, err := backupOptions(dir)
	if err != nil {
		return e.failed(err)
	}
	all, err := backup.ListAll(o.Dir)
	if err != nil {
		return e.failed(err)
	}
	if len(all) == 0 {
		e.say("backups_none", o.Dir)
		return exitOK
	}
	e.say("backups_in", o.Dir)
	code := exitOK
	for _, b := range all {
		name := filepath.Base(b.File)
		m, err := backup.Verify(b.File)
		if err != nil {
			fmt.Fprintf(e.stdout, "  %s  %s\n", name, e.text.T("backup_damaged", e.text.Error(err)))
			code = exitFailed
			continue
		}
		fmt.Fprintf(e.stdout, "  %s  %s\n", name, e.text.T("backup_line", m.Pages, m.Trashed, m.Problems))
	}
	return code
}

// restore is "fipni restore BACKUP".
func (e env) restore(args []string) int {
	dir, rest, ok := e.parse("restore", args, 1)
	if !ok {
		return exitUsage
	}
	m, problems, err := backup.Restore(rest[0], dir)
	if errors.Is(err, backup.ErrNotEmpty) {
		fmt.Fprintln(e.stderr, e.text.T("restore_not_empty", dir))
		return exitFailed
	}
	if err != nil {
		return e.failed(err)
	}
	e.say("restore_done", dir, m.Pages, m.Trashed)
	e.report(problems)
	e.say("restore_token")
	// A backup never holds the unlock key, so restored secrets start locked.
	if a, err := store.OpenAccess(dir); err == nil {
		if state, err := core.SecretsState(a, loadUnlock(dir)); err == nil && state == core.SecretsLocked {
			e.say("restore_secrets")
		}
		a.Close()
	}
	if len(problems) > 0 {
		return exitFailed
	}
	return exitOK
}

// export is "fipni export DESTINATION".
func (e env) export(args []string) int {
	dir, rest, ok := e.parse("export", args, 1)
	if !ok {
		return exitUsage
	}
	s, err := openExisting(dir)
	if err != nil {
		return e.failed(err)
	}
	defer s.Close()
	out, err := backup.Export(s, dir, rest[0], time.Now())
	if err != nil {
		return e.failed(err)
	}
	e.say("export_done", out.Pages, rest[0])
	for _, p := range out.Skipped {
		e.say("export_skipped", p)
	}
	if len(out.Skipped) > 0 {
		return exitFailed
	}
	return exitOK
}
