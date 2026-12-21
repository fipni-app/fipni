package backup

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// damage writes over one part of the database (a table or an index) while the
// install is closed, as a failing disk would, and opens it again.
func (in *install) damage(part string) {
	in.t.Helper()
	check := func(err error) {
		in.t.Helper()
		if err != nil {
			in.t.Fatal(err)
		}
	}
	check(in.s.Close())
	file := filepath.Join(in.data, store.DatabaseName)
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	check(err)
	var page, size int64
	check(db.QueryRow("SELECT rootpage, (SELECT page_size FROM pragma_page_size) FROM sqlite_master WHERE name = ?", part).Scan(&page, &size))
	check(db.Close())
	f, err := os.OpenFile(file, os.O_WRONLY, 0)
	check(err)
	_, err = f.WriteAt(make([]byte, size), (page-1)*size)
	check(errors.Join(err, f.Close()))
	in.open()
}

func (in *install) kept(file string) bool {
	_, err := os.Lstat(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		in.t.Fatal(err)
	}
	return err == nil
}

// A backup of a damaged database is made, is marked as having a problem, and
// pushes out no older one: they may be the only good ones. Its check is the
// health page's latest.
func TestABackupOfADamagedDatabaseKeepsTheOlderOnes(t *testing.T) {
	in := newInstall(t)
	in.fill()
	good := in.backup(Auto, 1)
	if good.Problems != 0 {
		t.Fatalf("a sound install: %+v", good)
	}
	in.damage("todos_created_by")
	before := time.Now()
	marked := in.backup(Auto, 1)
	if marked.Problems != 1 || marked.Manifest.Problems != 1 || len(marked.Removed) != 0 || !in.kept(good.File) {
		t.Fatalf("a backup of a damaged database: %d problem(s), removed %v; the older one kept: %v", marked.Problems, marked.Removed, in.kept(good.File))
	}
	h, err := in.s.Health()
	if err != nil {
		t.Fatal(err)
	}
	if h.Check == nil || h.Check.At.Before(before.Add(-time.Second)) || h.Check.Total != 1 ||
		h.Check.Problems[0] != (store.ProblemInfo{Kind: store.ProblemDatabase, File: store.DatabaseName}) {
		t.Errorf("the latest check: %+v", h.Check)
	}
	if h.Backup == nil || h.Backup.Problems != 1 || h.Backup.Error != "" {
		t.Errorf("the latest backup: %+v", h.Backup)
	}

	// The copy in it is sound, so restoring it gives a sound install.
	_, problems, err := Restore(marked.File, filepath.Join(t.TempDir(), "restored"))
	if err != nil || len(problems) != 0 {
		t.Errorf("restoring it: %v, %+v", err, problems)
	}
}

// Damage in a table stops the copy of the database: the backup fails, says
// so, and the older one is kept. The check it began with is still recorded.
func TestABackupThatCannotCopyTheDatabaseFails(t *testing.T) {
	in := newInstall(t)
	in.fill()
	good := in.backup(Auto, 1)
	in.damage("todos")
	in.clock = in.clock.Add(time.Hour)
	if r, err := Create(in.s, in.options(Auto, 1)); err == nil || !strings.Contains(err.Error(), "copying the database") || r.File != "" {
		t.Fatalf("made a backup: %+v, %v", r, err)
	}
	if all, err := List(in.dir, in.s.InstallID()); err != nil || len(all) != 1 || !in.kept(good.File) {
		t.Errorf("the backups: %+v, %v", all, err)
	}
	h, err := in.s.Health()
	if err != nil {
		t.Fatal(err)
	}
	if h.Check == nil || h.Check.Total != 1 || h.Backup == nil || h.Backup.Error == "" || h.GoodBackup == nil || h.GoodBackup.File != good.File {
		t.Errorf("health: check %+v, backup %+v, good %+v", h.Check, h.Backup, h.GoodBackup)
	}
}
