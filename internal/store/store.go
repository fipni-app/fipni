// Package store saves pages as Markdown files with a SQLite database beside
// them, and keeps the two in step. Its safeguards are numbered, and the code
// names them: 1 one writer at a time, 2 safe file writes, 3 a note before each
// change, 4 recovery at start, 5 fingerprints, 6 no silent overwrite or delete,
// 7 rebuilding from the files (reindex), 8 crash tests, 9 matched backups.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Errors that callers can tell apart with errors.Is.
var (
	ErrInUse         = i18n.Err("err_in_use")
	ErrNotFound      = i18n.Err("err_no_page")
	ErrExists        = i18n.Err("err_page_exists")
	ErrRevision      = i18n.Err("err_revision")
	ErrBlocked       = i18n.Err("err_blocked")
	ErrOutsideChange = i18n.Err("err_outside_change")
	ErrInvalidPath   = i18n.Err("err_invalid_path")
	ErrInvalidTag    = i18n.Err("err_invalid_tag")
	ErrCannotResolve = i18n.Err("err_cannot_resolve")
)

// ErrOtherPage means the page at a path is not the page a change is for: that
// page has moved or gone to the trash, and another one has taken its path. To
// a caller it is a page that changed (ErrRevision): read again.
var ErrOtherPage = i18n.Err("err_other_page", ErrRevision)

// Page is a record together with its text.
type Page struct {
	Record
	Content string
	// Sources come from the page file's info block, never from the database.
	Sources []Source
	// ChangedOutside is true when the file no longer matches what Fipni saved.
	ChangedOutside bool
}

// Store is an open data folder.
type Store struct {
	// Access is the part about agents and the activity log.
	*Access

	// mu lets one operation happen at a time (safeguard 1).
	mu   sync.Mutex
	root *os.Root
	db   *sql.DB
	lock *os.File
	now  func() time.Time
	// dir is the data folder as an absolute path.
	dir       string
	installID string
	// stood is the copy from before an upgrade that this opening's upgrade
	// found already there (UpgradeCopies).
	stood string

	// crash is set only by tests. If it returns an error for a step, the change
	// stops right there with nothing tidied up, as if the power had been cut.
	crash func(step string) error
}

// Open locks the data folder, finishes or cancels interrupted changes, completes
// the search index and returns the store. Call Check afterwards to compare files and database.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(lock); err != nil {
		lock.Close()
		return nil, err
	}
	s := &Store{lock: lock, now: time.Now, crash: func(string) error { return nil }}
	if err := s.open(dir); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Running says whether a Fipni holds the data folder's lock: the server, or a
// person's command that is changing pages right now. When nobody holds it,
// it is taken and given back at once, so it never waits.
func Running(dir string) (bool, error) {
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // no Fipni has ever opened this folder
	}
	if err != nil {
		return false, err
	}
	defer lock.Close()
	err = lockFile(lock)
	if errors.Is(err, ErrInUse) {
		return true, nil
	}
	return false, err
}

func (s *Store) open(dir string) error {
	var err error
	if s.dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	if s.root, err = os.OpenRoot(dir); err != nil {
		return err
	}
	for _, sub := range []string{"pages", "revisions", "trash"} {
		if err := makeDirs(s.root, sub); err != nil {
			return err
		}
	}
	if s.db, s.stood, err = openDB(s.absolute(DatabaseName)); err != nil {
		return err
	}
	s.Access = &Access{db: s.db, now: func() time.Time { return s.now() }}
	if err := s.removeTempFiles(); err != nil {
		return err
	}
	if err := s.ensureInstallID(); err != nil {
		return err
	}
	if err := s.recover(); err != nil {
		return err
	}
	if err := s.Access.DropExpiredChanges(); err != nil {
		return err
	}
	return s.syncIndex()
}

func (s *Store) absolute(name string) string { return filepath.Join(s.dir, name) }

// Dir is the data folder as an absolute path.
func (s *Store) Dir() string { return s.dir }

// removeTempFiles deletes half-written temporary files left by a crash. They are
// Fipni's own and were never part of a page.
func (s *Store) removeTempFiles() error {
	return fs.WalkDir(s.root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(path.Base(name), tempPrefix) {
			return err
		}
		return s.root.Remove(name)
	})
}

// Close releases the data folder.
func (s *Store) Close() error {
	var errs []error
	if s.db != nil {
		errs = append(errs, s.db.Close())
	}
	if s.root != nil {
		errs = append(errs, s.root.Close())
	}
	errs = append(errs, s.lock.Close())
	return errors.Join(errs...)
}

// --- reading records ---

const columns = "id, path, title, revision, hash, created, updated, deleted_at, tags, owner, backup_owner, updated_by"

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// scanRecord reads the columns of one record, followed by any extra ones.
func scanRecord(row interface{ Scan(...any) error }, extra ...any) (Record, error) {
	var r Record
	var created, updated, deleted, tags string
	into := append([]any{&r.ID, &r.Path, &r.Title, &r.Revision, &r.Hash, &created, &updated, &deleted, &tags,
		&r.Owner, &r.BackupOwner, &r.UpdatedBy}, extra...)
	if err := row.Scan(into...); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(tags), &r.Tags); err != nil {
		return r, err
	}
	for _, t := range []struct {
		from string
		to   *time.Time
	}{{created, &r.Created}, {updated, &r.Updated}, {deleted, &r.DeletedAt}} {
		if t.from == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339Nano, t.from)
		if err != nil {
			return r, err
		}
		*t.to = parsed
	}
	return r, nil
}

func (s *Store) one(where string, args ...any) (Record, error) {
	r, err := scanRecord(s.db.QueryRow("SELECT "+columns+" FROM pages WHERE "+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (s *Store) live(pagePath string) (Record, error) {
	return s.one("path = ? AND deleted_at = ''", pagePath)
}

func (s *Store) byID(id string) (Record, error) { return s.one("id = ?", id) }

// pathOrID finds a page by its path first, then by its ID, which also finds a
// page in the trash. The path comes first: a page's path may be 32 hex digits
// too, and looks just like an ID.
func (s *Store) pathOrID(target string) (Record, error) {
	r, err := s.live(target)
	if errors.Is(err, ErrNotFound) && validID(target) {
		return s.byID(target)
	}
	return r, err
}

func (a *Access) many(where string) ([]Record, error) {
	rows, err := a.db.Query("SELECT " + columns + " FROM pages WHERE " + where + " ORDER BY path, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// List returns every page that is not in the trash.
func (s *Store) List() ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.many("deleted_at = ''")
}

// PagesInUse is List for the commands that open only the database, so they work
// while the server runs.
func (a *Access) PagesInUse() ([]Record, error) { return a.many("deleted_at = ''") }

// Trash returns every page in the trash.
func (s *Store) Trash() ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.many("deleted_at <> ''")
}

// Trashed returns a page in the trash, found by its ID.
func (s *Store) Trashed(id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.byID(id)
	if err == nil && !r.Deleted() {
		return Record{}, ErrNotFound
	}
	return r, err
}

// Get reads the page at a path. If the file was changed outside Fipni, the page
// is still returned when it can be read, marked so the reader knows.
func (s *Store) Get(pagePath string) (Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.live(pagePath)
	if err != nil {
		return Page{}, err
	}
	data, found, err := readFile(s.root, r.file())
	if err != nil {
		return Page{}, err
	}
	if !found {
		return Page{}, i18n.Err("err_file_missing", ErrOutsideChange, r.Path)
	}
	h, content, err := decodePage(data)
	if err != nil {
		return Page{}, i18n.Err("err_file_not_page", ErrOutsideChange, r.Path)
	}
	return Page{Record: r, Content: content, Sources: sources(h), ChangedOutside: fingerprint(data) != r.Hash}, nil
}

// Revisions lists the saved versions of a page, oldest first. It works for
// trashed pages too.
func (s *Store) Revisions(id string) ([]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.byID(id)
	if err != nil {
		return nil, err
	}
	var out []int
	for n := 1; n <= r.Revision; n++ {
		if _, err := s.root.Lstat(revisionFile(id, n)); err == nil {
			out = append(out, n)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	slices.Sort(out)
	return out, nil
}

// Version is one saved version of a page: who saved it and when, read from
// that version's own file, so it survives anything that rebuilds from the
// files. Changes is what the activity log says was done at that version,
// oldest first: what made it (with any approval or undo in its detail), then
// moves, trashing or redaction that kept its number. Pages older than the log
// have none.
type Version struct {
	Revision  int
	UpdatedBy string
	Updated   time.Time
	Changes   []Entry
}

// Versions lists the saved versions of a page, oldest first, with who saved
// each and when. It works for trashed pages too. The log is left to the
// caller (PageLog), as it is the database's and not the files'.
func (s *Store) Versions(id string) ([]Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.byID(id)
	if err != nil {
		return nil, err
	}
	out := []Version{}
	for n := 1; n <= r.Revision; n++ {
		data, found, err := readFile(s.root, revisionFile(id, n))
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		h, _, err := decodePage(data)
		if err != nil {
			return nil, i18n.Err("err_revision_unreadable", ErrOutsideChange, n)
		}
		out = append(out, Version{Revision: n, UpdatedBy: h.UpdatedBy, Updated: h.Updated, Changes: []Entry{}})
	}
	return out, nil
}

// Revision reads one saved version. The returned record describes that version.
func (s *Store) Revision(id string, n int) (Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.byID(id)
	if err != nil {
		return Page{}, err
	}
	if n < 1 || n > r.Revision {
		return Page{}, ErrNotFound
	}
	data, found, err := readFile(s.root, revisionFile(id, n))
	if err != nil {
		return Page{}, err
	}
	if !found {
		return Page{}, ErrNotFound
	}
	h, content, err := decodePage(data)
	if err != nil {
		return Page{}, i18n.Err("err_revision_unreadable", ErrOutsideChange, n)
	}
	r.Revision, r.Title, r.Updated, r.Hash = n, h.Title, h.Updated, fingerprint(data)
	r.Tags = append([]string{}, h.Tags...)
	r.Owner, r.BackupOwner, r.UpdatedBy = h.Owner, h.BackupOwner, h.UpdatedBy
	return Page{Record: r, Content: content, Sources: sources(h)}, nil
}

// sources returns a header's sources, as an empty list rather than none.
func sources(h header) []Source { return append([]Source{}, h.Sources...) }
