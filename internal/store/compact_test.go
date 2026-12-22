package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// Compact says so when it could not empty the database's side file because
// something else was reading the database, instead of reporting success.
func TestCompactSaysWhenTheDatabaseIsInUse(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if _, err := s.Create("p", "T", "some words", nil, Author{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Compact(); err != nil {
		t.Fatalf("with the database to itself: %v", err)
	}
	other, err := sql.Open("sqlite", filepath.Join(dir, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	tx, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM pages").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("p", 1, Change{Content: text("other words")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA busy_timeout = 50"); err != nil { // not 30 seconds
		t.Fatal(err)
	}
	if err := s.Compact(); !errors.Is(err, ErrStillInUse) {
		t.Errorf("with another reader: %v, want ErrStillInUse", err)
	}
}
