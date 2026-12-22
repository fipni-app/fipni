package store

import (
	"encoding/json"
	"errors"
	"path"
	"strconv"
	"strings"

	"github.com/fipni-app/fipni/internal/i18n"
)

// Every change to a page is one of two kinds:
//
//   - a write: save a copy of the new version, then replace the page file;
//   - a move: rename the page file (into or out of the trash).
//
// Both follow "note first" (safeguard 3): record the intent, change the files,
// then update the record and clear the intent in one database transaction.

const (
	kindWrite = "write"
	kindMove  = "move"
)

type intent struct {
	Kind   string `json:"kind"`
	After  Record `json:"after"`  // the record once the change is done
	Before string `json:"before"` // write: old fingerprint, "" if there was no file
	From   string `json:"from"`   // move: where the file was
	// OwnsCopy is true when this change creates the saved copy of the new
	// version, so cancelling the change may remove it.
	OwnsCopy bool `json:"owns_copy"`
	// Actor and Action go into the activity log, in the same transaction that
	// finishes the change: neither can happen without the other.
	Actor  string `json:"actor"`
	Action string `json:"action"`
	// Approval is the approval request this change carries out, if any. It
	// is marked applied in the same transaction, so a request can never be
	// used twice, even across a crash.
	Approval int64 `json:"approval,omitempty"`
	// Note goes into the log with the change, such as "undo of bob".
	Note string `json:"note,omitempty"`
	// MovedFrom is the path a page in use leaves, for a move or a restore to
	// a new path. A redirect from it is saved in the same transaction that
	// finishes the change.
	MovedFrom string `json:"moved_from,omitempty"`
}

// The steps at which a test can cut the power.
const (
	stepNoted  = "noted"   // intent saved, no files touched
	stepCopied = "copied"  // copy of the new version saved (writes only)
	stepFiles  = "changed" // page file changed, database not yet updated

	// stepScrubCopy is a redaction's last step: the old copy is scrubbed.
	stepScrubCopy = "scrub-copy"
	// stepDatabaseCopied comes in a snapshot: the copy of the database is made.
	stepDatabaseCopied = "database-copied"
)

// saveIntent records a change before it starts. It replaces any earlier note for
// the same page; only Accept and Revert reach that case.
func (s *Store) saveIntent(in intent) error {
	detail, err := json.Marshal(in)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("INSERT OR REPLACE INTO intents (page_id, path, detail) VALUES (?, ?, ?)",
		in.After.ID, in.After.Path, string(detail))
	return err
}

func (s *Store) intents() ([]intent, error) {
	rows, err := s.db.Query("SELECT detail FROM intents ORDER BY page_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []intent
	for rows.Next() {
		var detail string
		var in intent
		if err := rows.Scan(&detail); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(detail), &in); err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// unblocked fails if the page, or its path, has an unfinished change.
func (s *Store) unblocked(id, pagePath string) error {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM intents WHERE page_id = ? OR path = ?", id, pagePath).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrBlocked
	}
	return nil
}

// finish completes a noted change.
func (s *Store) finish(in intent) error {
	if in.Action == "" {
		return s.put(in.After, nil, 0, in.MovedFrom, true)
	}
	entry := &Entry{Agent: in.Actor, Action: in.Action, PageID: in.After.ID, Path: in.After.Path, Revision: in.After.Revision}
	var detail []string
	if in.MovedFrom != "" {
		detail = append(detail, movedPrefix+in.MovedFrom)
	}
	if in.Approval != 0 {
		detail = append(detail, "approval "+strconv.FormatInt(in.Approval, 10))
	} else if in.Note != "" {
		detail = append(detail, in.Note)
	}
	entry.Detail = strings.Join(detail, detailSeparator)
	return s.put(in.After, entry, in.Approval, in.MovedFrom, true)
}

// How a move is written in the activity log's detail: "from OLD/PATH", then
// any approval or note after ", ". A path never holds a space.
const (
	movedPrefix     = "from "
	detailSeparator = ", "
)

// MovedFrom reads where a page was before the change an activity log entry
// records, or "" if the entry is not a move.
func MovedFrom(e Entry) string {
	if e.Action != "move" && e.Action != "restore_page" {
		return ""
	}
	rest, ok := strings.CutPrefix(e.Detail, movedPrefix)
	if !ok {
		return ""
	}
	from, _, _ := strings.Cut(rest, detailSeparator)
	return from
}

// put saves a record, brings the search index in line with it, logs entry if
// there is one and marks the approval request it carried out as applied, if
// there is one: all of it or none of it. After a transfer of the page to
// another owner, its dismissed tidy-up warnings stay dismissed, in the same
// step. A page in use takes its path from any
// redirect there; movedFrom, if set, becomes a redirect to the page. Only
// finishing a change (finished) clears the page's note: saving a record for
// any other reason leaves a note alone, so a page whose change is unsettled
// stays blocked and reported.
func (s *Store) put(r Record, entry *Entry, approval int64, movedFrom string, finished bool) error {
	var body string
	indexed := false
	if !r.Deleted() {
		_, body, indexed = s.savedCopy(r)
	}
	tags, err := encodeTags(r.Tags)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if entry != nil && entry.Action == ActionTransferOwner {
		// Before the record changes: it still holds the fingerprint the page
		// had, which this step needs.
		if err := carryDismissals(tx, r); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`INSERT INTO pages (`+columns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET path = excluded.path, title = excluded.title,
		revision = excluded.revision, hash = excluded.hash, created = excluded.created,
		updated = excluded.updated, deleted_at = excluded.deleted_at, tags = excluded.tags,
		owner = excluded.owner, backup_owner = excluded.backup_owner, updated_by = excluded.updated_by`,
		r.ID, r.Path, r.Title, r.Revision, r.Hash,
		formatTime(r.Created), formatTime(r.Updated), formatTime(r.DeletedAt), tags,
		r.Owner, r.BackupOwner, r.UpdatedBy)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM search WHERE id = ?", r.ID); err != nil {
		return err
	}
	if indexed {
		if _, err := tx.Exec("INSERT INTO search (id, title, tags, body) VALUES (?, ?, ?, ?)",
			r.ID, r.Title, strings.Join(r.Tags, " "), body); err != nil {
			return err
		}
	}
	if finished {
		if _, err := tx.Exec("DELETE FROM intents WHERE page_id = ?", r.ID); err != nil {
			return err
		}
	}
	if !r.Deleted() {
		// A page back at one of its own old paths needs no redirect there. A
		// redirect to another page stays underneath: this page wins while it
		// is here, and if it leaves, the old path leads to that page again
		// (open question 26, 2026-12-02).
		if _, err := tx.Exec("DELETE FROM redirects WHERE path = ? AND page_id = ?", r.Path, r.ID); err != nil {
			return err
		}
	}
	if movedFrom != "" {
		if _, err := tx.Exec("INSERT OR REPLACE INTO redirects (path, page_id, since) VALUES (?, ?, ?)",
			movedFrom, r.ID, s.now().UnixNano()); err != nil {
			return err
		}
	}
	if entry != nil {
		if err := logEntry(tx, s.now(), *entry); err != nil {
			return err
		}
	}
	if approval != 0 {
		if _, err := tx.Exec("UPDATE approvals SET state = ?, change = '' WHERE id = ?", ApprovalApplied, approval); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) cancel(id string) error {
	_, err := s.db.Exec("DELETE FROM intents WHERE page_id = ?", id)
	return err
}

// write carries out a write. data is the new page file.
func (s *Store) write(in intent, data []byte) error {
	if err := s.saveIntent(in); err != nil {
		return err
	}
	if err := s.crash(stepNoted); err != nil {
		return err
	}
	err := writeNew(s.root, revisionFile(in.After.ID, in.After.Revision), data)
	if err == nil {
		if crashed := s.crash(stepCopied); crashed != nil {
			return crashed
		}
		err = safeWrite(s.root, in.After.file(), data)
	}
	return s.complete(in, err)
}

// relocate carries out a move.
func (s *Store) relocate(in intent) error {
	if err := s.saveIntent(in); err != nil {
		return err
	}
	if err := s.crash(stepNoted); err != nil {
		return err
	}
	err := move(s.root, in.From, in.After.file())
	if err == nil {
		removeEmptyDirs(s.root, path.Dir(in.From), topDir(in.From))
	}
	return s.complete(in, err)
}

func topDir(name string) string {
	for path.Dir(name) != "." {
		name = path.Dir(name)
	}
	return name
}

// complete finishes a change after the file work. If the file work failed (a
// full disk, say) the change is settled right away, the same way as at startup.
func (s *Store) complete(in intent, fileErr error) error {
	if fileErr != nil {
		_, settleErr := s.settle(in)
		return errors.Join(fileErr, settleErr)
	}
	if err := s.crash(stepFiles); err != nil {
		return err
	}
	return s.finish(in)
}

// settle looks at the files and finishes or cancels an unfinished change
// (safeguard 4). If the files match neither outcome it does nothing and returns
// blocked = true: the note stays, so the page stays blocked. A file that cannot
// be read blocks only its own page; it must not stop Fipni from starting.
func (s *Store) settle(in intent) (blocked bool, err error) {
	target, err := hashFile(s.root, in.After.file())
	if err != nil {
		return true, nil // unreadable: leave it blocked
	}
	if in.Kind == kindMove {
		source, err := hashFile(s.root, in.From)
		if err != nil {
			return true, nil // unreadable: leave it blocked
		}
		switch {
		case target == in.After.Hash && source == "":
			return false, s.finish(in)
		case source == in.After.Hash && target == "":
			return false, s.cancel(in.After.ID)
		}
		return true, nil
	}

	copyName := revisionFile(in.After.ID, in.After.Revision)
	switch target {
	case in.After.Hash:
		saved, err := hashFile(s.root, copyName)
		if err != nil || saved != in.After.Hash {
			return true, nil
		}
		return false, s.finish(in)
	case in.Before:
		if in.OwnsCopy {
			saved, err := hashFile(s.root, copyName)
			if err != nil {
				return true, nil // unreadable: leave it blocked
			}
			// Remove only the copy this unfinished change made itself.
			if saved == in.After.Hash {
				if err := s.root.Remove(copyName); err != nil {
					return true, err
				}
			}
		}
		return false, s.cancel(in.After.ID)
	}
	return true, nil
}

// recover settles every unfinished change. Changes that cannot be settled stay
// noted; Check reports them.
func (s *Store) recover() error {
	pending, err := s.intents()
	if err != nil {
		return err
	}
	for _, in := range pending {
		if _, err := s.settle(in); err != nil {
			return i18n.Err("err_recovering", in.After.Path, err)
		}
	}
	return nil
}

// verified makes sure a page file is still what Fipni saved (safeguard 5).
func (s *Store) verified(r Record) ([]byte, error) {
	data, found, err := readFile(s.root, r.file())
	if err != nil {
		return nil, err
	}
	if !found || fingerprint(data) != r.Hash {
		return nil, i18n.Err("err_pair", ErrOutsideChange, r.file())
	}
	return data, nil
}

// intactCopy makes sure the saved copy of a page's current version is still
// what Fipni saved. Until a change, that version is held twice, in the page
// file and in this copy; a change goes ahead only while both are good, so that
// it never replaces or carries off the last good one. Nothing is repaired:
// putting the copy right is the person's step (docs/problems.md).
func (s *Store) intactCopy(r Record) error {
	saved, err := hashFile(s.root, revisionFile(r.ID, r.Revision))
	if err != nil || saved != r.Hash {
		return i18n.Err("err_saved_copy_damaged", ErrOutsideChange, r.Revision)
	}
	return nil
}

// free makes sure a new or restored page can use a path: no page there, no
// unfinished change there and no unexplained file there.
func (s *Store) free(pagePath string) error {
	if err := s.unblocked("", pagePath); err != nil {
		return err
	}
	if _, err := s.live(pagePath); err == nil {
		return ErrExists
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	found, err := hashFile(s.root, liveFile(pagePath))
	if err != nil {
		return err
	}
	if found != "" {
		return i18n.Err("err_unknown_file", ErrOutsideChange, liveFile(pagePath))
	}
	return nil
}

// Author says who is making a change, and for a new page who backs up its owner.
type Author struct {
	Name        string   // the agent; it owns the pages it creates
	BackupOwner string   // used only when creating a page
	Sources     []Source // used only when creating a page
	// Approval is the approved request this change carries out; 0 if none.
	Approval int64
	// Note goes into the log with the change.
	Note string
	// PageID is the page a trashing or a move is for. When it is set, nothing
	// changes unless the page at the path is that very page.
	PageID string
}

// Create makes a new page.
func (s *Store) Create(pagePath, title, content string, tags []string, by Author) (Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ValidPath(pagePath); err != nil {
		return Page{}, err
	}
	tags, err := NormalizeTags(tags)
	if err != nil {
		return Page{}, err
	}
	if err := s.free(pagePath); err != nil {
		return Page{}, err
	}
	if err := s.useApproval(by.Approval, by.Name, "create", "", pagePath, 0); err != nil {
		return Page{}, err
	}
	now := s.now().UTC()
	r := Record{ID: randomHex(16), Path: pagePath, Title: title, Tags: tags, Revision: 1, Created: now, Updated: now,
		Owner: by.Name, BackupOwner: by.BackupOwner, UpdatedBy: by.Name}
	h := header{ID: r.ID, Title: title, Tags: tags, Revision: 1, Created: now, Updated: now,
		Owner: r.Owner, BackupOwner: r.BackupOwner, UpdatedBy: r.UpdatedBy, Sources: by.Sources}
	data, err := encodePage(h, content)
	if err != nil {
		return Page{}, err
	}
	r.Hash = fingerprint(data)
	if err := s.write(intent{Kind: kindWrite, After: r, OwnsCopy: true, Actor: by.Name, Action: "create", Approval: by.Approval}, data); err != nil {
		return Page{}, err
	}
	return Page{Record: r, Content: content, Sources: sources(h)}, nil
}

// current returns a page that is safe to change: it exists, it is at the
// revision the caller started from, it has no unfinished change, and its file
// and the saved copy of its version are both what Fipni saved. id is the
// page the caller means, or "" for whichever page is at the path.
func (s *Store) current(pagePath string, base int, id string) (Record, []byte, error) {
	if err := s.unblocked("", pagePath); err != nil {
		return Record{}, nil, err
	}
	r, err := s.live(pagePath)
	if err != nil {
		return r, nil, err
	}
	// A revision number alone does not say which page it is: a page keeps its
	// number when it moves or comes back from the trash, so another page can
	// be at this path with the same number.
	if id != "" && r.ID != id {
		return r, nil, ErrOtherPage
	}
	// By its ID too: an unfinished move is noted under the path it goes to,
	// while the page is still at this one. A page has one note, so a change
	// that went ahead here would write its own over the move's.
	if err := s.unblocked(r.ID, pagePath); err != nil {
		return r, nil, err
	}
	if r.Revision != base {
		return r, nil, i18n.Err("err_now_at_revision", ErrRevision, r.Revision)
	}
	data, err := s.verified(r)
	if err != nil {
		return r, nil, err
	}
	return r, data, s.intactCopy(r)
}

// Change is what an update alters. A nil field is left as it was.
type Change struct {
	Title   *string
	Content *string
	Tags    *[]string // an empty list removes every tag
	Sources *[]Source // an empty list removes every source
	Owner   *string
	// BackupOwner may be set to "" to have none.
	BackupOwner *string
	By          string // the agent making the change
	// Approval is the approved request this change carries out; 0 if none.
	Approval int64
	// Note goes into the log with the change.
	Note string
	// FixLinks marks a change of link addresses that follows a move: it is
	// logged as ActionFixLinks, which the runaway brake does not count.
	FixLinks bool
	// TransferOwner marks a person's change of nothing but a page's owners: it
	// is logged as ActionTransferOwner, and the tidy-up warnings dismissed for
	// the page stay dismissed.
	TransferOwner bool
	// PageID is the page the change is for. When it is set, nothing is saved
	// unless the page at the path is that very page.
	PageID string
}

// Update saves a new version.
func (s *Store) Update(pagePath string, base int, change Change) (Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, old, err := s.current(pagePath, base, change.PageID)
	if err != nil {
		return Page{}, err
	}
	if err := s.useApproval(change.Approval, change.By, "update", r.ID, r.Path, r.Revision); err != nil {
		return Page{}, err
	}
	h, text, err := decodePage(old)
	if err != nil {
		return Page{}, err
	}
	if change.Title != nil {
		h.Title = *change.Title
	}
	if change.Content != nil {
		text = *change.Content
	}
	if change.Tags != nil {
		if h.Tags, err = NormalizeTags(*change.Tags); err != nil {
			return Page{}, err
		}
	}
	if change.Sources != nil {
		h.Sources = *change.Sources
	}
	if change.Owner != nil {
		h.Owner = *change.Owner
	}
	if change.BackupOwner != nil {
		h.BackupOwner = *change.BackupOwner
	}
	h.Revision, h.Updated, h.UpdatedBy = r.Revision+1, s.now().UTC(), change.By
	data, err := encodePage(h, text)
	if err != nil {
		return Page{}, err
	}
	before := r.Hash
	r.Title, r.Revision, r.Updated, r.Hash = h.Title, h.Revision, h.Updated, fingerprint(data)
	r.Tags = append([]string{}, h.Tags...)
	r.Owner, r.BackupOwner, r.UpdatedBy = h.Owner, h.BackupOwner, h.UpdatedBy
	action := "update"
	if change.FixLinks {
		action = ActionFixLinks
	}
	if change.TransferOwner {
		action = ActionTransferOwner
	}
	if err := s.write(intent{Kind: kindWrite, After: r, Before: before, OwnsCopy: true, Actor: change.By, Action: action, Approval: change.Approval, Note: change.Note}, data); err != nil {
		return Page{}, err
	}
	return Page{Record: r, Content: text, Sources: sources(h)}, nil
}

// Delete moves a page to the trash. Nothing is erased.
func (s *Store) Delete(pagePath string, base int, by Author) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, _, err := s.current(pagePath, base, by.PageID)
	if err != nil {
		return Record{}, err
	}
	if err := s.useApproval(by.Approval, by.Name, "delete", r.ID, r.Path, r.Revision); err != nil {
		return Record{}, err
	}
	from := r.file()
	r.DeletedAt = s.now().UTC()
	return r, s.relocate(intent{Kind: kindMove, After: r, From: from, Actor: by.Name, Action: "delete", Approval: by.Approval, Note: by.Note})
}

// Restore brings a page back from the trash, to its old path or to a new one.
func (s *Store) Restore(id, newPath string, by Author) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.byID(id)
	if err != nil {
		return Record{}, err
	}
	if !r.Deleted() {
		return Record{}, ErrNotFound
	}
	if err := s.unblocked(id, ""); err != nil {
		return Record{}, err
	}
	if err := s.useApproval(by.Approval, by.Name, "restore_page", r.ID, r.Path, r.Revision); err != nil {
		return Record{}, err
	}
	if _, err := s.verified(r); err != nil {
		return Record{}, err
	}
	if err := s.intactCopy(r); err != nil {
		return Record{}, err
	}
	from, oldPath := r.file(), r.Path
	if newPath != "" {
		if err := ValidPath(newPath); err != nil {
			return Record{}, err
		}
		r.Path = newPath
	}
	if err := s.free(r.Path); err != nil {
		return Record{}, err
	}
	r.DeletedAt = Record{}.DeletedAt
	in := intent{Kind: kindMove, After: r, From: from, Actor: by.Name, Action: "restore_page", Approval: by.Approval, Note: by.Note}
	if r.Path != oldPath {
		in.MovedFrom = oldPath
	}
	return r, s.relocate(in)
}

// Move gives a page in use a new path. Its file moves; its text, revision and
// owners stay as they are. The old path becomes a redirect to it.
func (s *Store) Move(pagePath string, base int, newPath string, by Author) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ValidPath(newPath); err != nil {
		return Record{}, err
	}
	r, _, err := s.current(pagePath, base, by.PageID)
	if err != nil {
		return Record{}, err
	}
	// free also refuses the page's own path: a page is in use there.
	if err := s.free(newPath); err != nil {
		return Record{}, err
	}
	if err := s.useApproval(by.Approval, by.Name, "move", r.ID, r.Path, r.Revision); err != nil {
		return Record{}, err
	}
	from, oldPath := r.file(), r.Path
	r.Path = newPath
	return r, s.relocate(intent{Kind: kindMove, After: r, From: from, Actor: by.Name, Action: "move",
		Approval: by.Approval, Note: by.Note, MovedFrom: oldPath})
}
