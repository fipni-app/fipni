package store

import (
	"database/sql"
	"errors"
)

// Redirect returns the page an old path leads to, wherever it is now, even in
// the trash. ErrNotFound means no redirect is there.
func (a *Access) Redirect(pagePath string) (Record, error) {
	var id string
	err := a.db.QueryRow("SELECT page_id FROM redirects WHERE path = ?", pagePath).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	return a.PageRecord(id)
}

// RedirectsTo lists the old paths that lead to a page, sorted. An old path
// another page in use now holds is left out: links to it reach that page, so
// they are not this page's to count or fix.
func (a *Access) RedirectsTo(id string) ([]string, error) {
	rows, err := a.db.Query("SELECT path FROM redirects WHERE page_id = ? AND path NOT IN "+
		"(SELECT path FROM pages WHERE deleted_at = '') ORDER BY path", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
