package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// After the database is put back from before the pages were edited, accept
// and revert name each saved copy they moved out of the way, and the copy is
// there; also when the command then fails.
func TestAcceptAndRevertNameTheCopiesTheyMove(t *testing.T) {
	in := newInstall(t)
	for _, p := range []string{"notes/a", "notes/b", "notes/c"} {
		if _, err := in.store.Create(p, "T", "one", nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	in.store.Close()
	saved := map[string][]byte{}
	for _, name := range []string{"fipni.db", "fipni.db-wal", "fipni.db-shm"} {
		if data, err := os.ReadFile(filepath.Join(in.dir, name)); err == nil {
			saved[name] = data
		}
	}
	s, err := store.Open(in.dir)
	if err != nil {
		t.Fatal(err)
	}
	copies, edited := map[string]string{}, "edited after the save"
	for _, p := range []string{"notes/a", "notes/b", "notes/c"} {
		page, err := s.Update(p, 1, store.Change{Content: &edited})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(in.dir, "revisions", page.ID, "2.md"))
		if err != nil {
			t.Fatal(err)
		}
		copies[p] = string(data)
	}
	s.Close()
	for _, name := range []string{"fipni.db", "fipni.db-wal", "fipni.db-shm"} {
		os.Remove(filepath.Join(in.dir, name))
		if data, ok := saved[name]; ok {
			if err := os.WriteFile(filepath.Join(in.dir, name), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	// A folder where notes/c's file should be: revert fails after the move.
	if err := os.Remove(filepath.Join(in.dir, "pages", "notes", "c.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(in.dir, "pages", "notes", "c.md"), 0o700); err != nil {
		t.Fatal(err)
	}

	// The check fails, and names each page's file with what to run.
	for lang, words := range map[string]string{
		"en": "saved versions newer than Fipni's database are in revisions/, so no new version can be saved: run fipni revert on this page",
		"es": "hay en revisions/ versiones guardadas más nuevas que la base de datos de Fipni, así que no se puede guardar ninguna nueva: ejecuta fipni revert con esta página",
	} {
		code, out, errs := in.fipni(lang, "check")
		if code != exitFailed {
			t.Fatalf("check in %s: exit %d, %s", lang, code, errs)
		}
		contains(t, "check", out, `"pages/notes/a.md": `+words, `"pages/notes/b.md": `+words)
	}

	moved := "A saved version newer than Fipni's database was moved to "
	for _, c := range []struct {
		lang, command, page, said, done string
		code                            int
	}{
		{"en", "accept", "notes/a", moved, `"notes/a" is now at revision 2`, exitOK},
		{"es", "revert", "notes/b", "Una versión guardada más nueva que la base de datos de Fipni se ha movido a ", `"notes/b" (versión 1)`, exitOK},
		{"en", "revert", "notes/c", moved, "", exitFailed},
	} {
		code, out, errs := in.fipni(c.lang, c.command, c.page)
		if code != c.code {
			t.Fatalf("%s %s: exit %d, %s", c.command, c.page, code, errs)
		}
		contains(t, c.command, out, c.said, c.done)
		_, rest, _ := strings.Cut(out, c.said)
		named, _, _ := strings.Cut(rest, "\n")
		if !strings.HasPrefix(named, filepath.Join(in.dir, "conflicts")+string(filepath.Separator)) || !strings.Contains(named, "-later-2-") {
			t.Errorf("%s named %q", c.command, named)
		}
		if data, err := os.ReadFile(named); err != nil || string(data) != copies[c.page] {
			t.Errorf("%s: the copy named is not the saved version 2: %v", c.command, err)
		}
	}
}
