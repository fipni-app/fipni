package web_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// A saved copy numbered above the page's revision in the database, as going
// back to an older Fipni leaves, is on the health page after the check, in
// both languages, against the page's file.
func TestTheHealthPageShowsLaterCopies(t *testing.T) {
	for lang, words := range map[string]string{
		"en": "saved versions newer than Fipni&#39;s database are in revisions/, so no new version can be saved: run fipni revert on this page",
		"es": "hay en revisions/ versiones guardadas más nuevas que la base de datos de Fipni, así que no se puede guardar ninguna nueva: ejecuta fipni revert con esta página",
	} {
		s := newSiteWith(t, lang, nil)
		page, err := s.store.Create("notes/plan", "T", "one", nil, store.Author{Name: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.dir, "revisions", page.ID, "2.md"), []byte("left by a newer database"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.store.Check(); err != nil {
			t.Fatal(err)
		}
		body(t, s.get("GET", "/web/health", s.login()), http.StatusOK, []string{
			`<li><span class="path">pages/notes/plan.md</span>: ` + words + `</li>`,
		})
	}
}
