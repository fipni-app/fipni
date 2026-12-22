package store

import (
	"fmt"
	"slices"

	"github.com/fipni-app/fipni/internal/i18n"
)

// ErrNothingToRedact means the scrubbed text is the same as before.
var ErrNothingToRedact = i18n.Err("err_nothing_to_redact")

// ErrCopyDamaged means the saved copy of the current version is missing or
// does not match the page file's fingerprint, so a redaction would build the
// new version from damaged text. The person puts the copy right first
// (docs/problems.md).
var ErrCopyDamaged = i18n.Err("err_copy_damaged")

// Redact replaces the title, tags and text of one saved version of a page, keeping
// everything else about it: its number, author and time, and every line of
// the activity log. It is a person's command; no agent can reach it.
//
// An earlier version is a file nothing else depends on, so it is rewritten in
// place, safely. Its log line is written first, so such a redaction can never
// happen without a record of it.
//
// The current version is also the page file, with its fingerprint and search
// entry, so it is never rewritten in place: the scrubbed text becomes a new
// version by "person", saved like any other change (note first), whose own
// log line records that a redaction happened; then the old copy is scrubbed,
// and only then is the line written that says that version was done (M13,
// finding 28: a stop between the two must not leave a line saying the old
// copy was scrubbed when it was not).
//
// tags and srcs are the version's tags and sources after scrubbing; nil keeps
// them as they are.
//
// parts is how many pieces were scrubbed, for the log. It returns the newest
// revision of the page afterwards.
func (s *Store) Redact(id string, n int, title, content string, tags []string, srcs []Source, parts int) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.byID(id)
	if err != nil {
		return r, err
	}
	if err := s.unblocked(r.ID, r.Path); err != nil {
		return r, err
	}
	if n < 1 || n > r.Revision {
		return r, ErrNotFound
	}
	copyName := revisionFile(id, n)
	data, found, err := readFile(s.root, copyName)
	if err != nil {
		return r, err
	}
	// The current version's copy must be what Fipni saved: the new version is
	// built from it.
	if n == r.Revision && (!found || fingerprint(data) != r.Hash) {
		return r, ErrCopyDamaged
	}
	if !found {
		return r, ErrNotFound
	}
	h, old, err := decodePage(data)
	if err != nil {
		return r, i18n.Err("err_revision_unreadable", ErrOutsideChange, n)
	}
	if tags == nil {
		tags = h.Tags
	}
	if srcs == nil {
		srcs = h.Sources
	}
	if h.Title == title && old == content && slices.Equal(h.Tags, tags) && slices.Equal(h.Sources, srcs) {
		return r, ErrNothingToRedact
	}
	h.Title, h.Tags, h.Sources = title, tags, srcs
	scrubbed, err := encodePage(h, content)
	if err != nil {
		return r, err
	}
	detail := fmt.Sprintf("revision %d: %d taken out", n, parts)

	if n == r.Revision {
		// The page file must still be what Fipni saved: an outside change is
		// for accept or revert first.
		if _, err := s.verified(r); err != nil {
			return r, err
		}
		before := r.Hash
		h.Revision, h.Updated, h.UpdatedBy = r.Revision+1, s.now().UTC(), Person
		fresh, err := encodePage(h, content)
		if err != nil {
			return r, err
		}
		r.Title, r.Revision, r.Updated, r.UpdatedBy, r.Hash = title, h.Revision, h.Updated, Person, fingerprint(fresh)
		r.Tags = append([]string{}, tags...)
		if err := s.write(intent{Kind: kindWrite, After: r, Before: before, OwnsCopy: true, Actor: Person,
			Action: "redact", Note: fmt.Sprintf("the scrubbed text of revision %d is saved as this new version", n)}, fresh); err != nil {
			return r, err
		}
		if err := s.crash(stepScrubCopy); err != nil {
			return r, err
		}
		if err := safeWrite(s.root, copyName, scrubbed); err != nil {
			return r, err
		}
		return r, logEntry(s.db, s.now(), Entry{Agent: Person, Action: "redact", PageID: r.ID, Path: r.Path, Revision: n, Detail: detail})
	}

	if err := logEntry(s.db, s.now(), Entry{Agent: Person, Action: "redact", PageID: r.ID, Path: r.Path, Revision: n, Detail: detail}); err != nil {
		return r, err
	}
	if err := s.crash(stepScrubCopy); err != nil {
		return r, err
	}
	return r, safeWrite(s.root, copyName, scrubbed)
}

// ErrStillInUse means the database's side file could not be emptied, because
// something else was reading the database.
var ErrStillInUse = i18n.Err("err_db_in_use")

// Compact writes the database afresh after a redaction, so that it keeps no
// copy of the text taken out. Removing a page's search entry only marks its
// words as deleted, so the search index is rebuilt from what it holds now;
// VACUUM then writes the whole file again, without the parts it no longer
// uses; and the side file (the write-ahead log, fipni.db-wal) is emptied. All
// three are needed: each alone left the words in the file. It needs the data
// folder to itself, as a redaction does.
func (s *Store) Compact() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, step := range []string{"INSERT INTO search(search) VALUES('rebuild')", "VACUUM"} {
		if _, err := s.db.Exec(step); err != nil {
			return err
		}
	}
	var busy, frames, done int
	if err := s.db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &done); err != nil {
		return err
	}
	if busy != 0 {
		return ErrStillInUse
	}
	return nil
}

// Find returns the page at a path, or with an ID; an ID also finds a page in
// the trash.
func (s *Store) Find(target string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validID(target) {
		if err := ValidPath(target); err != nil {
			return Record{}, err
		}
	}
	return s.pathOrID(target)
}
