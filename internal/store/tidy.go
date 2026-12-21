package store

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// TidyDismissal is a tidy-up warning the person said is fine (M12). It stays
// hidden while Fingerprints still matches what the warning is about.
type TidyDismissal struct {
	Code         string
	Kind         string
	About        string // what it was about, for people: paths or a to-do's number
	Fingerprints string
	At           time.Time
}

// ErrNotDismissed is undismissing a code that is not dismissed.
var ErrNotDismissed = i18n.Err("err_tidy_not_dismissed")

// BadTidyCodes is the refusal of a dismiss or undismiss: why, and every code
// it is about, so the person can put them all right at once. Nothing was
// changed, for the good codes either (the maintainer's decision, M14).
func BadTidyCodes(why error, codes []string) error {
	var quoted []string
	for _, c := range codes {
		quoted = append(quoted, strconv.Quote(c))
	}
	return i18n.Err("err_tidy_codes", why, strings.Join(quoted, ", "))
}

// TidyDismissals returns every dismissal, by code: the fingerprints it was
// dismissed with.
func (a *Access) TidyDismissals() (map[string]string, error) {
	rows, err := a.db.Query("SELECT code, fingerprints FROM tidy_dismissed")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var code, fingerprints string
		if err := rows.Scan(&code, &fingerprints); err != nil {
			return nil, err
		}
		out[code] = fingerprints
	}
	return out, rows.Err()
}

// DismissTidy saves dismissals, each in place of any earlier one with the same
// code and with a log line of its own, in one step: all of them, or none. Only
// the person dismisses.
func (a *Access) DismissTidy(dismissals ...TidyDismissal) error {
	return a.change(func(tx *sql.Tx) error {
		for _, d := range dismissals {
			if _, err := tx.Exec(`INSERT INTO tidy_dismissed (code, kind, about, fingerprints, dismissed) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT (code) DO UPDATE SET kind = excluded.kind, about = excluded.about,
				fingerprints = excluded.fingerprints, dismissed = excluded.dismissed`,
				d.Code, d.Kind, d.About, d.Fingerprints, a.now().UnixNano()); err != nil {
				return err
			}
			if err := logEntry(tx, a.now(), Entry{Agent: Person, Action: "tidy_dismiss", Path: d.Code, Detail: d.Kind + " " + d.About}); err != nil {
				return err
			}
		}
		return nil
	})
}

// carryDismissals keeps a page's dismissed warnings dismissed through a change
// of nothing but its owners. The owner is written in the page file, so the
// file's fingerprint changes, and a dismissal holds only while the fingerprints
// saved with it are the pages' own. It puts the new one, r's, where the one in
// the page's record stands. A dismissal that had already stopped holding has
// another fingerprint, so it is left as it is. It runs in the transaction that
// saves the new record, just before it: neither can happen without the other.
func carryDismissals(tx *sql.Tx, r Record) error {
	_, err := tx.Exec("UPDATE tidy_dismissed SET fingerprints = replace(fingerprints, (SELECT hash FROM pages WHERE id = ?), ?)",
		r.ID, r.Hash)
	return err
}

// UndismissTidy deletes dismissals, so their warnings show again, and logs each,
// in one step: all of them, or, when a code is not dismissed, none. It returns
// what was dismissed, in the order of the codes.
func (a *Access) UndismissTidy(codes ...string) ([]TidyDismissal, error) {
	var out []TidyDismissal
	err := a.change(func(tx *sql.Tx) error {
		var bad []string
		for _, code := range codes {
			d := TidyDismissal{Code: code}
			var at int64
			err := tx.QueryRow("SELECT kind, about, fingerprints, dismissed FROM tidy_dismissed WHERE code = ?", code).
				Scan(&d.Kind, &d.About, &d.Fingerprints, &at)
			if errors.Is(err, sql.ErrNoRows) {
				bad = append(bad, code)
				continue
			}
			if err != nil {
				return err
			}
			d.At = fromNanos(at)
			out = append(out, d)
		}
		if len(bad) > 0 {
			return BadTidyCodes(ErrNotDismissed, bad)
		}
		for _, d := range out {
			if _, err := tx.Exec("DELETE FROM tidy_dismissed WHERE code = ?", d.Code); err != nil {
				return err
			}
			if err := logEntry(tx, a.now(), Entry{Agent: Person, Action: "tidy_undismiss", Path: d.Code, Detail: d.Kind + " " + d.About}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
