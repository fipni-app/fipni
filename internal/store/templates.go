package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/fipni-app/fipni/internal/i18n"
)

// ErrNoSuchTemplate means there is no template by that name.
var ErrNoSuchTemplate = i18n.Err("err_no_template")

// Template is one of the person's own page templates.
type Template struct {
	Name    string
	Text    string
	Created time.Time
	Updated time.Time
	Version int
}

func scanTemplate(row interface{ Scan(...any) error }) (Template, error) {
	var p Template
	var created, updated int64
	err := row.Scan(&p.Name, &p.Text, &created, &updated, &p.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoSuchTemplate
	}
	p.Created, p.Updated = fromNanos(created), fromNanos(updated)
	return p, err
}

// Templates lists the person's own templates, by name.
func (a *Access) Templates() ([]Template, error) {
	rows, err := a.db.Query("SELECT name, text, created, updated, version FROM templates ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		p, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Template returns one of the person's own templates.
func (a *Access) Template(name string) (Template, error) {
	return scanTemplate(a.db.QueryRow("SELECT name, text, created, updated, version FROM templates WHERE name = ?", name))
}

// SetTemplate saves a template of the person's own, new or replacing the one
// of that name. internal/core has checked the name and the text.
func (a *Access) SetTemplate(name, text string) (Template, error) {
	err := a.change(func(tx *sql.Tx) error {
		now := a.now().UnixNano()
		if _, err := tx.Exec(`INSERT INTO templates (name, text, created, updated) VALUES (?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET text = excluded.text, updated = excluded.updated, version = version + 1`,
			name, text, now, now); err != nil {
			return err
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "template_set", Path: name})
	})
	if err != nil {
		return Template{}, err
	}
	return a.Template(name)
}

// RemoveTemplate deletes one of the person's own templates. Pages made from
// it are not touched: they never refer back to it.
func (a *Access) RemoveTemplate(name string) error {
	return a.change(func(tx *sql.Tx) error {
		result, err := tx.Exec("DELETE FROM templates WHERE name = ?", name)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(ErrNoSuchTemplate, err)
		}
		return logEntry(tx, a.now(), Entry{Agent: Person, Action: "template_remove", Path: name})
	})
}
