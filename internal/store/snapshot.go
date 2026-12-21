package store

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/fipni-app/fipni/internal/i18n"
)

// DatabaseName is the database's file name inside the data folder.
const DatabaseName = "fipni.db"

// ensureInstallID gives this data folder a permanent random ID. It travels with
// backups, so one install never removes another's.
func (s *Store) ensureInstallID() error {
	if _, err := s.db.Exec("INSERT OR IGNORE INTO meta (key, value) VALUES ('install_id', ?)", randomHex(16)); err != nil {
		return err
	}
	if err := s.db.QueryRow("SELECT value FROM meta WHERE key = 'install_id'").Scan(&s.installID); err != nil {
		return err
	}
	if !validID(s.installID) {
		return i18n.Err("err_install_id")
	}
	return nil
}

// InstallID identifies this data folder.
func (s *Store) InstallID() string { return s.installID }

// SchemaVersion is the newest database layout this program knows.
func SchemaVersion() int {
	names, _ := fs.Glob(migrationFiles, "migrations/*.sql")
	return len(names)
}

// Contents describes what a snapshot holds.
type Contents struct {
	InstallID string
	Schema    int
	Pages     int // pages in use
	Trashed   int
	Problems  []Problem // what Check found at that moment, and whether the copy of the database is bad
}

// The folders and files, besides the database, that make up a data folder. The
// access token is left out on purpose: a copy of a backup must not let anyone in.
var (
	snapshotDirs  = []string{"pages", "revisions", "trash", "conflicts"}
	snapshotFiles = []string{"config.json"}
)

// Snapshot hands every file of the data folder, and a copy of the database, to
// add. No change can happen until it returns, so files and database are from
// the same moment (safeguard 9). It starts with a full check, which becomes the
// latest one on the health page: a service can run for months after its start.
func (s *Store) Snapshot(add func(name string, content io.Reader) error) (Contents, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := Contents{InstallID: s.installID, Schema: SchemaVersion()}
	var err error
	if c.Problems, err = s.checkAndRecord(); err != nil {
		return c, err
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FILTER (WHERE deleted_at = ''), COUNT(*) FILTER (WHERE deleted_at <> '') FROM pages").Scan(&c.Pages, &c.Trashed); err != nil {
		return c, err
	}

	addFile := func(name string) error {
		f, err := s.root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		return add(name, f)
	}
	for _, dir := range snapshotDirs {
		err := fs.WalkDir(s.root.FS(), dir, func(name string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) && name == dir {
				return nil // conflicts/ may never have been needed
			}
			if err != nil || d.IsDir() || strings.HasPrefix(path.Base(name), tempPrefix) {
				return err
			}
			if !d.Type().IsRegular() {
				return nil // links are never copied; Check reports them
			}
			return addFile(name)
		})
		if err != nil {
			return c, err
		}
	}
	for _, name := range snapshotFiles {
		data, found, err := readFile(s.root, name)
		if err != nil {
			return c, err
		}
		if found {
			if err := add(name, bytes.NewReader(data)); err != nil {
				return c, err
			}
		}
	}

	// The token meter's counts not saved yet (meter.go) go into the copy too:
	// a backup made while Fipni runs would otherwise miss up to a minute.
	if err := s.SaveMeter(); err != nil {
		return c, err
	}
	// VACUUM INTO writes a complete, consistent copy of the database. The
	// temporary name means a leftover is cleared at the next start.
	copyName := tempPrefix + "db-" + randomHex(8)
	defer s.root.Remove(copyName)
	if err := copyDatabase(s.db, s.absolute(copyName)); err != nil {
		return c, i18n.Err("err_copying_database", err)
	}
	if err := s.crash(stepDatabaseCopied); err != nil {
		return c, err
	}
	if !soundDatabase(s.absolute(copyName)) {
		c.Problems = append(c.Problems, Problem{Kind: ProblemDatabaseCopy, File: DatabaseName})
		if err := s.recordCheck(c.Problems, nil); err != nil {
			return c, i18n.Err("err_check_record", err)
		}
	}
	f, err := s.root.Open(copyName)
	if err != nil {
		return c, err
	}
	defer f.Close()
	return c, add(DatabaseName, f)
}

// Export hands each page in use to add, as "<path>.md". It uses the copies Fipni
// saved, so a change made outside Fipni is not exported. It returns the paths it
// had to skip because their saved copy is damaged, and how many it wrote.
func (s *Store) Export(add func(name string, data []byte) error) (skipped []string, written int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.many("deleted_at = ''")
	if err != nil {
		return nil, 0, err
	}
	for _, r := range records {
		data, found, err := readFile(s.root, revisionFile(r.ID, r.Revision))
		if err != nil || !found || fingerprint(data) != r.Hash {
			skipped = append(skipped, r.Path)
			continue
		}
		if err := add(r.Path+".md", data); err != nil {
			return skipped, written, err
		}
		written++
	}
	return skipped, written, nil
}

// Empty reports whether nothing has ever happened on this install: no page,
// not even in the trash, and no line in the activity log. Before M13 it
// looked at pages only, so agents, to-dos, secrets and rule packs went
// unsaved until the first page (found in a review; the maintainer's decision).
func (s *Store) Empty() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var something bool
	err := s.db.QueryRow("SELECT EXISTS (SELECT 1 FROM pages) OR EXISTS (SELECT 1 FROM activity)").Scan(&something)
	return !something, err
}
