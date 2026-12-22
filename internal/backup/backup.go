// Package backup makes, checks, restores and prunes backups, and exports pages.
//
// A backup is one zip file holding the data folder (without the access token)
// and a manifest: a list of every file with its SHA-256 fingerprint.
package backup

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/store"
)

const (
	formatVersion = 1
	manifestName  = "manifest.json"
	maxManifest   = 64 << 20
	partialSuffix = ".partial"

	// Auto is a scheduled backup, the only kind Fipni ever removes.
	Auto = "auto"
	// Manual is a backup a person asked for.
	Manual = "manual"

	timeLayout = "20060102T150405.000Z"
)

// ErrBad means a backup file is damaged, incomplete or not a Fipni backup.
var ErrBad = i18n.Err("err_backup_bad")

// FileEntry is one file in a backup.
type FileEntry struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Hash string `json:"sha256"`
}

// Manifest is a backup's table of contents.
type Manifest struct {
	Format       int         `json:"format"`
	FipniVersion string      `json:"fipni_version"`
	Created      time.Time   `json:"created"`
	Kind         string      `json:"kind"`
	InstallID    string      `json:"install_id"`
	Schema       int         `json:"database_schema"`
	Pages        int         `json:"pages"`
	Trashed      int         `json:"trashed"`
	Problems     int         `json:"problems"`
	Files        []FileEntry `json:"files"`
}

// Result describes a finished backup.
type Result struct {
	File     string   `json:"file"`
	Manifest Manifest `json:"-"`
	Problems int      `json:"problems"`
	Removed  []string `json:"removed"` // older automatic backups removed
}

// Info is a backup found in the backup folder.
type Info struct {
	File    string
	Kind    string
	Created time.Time
	Size    int64
	install string
}

// namePattern also takes "fifi-", the start of backups made before the program
// was renamed from Fifi, so that they are still listed and removed in turn.
var namePattern = regexp.MustCompile(`^(?:fipni|fifi)-([0-9a-f]{8})-(\d{8}T\d{6}\.\d{3}Z)-(auto|manual)\.zip$`)

// List returns one install's backups in dir, oldest first.
func List(dir, installID string) ([]Info, error) {
	all, err := ListAll(dir)
	return slices.DeleteFunc(all, func(b Info) bool { return !strings.HasPrefix(installID, b.install) }), err
}

// ListAll returns every Fipni backup in dir, oldest first. Other files are not
// listed.
func ListAll(dir string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Info
	for _, e := range entries {
		m := namePattern.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		created, err := time.Parse(timeLayout, m[2])
		if err != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, Info{File: filepath.Join(dir, e.Name()), Kind: m[3], Created: created, Size: info.Size(), install: m[1]})
	}
	slices.SortFunc(out, func(a, b Info) int { return a.Created.Compare(b.Created) })
	return out, nil
}

// Inside reports whether path is dir or somewhere inside it, following links.
func Inside(path, dir string) (bool, error) {
	p, err := resolve(path)
	if err != nil {
		return false, err
	}
	d, err := resolve(dir)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(d, p)
	if err != nil {
		return false, nil // for example, another drive on Windows
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))), nil
}

// resolve gives the real absolute path. The end of it need not exist yet.
func resolve(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rest := ""
	for {
		real, err := filepath.EvalSymlinks(absolute)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(absolute) == absolute {
			return "", err
		}
		rest = filepath.Join(filepath.Base(absolute), rest)
		absolute = filepath.Dir(absolute)
	}
}

// Options says how to make a backup.
type Options struct {
	DataDir string
	Dir     string // where backups go; must be outside DataDir
	Kind    string // Auto or Manual
	Keep    int    // automatic backups to keep (used after an Auto backup)
	Version string
	Now     func() time.Time
}

// Create makes a backup, reads it back to check it, and only then gives it its
// final name. After an automatic backup it removes the oldest automatic ones.
// Every attempt, made or failed, is recorded for the health page: before, a
// failed backup showed only in the log (open question 11).
func Create(s *store.Store, o Options) (Result, error) {
	result, err := create(s, o)
	record := store.BackupResult{At: o.Now(), Kind: o.Kind, File: result.File, Problems: result.Problems}
	if err != nil {
		record.Error = err.Error()
	}
	if recordErr := s.RecordBackup(record); recordErr != nil {
		err = errors.Join(err, i18n.Err("err_backup_record", recordErr))
	}
	return result, err
}

// TryFolder is the backup folder's test at start: it makes the folder, lists it
// and writes a file there, as a backup would. A failure is recorded for the
// health page like a failed scheduled backup, and returned for the start to
// report; Fipni starts all the same (the maintainer's decision), and the next
// good backup replaces the record.
func TryFolder(s *store.Store, o Options) error {
	err := tryFolder(o.Dir)
	if err == nil {
		return nil
	}
	err = i18n.Err("err_backup_folder_unusable", o.Dir, err)
	if recordErr := s.RecordBackup(store.BackupResult{At: o.Now(), Kind: Auto, Error: err.Error()}); recordErr != nil {
		err = errors.Join(err, i18n.Err("err_backup_record", recordErr))
	}
	return err
}

func tryFolder(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := os.ReadDir(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "fipni-*"+partialSuffix)
	if err != nil {
		return err
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

func create(s *store.Store, o Options) (Result, error) {
	var none Result
	if inside, err := Inside(o.Dir, o.DataDir); err != nil {
		return none, err
	} else if inside {
		return none, i18n.Err("err_backup_folder_inside", o.Dir)
	}
	if o.Kind != Auto && o.Kind != Manual {
		return none, fmt.Errorf("unknown kind of backup %q", o.Kind)
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return none, err
	}
	removeAbandoned(o.Dir, o.Now())
	temp, err := os.CreateTemp(o.Dir, "fipni-*"+partialSuffix) // readable by this user only
	if err != nil {
		return none, err
	}
	defer func() {
		temp.Close()
		os.Remove(temp.Name()) // does nothing once renamed
	}()

	now := o.Now().UTC().Truncate(time.Millisecond)
	m := Manifest{Format: formatVersion, FipniVersion: o.Version, Created: now, Kind: o.Kind}
	archive := zip.NewWriter(temp)
	contents, err := s.Snapshot(func(name string, content io.Reader) error {
		w, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		hash := sha256.New()
		size, err := io.Copy(io.MultiWriter(w, hash), content)
		m.Files = append(m.Files, FileEntry{name, size, hex.EncodeToString(hash.Sum(nil))})
		return err
	})
	if err != nil {
		return none, err
	}
	m.InstallID, m.Schema, m.Pages, m.Trashed = contents.InstallID, contents.Schema, contents.Pages, contents.Trashed
	m.Problems = len(contents.Problems)
	w, err := archive.CreateHeader(&zip.FileHeader{Name: manifestName, Method: zip.Deflate, Modified: now})
	if err != nil {
		return none, err
	}
	if err := json.NewEncoder(w).Encode(m); err != nil {
		return none, err
	}
	if err := errors.Join(archive.Close(), temp.Sync(), temp.Close()); err != nil {
		return none, err
	}
	if _, err := Verify(temp.Name()); err != nil {
		return none, i18n.Err("err_backup_failed_check", err)
	}

	final := filepath.Join(o.Dir, fmt.Sprintf("fipni-%s-%s-%s.zip", m.InstallID[:8], now.Format(timeLayout), o.Kind))
	if _, err := os.Lstat(final); err == nil {
		return none, i18n.Err("err_already_exists", final)
	}
	if err := os.Rename(temp.Name(), final); err != nil {
		return none, err
	}
	if err := syncPath(o.Dir); err != nil {
		return none, err
	}
	result := Result{File: final, Manifest: m, Problems: m.Problems, Removed: []string{}}
	// With problems in the data, older backups may be the only good ones.
	if o.Kind == Auto && m.Problems == 0 {
		if result.Removed, err = prune(o.Dir, m.InstallID, final, o.Keep); err != nil {
			return result, i18n.Err("err_backup_prune", err)
		}
	}
	return result, nil
}

// removeAbandoned clears half-made files that a crash or power cut left in the
// backup folder. Recent ones might still be in the making, so they stay.
func removeAbandoned(dir string, now time.Time) {
	found, _ := filepath.Glob(filepath.Join(dir, "fipni-*"+partialSuffix))
	for _, name := range found {
		if info, err := os.Lstat(name); err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) > 24*time.Hour {
			os.Remove(name) // if this fails, it is only wasted space
		}
	}
}

// prune removes this install's oldest automatic backups, keeping `keep` of
// them. It never removes the one just made, a manual one or another install's.
func prune(dir, installID, newest string, keep int) ([]string, error) {
	removed := []string{}
	all, err := List(dir, installID)
	if err != nil {
		return removed, err
	}
	var older []Info
	for _, b := range all {
		if b.Kind == Auto && b.File != newest {
			older = append(older, b)
		}
	}
	for _, b := range older[:max(0, len(older)-(max(keep, 1)-1))] {
		// The name only shows the start of the ID; the manifest has all of it.
		if m, err := readManifest(b.File); err != nil || m.InstallID != installID {
			continue // damaged or not ours: leave it for a person
		}
		if err := os.Remove(b.File); err != nil {
			return removed, err
		}
		removed = append(removed, b.File)
	}
	return removed, nil
}

func syncPath(dir string) error {
	if !canSyncDirs {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// openFile opens a backup to look into it.
func openFile(file string) (*os.File, int64, error) {
	f, err := os.Open(file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
			return nil, 0, err
		}
		return nil, 0, i18n.Err("err_pair", ErrBad, err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, i18n.Err("err_pair", ErrBad, err)
	}
	return f, info.Size(), nil
}

func readArchive(file io.ReaderAt, size int64) (Manifest, map[string]*zip.File, error) {
	var m Manifest
	archive, err := zip.NewReader(file, size)
	if err != nil {
		return m, nil, i18n.Err("err_pair", ErrBad, err)
	}
	fail := func(why string, args ...any) (Manifest, map[string]*zip.File, error) {
		return m, nil, i18n.Err("err_pair", ErrBad, i18n.Err(why, args...))
	}
	entries := map[string]*zip.File{}
	for _, f := range archive.File {
		if _, twice := entries[f.Name]; twice {
			return fail("err_backup_twice", f.Name)
		}
		entries[f.Name] = f
	}
	list, ok := entries[manifestName]
	if !ok {
		return fail("err_backup_no_manifest")
	}
	r, err := list.Open()
	if err != nil {
		return fail("err_wrapped", err)
	}
	defer r.Close()
	if err := json.NewDecoder(io.LimitReader(r, maxManifest)).Decode(&m); err != nil {
		return fail("err_backup_manifest", err)
	}
	delete(entries, manifestName)
	if m.Format != formatVersion {
		return fail("err_backup_format", m.Format, formatVersion)
	}
	return m, entries, nil
}

func readManifest(file string) (Manifest, error) {
	f, size, err := openFile(file)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	m, _, err := readArchive(f, size)
	return m, err
}

// oldDatabaseName is the database's name inside backups made before the program
// was renamed from Fifi. Such a backup is still checked and restored: its
// database comes back under the new name.
const oldDatabaseName = "fifi.db"

// allowed reports whether a name may appear in a backup. Anything else, such as
// a path leading out of the folder or a token file, is refused.
func allowed(name string) bool {
	if name == store.DatabaseName || name == oldDatabaseName || name == "config.json" {
		return true
	}
	top, _, nested := strings.Cut(name, "/")
	return nested && fs.ValidPath(name) && !strings.Contains(name, `\`) &&
		slices.Contains([]string{"pages", "revisions", "trash", "conflicts"}, top)
}

// walk checks the whole backup and passes each file to use, which may be nil.
// A file's fingerprint is only known to be right once all of it has been read,
// so use must not treat anything as final until walk returns without an error.
func walk(file string, use func(name string, content io.Reader) error) (Manifest, error) {
	f, size, err := openFile(file)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	return walkOpen(f, size, use)
}

func walkOpen(file io.ReaderAt, size int64, use func(name string, content io.Reader) error) (Manifest, error) {
	m, entries, err := readArchive(file, size)
	if err != nil {
		return m, err
	}
	bad := func(why string, args ...any) (Manifest, error) {
		return m, i18n.Err("err_pair", ErrBad, i18n.Err(why, args...))
	}
	if len(entries) != len(m.Files) {
		return bad("err_backup_count", len(entries), len(m.Files))
	}
	database := false
	seen := map[string]bool{}
	for _, want := range m.Files {
		entry, ok := entries[want.Name]
		name := want.Name
		if name == oldDatabaseName {
			name = store.DatabaseName
		}
		// seen goes by the name restored, so a backup holding both the old and
		// the new database is refused.
		if !ok || seen[name] || !allowed(want.Name) || want.Size < 0 {
			return bad("err_backup_unexpected", want.Name)
		}
		seen[name] = true
		database = database || name == store.DatabaseName
		r, err := entry.Open()
		if err != nil {
			return bad("err_backup_file", want.Name, err)
		}
		hash := sha256.New()
		// Never read more than the manifest promises, plus one byte to notice.
		counted := &counter{r: io.TeeReader(io.LimitReader(r, want.Size+1), hash)}
		if use != nil {
			err = use(name, counted)
		}
		if err == nil {
			_, err = io.Copy(io.Discard, counted)
		}
		r.Close()
		if counted.err != nil {
			return bad("err_backup_damaged_file", want.Name, counted.err)
		}
		if err != nil {
			return m, err // a problem writing, not with the backup
		}
		if counted.n != want.Size || hex.EncodeToString(hash.Sum(nil)) != want.Hash {
			return bad("err_backup_fingerprint", want.Name)
		}
	}
	if !database {
		return bad("err_backup_no_database")
	}
	return m, nil
}

// counter counts bytes and remembers a read error.
type counter struct {
	r   io.Reader
	n   int64
	err error
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if err != nil && err != io.EOF {
		c.err = err
	}
	return n, err
}

// Verify reads a whole backup and checks every file against the manifest.
func Verify(file string) (Manifest, error) { return walk(file, nil) }

// VerifyOpen is Verify for a backup that is open already, so that what was checked
// is what is used next, also if another file takes its name meanwhile.
func VerifyOpen(file io.ReaderAt, size int64) (Manifest, error) { return walkOpen(file, size, nil) }
