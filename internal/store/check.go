package store

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Problem is a difference between the files and the database.
type Problem struct {
	Kind string // one of the Problem constants below
	File string // the file concerned, inside the data folder
	ID   string // the page ID, if known
}

// The kinds of Problem. Each has a message called "problem_<kind>".
const (
	ProblemUnfinished  = "unfinished"   // a change that recovery could not settle
	ProblemChanged     = "changed"      // the file differs from what Fipni saved
	ProblemMissing     = "missing"      // the file is gone
	ProblemUnknown     = "unknown"      // a file Fipni has no record of
	ProblemCopy        = "copy"         // the saved copy of the current version is bad
	ProblemNotOrdinary = "not_ordinary" // a link or other special file
	ProblemDatabase    = "database"     // SQLite finds the database damaged
	// The copy of the database made for a backup is damaged.
	ProblemDatabaseCopy = "database_copy"
	// Saved copies numbered above the page's revision in the database are
	// there, as after going back to an older Fipni: no new version of the page
	// can be saved until "fipni revert" or "fipni accept" moves them aside.
	ProblemLater = "later"
)

// Check compares every page file with the database (safeguard 5) and asks
// SQLite whether the database itself is in order. It only reports: it changes
// no page. It keeps its outcome for the health page, including a check that
// could not finish.
func (s *Store) Check() ([]Problem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checkAndRecord()
}

func (s *Store) checkAndRecord() ([]Problem, error) {
	problems, err := s.check()
	if recordErr := s.recordCheck(problems, err); recordErr != nil {
		return problems, errors.Join(err, i18n.Err("err_check_record", recordErr))
	}
	return problems, err
}

func (s *Store) check() ([]Problem, error) {
	var problems []Problem
	if !soundDatabase(s.absolute(DatabaseName)) {
		problems = append(problems, Problem{Kind: ProblemDatabase, File: DatabaseName})
	}
	explained := map[string]bool{} // files that need no further report

	pending, err := s.intents()
	if err != nil {
		return nil, err
	}
	blocked := map[string]bool{}
	for _, in := range pending {
		blocked[in.After.ID] = true
		explained[in.After.file()] = true
		if in.From != "" {
			explained[in.From] = true
		}
		problems = append(problems, Problem{ProblemUnfinished, in.After.file(), in.After.ID})
	}

	records, err := s.many("1 = 1")
	if err != nil {
		return nil, err
	}
	for _, r := range records {
		explained[r.file()] = true
		if blocked[r.ID] {
			continue
		}
		hash, err := hashFile(s.root, r.file())
		switch {
		case err != nil:
			problems = append(problems, Problem{ProblemNotOrdinary, r.file(), r.ID})
		case hash == "":
			problems = append(problems, Problem{ProblemMissing, r.file(), r.ID})
		case hash != r.Hash:
			problems = append(problems, Problem{ProblemChanged, r.file(), r.ID})
		}
		copyName := revisionFile(r.ID, r.Revision)
		if saved, err := hashFile(s.root, copyName); err != nil || saved != r.Hash {
			problems = append(problems, Problem{ProblemCopy, copyName, r.ID})
		}
		// A folder of saved copies that cannot be read gives the problem above.
		if later, _ := s.laterCopies(r); len(later) > 0 {
			problems = append(problems, Problem{ProblemLater, r.file(), r.ID})
		}
	}

	for _, top := range []string{"pages", "trash"} {
		err := fs.WalkDir(s.root.FS(), top, func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || explained[name] {
				return err
			}
			kind := ProblemUnknown
			if !d.Type().IsRegular() {
				kind = ProblemNotOrdinary
			}
			problems = append(problems, Problem{Kind: kind, File: name})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(problems, func(a, b Problem) int { return strings.Compare(a.File+a.Kind, b.File+b.Kind) })
	return problems, nil
}

// Kept names the copies that a person's accept or revert put in the
// "conflicts" folder.
type Kept struct {
	File  string   // the page file it replaced, if any
	Later []string // saved copies newer than the database's revision, moved there first
}

// asideName is a new name in the "conflicts" folder. Nothing there is ever deleted.
func (s *Store) asideName(label string) string {
	return fmt.Sprintf("conflicts/%s-%s-%s.md", s.now().UTC().Format("20060102T150405Z"), label, randomHex(4))
}

// keepAside saves a copy of bytes that are about to be replaced, in the
// "conflicts" folder, and returns its name.
func (s *Store) keepAside(label string, data []byte) (string, error) {
	name := s.asideName(label)
	return name, writeNew(s.root, name, data)
}

// laterCopy is a saved copy of a page numbered above its revision in the
// database: n is its number, name its file inside the data folder.
type laterCopy struct {
	n    int
	name string
}

// laterCopies lists the saved copies of a page that are numbered above its
// revision in the database, lowest first. Such copies are left when the
// database is older than the files, for example after going back to an older
// Fipni with the database saved at the upgrade. Fipni never writes over a saved
// copy, so while they are there no new version of the page can be saved.
func (s *Store) laterCopies(r Record) ([]laterCopy, error) {
	folder := path.Dir(revisionFile(r.ID, 0))
	entries, err := fs.ReadDir(s.root.FS(), folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var found []laterCopy
	for _, e := range entries {
		number, ok := strings.CutSuffix(e.Name(), ".md")
		n, err := strconv.Atoi(number)
		if !ok || err != nil || e.Name() != path.Base(revisionFile(r.ID, n)) || n <= r.Revision || e.IsDir() {
			continue
		}
		found = append(found, laterCopy{n, path.Join(folder, e.Name())})
	}
	slices.SortFunc(found, func(a, b laterCopy) int { return a.n - b.n })
	return found, nil
}

// moveLaterCopies moves a page's later copies (see laterCopies) into the
// "conflicts" folder, and returns their names.
func (s *Store) moveLaterCopies(r Record) ([]string, error) {
	found, err := s.laterCopies(r)
	if err != nil {
		return nil, err
	}
	var moved []string
	for _, f := range found {
		name := s.asideName(r.ID + "-later-" + strconv.Itoa(f.n))
		if err := move(s.root, f.name, name); err != nil {
			return moved, err
		}
		moved = append(moved, name)
	}
	return moved, nil
}

// setAsideBlockedCopy moves the saved copy made by an unfinished write out of
// the way, so that its revision number can be used again.
func (s *Store) setAsideBlockedCopy(id string) error {
	pending, err := s.intents()
	if err != nil {
		return err
	}
	for _, in := range pending {
		if in.After.ID != id {
			continue
		}
		if in.Kind != kindWrite {
			return i18n.Err("err_unfinished_move", ErrCannotResolve)
		}
		if !in.OwnsCopy {
			return nil
		}
		name := revisionFile(id, in.After.Revision)
		data, found, err := readFile(s.root, name)
		if err != nil || !found {
			return err
		}
		if _, err := s.keepAside(id+"-unfinished", data); err != nil {
			return err
		}
		return s.root.Remove(name)
	}
	return nil
}

// Accept keeps what is in the file at a page path: it becomes a new revision (or
// a new page, if Fipni did not know the file). This is how a person says "the
// outside change is the one I want". The original bytes are kept in conflicts/,
// and so are saved copies newer than the database's revision, moved there first.
func (s *Store) Accept(pagePath string) (Record, Kept, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ValidPath(pagePath); err != nil {
		return Record{}, Kept{}, err
	}
	data, found, err := readFile(s.root, liveFile(pagePath))
	if err != nil {
		return Record{}, Kept{}, err
	}
	if !found {
		return Record{}, Kept{}, i18n.Err("err_no_file_use_revert", ErrCannotResolve, liveFile(pagePath))
	}

	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return Record{}, Kept{}, i18n.Err("err_not_utf8", ErrCannotResolve)
	}

	now := s.now().UTC()
	r, err := s.live(pagePath)
	known := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Record{}, Kept{}, err
	}
	if !known {
		// It may be a page whose creation never finished.
		pending, err := s.intents()
		if err != nil {
			return Record{}, Kept{}, err
		}
		r = Record{ID: randomHex(16), Path: pagePath, Created: now}
		for _, in := range pending {
			if in.After.Path == pagePath && !in.After.Deleted() {
				r.ID = in.After.ID
			}
		}
	}
	if known && fingerprint(data) == r.Hash && s.unblocked(r.ID, pagePath) == nil {
		return Record{}, Kept{}, i18n.Err("err_already_matches", ErrCannotResolve)
	}

	h, content, err := decodePage(data)
	if err != nil {
		h, content = header{Title: r.Title}, string(data)
	}
	if h.Title == "" {
		h.Title = path.Base(pagePath)
	}
	if h.Tags, err = NormalizeTags(h.Tags); err != nil {
		return Record{}, Kept{}, i18n.Err("err_fix_tags_first", ErrCannotResolve, err)
	}
	if err := s.setAsideBlockedCopy(r.ID); err != nil {
		return Record{}, Kept{}, err
	}
	var kept Kept
	if kept.Later, err = s.moveLaterCopies(r); err != nil {
		return Record{}, kept, err
	}
	if kept.File, err = s.keepAside(r.ID+"-accepted", data); err != nil {
		return Record{}, kept, err
	}

	// A person accepting a file also accepts the owners written in it, but only
	// well-formed names.
	if !ValidAgentName(h.Owner) {
		h.Owner = r.Owner
	}
	if !ValidAgentName(h.BackupOwner) {
		h.BackupOwner = r.BackupOwner
	}
	h.ID, h.Revision, h.Created, h.Updated, h.UpdatedBy = r.ID, r.Revision+1, r.Created, now, Person
	fresh, err := encodePage(h, content)
	if err != nil {
		return Record{}, kept, err
	}
	r.Title, r.Tags, r.Revision, r.Updated, r.Hash = h.Title, h.Tags, h.Revision, now, fingerprint(fresh)
	r.Owner, r.BackupOwner, r.UpdatedBy = h.Owner, h.BackupOwner, h.UpdatedBy
	err = s.write(intent{Kind: kindWrite, After: r, Before: fingerprint(data), OwnsCopy: true, Actor: Person, Action: "accept"}, fresh)
	return r, kept, err
}

// Revert puts back the version Fipni saved, replacing a changed or missing file.
// target is a page path, or a page ID (needed for a page in the trash). If a
// different file is there, it is kept in conflicts/ first, and so are saved
// copies newer than the database's revision.
func (s *Store) Revert(target string) (Record, Kept, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.pathOrID(target)
	if err != nil {
		return Record{}, Kept{}, err
	}
	good, found, err := readFile(s.root, revisionFile(r.ID, r.Revision))
	if err != nil {
		return Record{}, Kept{}, err
	}
	if !found || fingerprint(good) != r.Hash {
		return Record{}, Kept{}, i18n.Err("err_saved_copy_damaged", ErrCannotResolve, r.Revision)
	}
	if err := s.setAsideBlockedCopy(r.ID); err != nil {
		return Record{}, Kept{}, err
	}
	var kept Kept
	if kept.Later, err = s.moveLaterCopies(r); err != nil {
		return Record{}, kept, err
	}
	data, exists, err := readFile(s.root, r.file())
	if err != nil {
		return Record{}, kept, err
	}
	before := ""
	if exists {
		before = fingerprint(data)
		if before != r.Hash {
			if kept.File, err = s.keepAside(r.ID+"-replaced", data); err != nil {
				return Record{}, kept, err
			}
		}
	}
	err = s.write(intent{Kind: kindWrite, After: r, Before: before, Actor: Person, Action: "revert"}, good)
	return r, kept, err
}

// Reindex rebuilds the search index and adds records for page files that have
// none, for example after the database was lost (safeguard 7). A file is trusted only if it is identical to
// the saved copy of its revision and no later copy exists; that shows Fipni wrote
// it and it is the latest. Reindex never changes a file or an existing record.
// It returns how many records it added and what is still wrong.
func (s *Store) Reindex() (int, []Problem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	problems, err := s.check()
	if err != nil {
		return 0, nil, err
	}

	candidates := map[string][]Record{} // by ID, to notice two files claiming one
	for _, p := range problems {
		if p.Kind != ProblemUnknown {
			continue
		}
		r, ok, err := s.recordFromFile(p.File)
		if err != nil {
			return 0, nil, err
		}
		if ok {
			candidates[r.ID] = append(candidates[r.ID], r)
		}
	}

	added := 0
	for id, found := range candidates {
		if len(found) != 1 {
			continue
		}
		if _, err := s.byID(id); !errors.Is(err, ErrNotFound) {
			if err != nil {
				return added, nil, err
			}
			continue // an existing record is never changed
		}
		r := found[0]
		if err := s.unblocked(r.ID, r.Path); errors.Is(err, ErrBlocked) {
			continue
		} else if err != nil {
			return added, nil, err
		}
		if !r.Deleted() {
			if _, err := s.live(r.Path); !errors.Is(err, ErrNotFound) {
				if err != nil {
					return added, nil, err
				}
				continue
			}
		}
		if err := s.put(r, nil, 0, "", false); err != nil {
			return added, nil, err
		}
		added++
	}
	if _, err := s.db.Exec("DELETE FROM search"); err != nil {
		return added, nil, err
	}
	if err := s.syncIndex(); err != nil {
		return added, nil, err
	}
	problems, err = s.check()
	return added, problems, err
}

func (s *Store) recordFromFile(name string) (Record, bool, error) {
	data, found, err := readFile(s.root, name)
	if err != nil || !found {
		return Record{}, false, err
	}
	h, _, err := decodePage(data)
	if err != nil || !validID(h.ID) || h.Revision < 1 {
		return Record{}, false, nil
	}
	rest, ok := strings.CutSuffix(name, ".md")
	if !ok {
		return Record{}, false, nil
	}
	tags, err := NormalizeTags(h.Tags)
	if err != nil {
		return Record{}, false, nil
	}
	r := Record{ID: h.ID, Title: h.Title, Tags: tags, Owner: h.Owner, BackupOwner: h.BackupOwner, UpdatedBy: h.UpdatedBy, Revision: h.Revision, Hash: fingerprint(data), Created: h.Created, Updated: h.Updated}
	if pagePath, ok := strings.CutPrefix(rest, "pages/"); ok {
		r.Path = pagePath
	} else if pagePath, ok := strings.CutPrefix(rest, "trash/"+h.ID+"/"); ok {
		// The time of deletion is not stored in the file; the last edit is
		// the closest thing known.
		r.Path, r.DeletedAt = pagePath, h.Updated
		if r.DeletedAt.IsZero() {
			r.DeletedAt = time.Unix(0, 0).UTC()
		}
	} else {
		return Record{}, false, nil
	}
	if ValidPath(r.Path) != nil {
		return Record{}, false, nil
	}
	saved, err := hashFile(s.root, revisionFile(r.ID, r.Revision))
	if err != nil || saved != r.Hash {
		return Record{}, false, err
	}
	later, err := hashFile(s.root, revisionFile(r.ID, r.Revision+1))
	return r, later == "", err
}
