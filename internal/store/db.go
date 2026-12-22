package store

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the database driver, written in pure Go

	"github.com/fipni-app/fipni/internal/i18n"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// connect opens a database file without creating or changing its layout.
func connect(path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// Create the file ourselves so that only Fipni's user can read it, whatever
	// the folder allows. SQLite gives its side files the same permissions.
	file, err := os.OpenFile(absolute, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	// synchronous=FULL makes a saved note survive a power cut. Without that,
	// "note first" would not be a safeguard.
	// _txlock=immediate: commands such as "fipni invite" write while the server
	// runs, so a transaction takes its turn when it starts, not half way.
	// busy_timeout: how long it tries for that turn, in milliseconds. SQLite keeps
	// no queue: it looks again every tenth of a second, and the turn is free only
	// for an instant if the other side writes without a pause. The slower the
	// disk, the longer each turn: 5 seconds were not always enough. More than 30
	// would come close to the minute the web server has for an answer.
	return openFile(absolute, url.Values{"_pragma": {"busy_timeout(30000)", "journal_mode(WAL)", "synchronous(FULL)"}, "_txlock": {"immediate"}})
}

// openFile opens a database file, named by its absolute path, with the given
// settings.
func openFile(absolute string, query url.Values) (*sql.DB, error) {
	uriPath := filepath.ToSlash(absolute)
	if uriPath[0] != '/' {
		uriPath = "/" + uriPath // Windows drive letters
	}
	dsn := (&url.URL{Scheme: "file", Path: uriPath, RawQuery: query.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// soundDatabase asks SQLite whether a database file, named by its absolute
// path, is in order (PRAGMA quick_check: the whole file is read, but the
// indexes are not compared with their tables, which takes far longer). A
// database that gives no answer is not sound either.
//
// It opens the file apart and only for reading. Fipni's own connection would
// answer partly from what it remembers, not from the disk.
func soundDatabase(absolute string) bool {
	db, err := openFile(absolute, url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}})
	if err != nil {
		return false
	}
	defer db.Close()
	var answer string
	err = db.QueryRow("PRAGMA quick_check(1)").Scan(&answer)
	return err == nil && answer == "ok"
}

// openDB opens the database, creating or upgrading it as needed. stood names
// the copy from before an upgrade that was already there, if this upgrade
// found one and so made none of its own.
func openDB(path string) (db *sql.DB, stood string, err error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}
	db, err = connect(absolute)
	if err != nil {
		return nil, "", err
	}
	if stood, err = migrate(db, absolute); err != nil {
		db.Close()
		return nil, "", err
	}
	return db, stood, nil
}

// migrate applies the numbered database changes that have not been applied yet.
// The database remembers the last number in its "user_version". See
// openDB for what it returns.
func migrate(db *sql.DB, path string) (stood string, err error) {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return "", err
	}
	slices.Sort(names)

	var done int
	if err := db.QueryRow("PRAGMA user_version").Scan(&done); err != nil {
		return "", err
	}
	if done > len(names) {
		return "", i18n.Err("err_database_newer", done, len(names))
	}
	// An upgraded database cannot be opened by an older Fipni, so keep a copy
	// from before. Only the database changes in an upgrade, never page files.
	if done > 0 && done < len(names) {
		name := path + beforeUpgrade + strconv.Itoa(done)
		made, err := keepBeforeUpgrade(db, name)
		if err != nil {
			return "", i18n.Err("err_database_copy", err)
		}
		if !made {
			stood = filepath.Base(name)
		}
	}
	for i := done; i < len(names); i++ {
		script, err := migrationFiles.ReadFile(names[i])
		if err != nil {
			return "", err
		}
		tx, err := db.Begin()
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(string(script)); err != nil {
			tx.Rollback()
			return "", i18n.Err("err_pair", names[i], err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return "", err
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
	}
	return stood, nil
}

// keepBeforeUpgrade copies the database to name, unless a copy is already there
// from an earlier upgrade or attempt; that one is older and must not be
// replaced. made is false then.
func keepBeforeUpgrade(db *sql.DB, name string) (made bool, err error) {
	if _, err := os.Lstat(name); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	// Written under a temporary name, so a half-made copy never looks complete.
	temp := filepath.Join(filepath.Dir(name), tempPrefix+"upgrade-"+randomHex(8))
	if err := copyDatabase(db, temp); err != nil {
		os.Remove(temp)
		return false, err
	}
	if err := os.Rename(temp, name); err != nil {
		return false, err
	}
	// The copy is the way back from the upgrade: its name must survive a
	// power cut too.
	return true, SyncFolder(filepath.Dir(name))
}

// beforeUpgrade comes between the database's name and the number of the layout
// it had, in the name of a copy kept from before an upgrade.
const beforeUpgrade = ".before-upgrade-from-"

// UpgradeCopy is a copy of the database that Fipni kept from before an upgrade:
// the way back to the older Fipni.
type UpgradeCopy struct {
	Name string    // the file's name in the data folder
	Made time.Time // the file's own date
	// Stood is true when opening this Store upgraded the database and found
	// this copy already there, so that no new one was made.
	Stood bool
}

// UpgradeCopies lists the copies of the database kept from before upgrades,
// the oldest layout first.
func (s *Store) UpgradeCopies() ([]UpgradeCopy, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	from := map[string]int{}
	var copies []UpgradeCopy
	for _, entry := range entries {
		number, ok := strings.CutPrefix(entry.Name(), DatabaseName+beforeUpgrade)
		layout, err := strconv.Atoi(number)
		if !ok || err != nil || strconv.Itoa(layout) != number {
			continue // not a name Fipni gives
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		from[entry.Name()] = layout
		copies = append(copies, UpgradeCopy{Name: entry.Name(), Made: info.ModTime(), Stood: entry.Name() == s.stood})
	}
	slices.SortFunc(copies, func(a, b UpgradeCopy) int { return from[a.Name] - from[b.Name] })
	return copies, nil
}

// copyDatabase writes a complete, consistent copy of the database to a new file
// that only Fipni's user can read.
func copyDatabase(db *sql.DB, name string) error {
	// SQLite accepts an empty file here, so we can set the permissions first.
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	_, err = db.Exec("VACUUM INTO ?", name)
	return err
}
