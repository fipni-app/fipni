package cli

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// After fipni redact --yes, the text taken out is in no file of the data folder
// (but conflicts/, which the docs name) and in no file of a backup made
// afterwards: looked for in the bytes, not through search. The search index
// keeps words in small letters, so both forms are looked for. Made-up value.
func TestRedactLeavesNoCopyInTheDatabaseOrALaterBackup(t *testing.T) {
	in := newInstall(t)
	value := strings.Join([]string{"AK", "IA", "QWERTYUIOPASDFGH"}, "")
	forms := []string{value, strings.ToLower(value)}
	// Written straight to the store, as an older Fipni without the scanner would.
	if _, err := in.store.Create("ops/aws", "AWS", "the key\n"+value+"\nend", nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"garden/a", "garden/b", "garden/c", "notes/d", "notes/e"} {
		if _, err := in.store.Create(p, "Other", "plain words about gardens and routers", nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	in.store.Close()
	if code, _, errs := in.fipni("en", "redact", "--yes", "ops/aws"); code != exitOK {
		t.Fatalf("redact: exit %d: %s", code, errs)
	}

	for _, name := range filesHolding(t, in.dir, forms) {
		t.Errorf("after the redaction, %s still holds the text taken out", name)
	}

	s, err := store.Open(in.dir)
	if err != nil {
		t.Fatal(err)
	}
	made, err := backup.Create(s, backup.Options{DataDir: in.dir, Dir: filepath.Join(t.TempDir(), "backups"),
		Kind: backup.Manual, Keep: 1, Version: "test", Now: time.Now})
	s.Close()
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(made.File)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, form := range forms {
			if bytes.Contains(data, []byte(form)) {
				t.Errorf("a backup made after the redaction holds the text taken out, in %s", f.Name)
			}
		}
	}
}

// A redaction can stop after the saved versions were scrubbed and before the
// database was written afresh (the power goes, or the disk is full). Running
// fipni redact --yes again finishes it, though no saved version has anything
// left to take out, and says what it did. Without --yes nothing is changed.
// Made-up value.
func TestRedactAgainFinishesOneThatWasCutOff(t *testing.T) {
	in := newInstall(t)
	value := strings.Join([]string{"AK", "IA", "QWERTYUIOPASDFGH"}, "")
	forms := []string{value, strings.ToLower(value)}
	page, err := in.store.Create("ops/aws", "AWS", "the key\n"+value+"\nend", nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"garden/a", "garden/b", "garden/c", "notes/d", "notes/e"} {
		if _, err := in.store.Create(p, "Other", "plain words about gardens and routers", nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	// What core.Redact does, but for its last step.
	content, parts := core.Scrub(page.Content, nil)
	if _, err := in.store.Redact(page.ID, 1, page.Title, content, nil, nil, parts); err != nil {
		t.Fatal(err)
	}
	in.store.Close()

	code, out, _ := in.fipni("en", "redact", "ops/aws")
	if code != exitOK || !strings.Contains(out, "Nothing was changed.") {
		t.Errorf("without --yes: exit %d, %q", code, out)
	}
	// If this fails, the test no longer sets up what it is for.
	if got := filesHolding(t, in.dir, forms); !slices.Equal(got, []string{"fipni.db"}) {
		t.Fatalf("before running it again, the words are in %v, want only fipni.db", got)
	}

	code, out, errs := in.fipni("en", "redact", "--yes", "ops/aws")
	if code != exitOK {
		t.Fatalf("running it again: exit %d: %s", code, errs)
	}
	contains(t, "running it again", out, `Nothing that looks like a secret was found in "ops/aws"`,
		"no saved version was changed", "The database was written afresh")
	if got := filesHolding(t, in.dir, forms); len(got) > 0 {
		t.Errorf("after running it again, the text taken out is still in %v", got)
	}
	_, out, _ = in.fipni("es", "redact", "--yes", "ops/aws")
	contains(t, "en español", out, "no se ha cambiado ninguna versión guardada", "se ha reescrito la base de datos")
}

// filesHolding names the files of a data folder that hold any of the texts,
// looked for in their bytes. conflicts/ is left out: the docs name it as out of
// a redaction's reach.
func filesHolding(t *testing.T, dir string, texts []string) []string {
	t.Helper()
	var held []string
	err := filepath.WalkDir(dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, name)
		if err != nil || strings.HasPrefix(rel, "conflicts"+string(filepath.Separator)) {
			return err
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(texts, func(s string) bool { return bytes.Contains(data, []byte(s)) }) {
			held = append(held, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return held
}
