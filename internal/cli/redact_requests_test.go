package cli

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// A request to change a page keeps the text it would save. After fipni redact
// --yes that copy is gone too: from every file of the data folder, and from a
// backup made afterwards, for a request that waits and for one approved and not
// applied yet. What is taken out here is a source that the person names, with
// its quote. The dry run says which requests would go, and cancels none. A
// request about another page stays. Made-up words.
func TestRedactCancelsRequestsToChangeThePage(t *testing.T) {
	in := newInstall(t)
	marker := "madeupmarkerword"
	list := []store.Source{{From: "a talk", Quote: "words with the " + marker}}
	for _, p := range []core.NewPage{{Path: "notes/talk", Title: "Talk", Content: "x", Sources: list}, {Path: "notes/other", Title: "Other", Content: "x"}} {
		if _, err := in.service.Create("alice", p); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(path string, change store.Change) int64 {
		t.Helper()
		_, err := in.service.Update("bob", path, 1, change)
		return waits(t, err)
	}
	approved := ask("notes/talk", store.Change{Sources: &list})
	if _, err := in.store.Decide(approved, true); err != nil {
		t.Fatal(err)
	}
	text := "the " + marker + " again"
	waiting := ask("notes/talk", store.Change{Content: &text})
	title := "Another title"
	other := ask("notes/other", store.Change{Title: &title})
	in.store.Close()

	named := fmt.Sprintf("cancelled too, as each keeps a copy of the text it would save: #%d, #%d. ", approved, waiting)
	code, out, errs := in.fipni("en", "redact", "--revision", "1", "--source", "1", "notes/talk")
	if code != exitOK {
		t.Fatalf("dry run: exit %d: %s", code, errs)
	}
	contains(t, "dry run", out, named, "Nothing has been changed yet.")
	_, out, _ = in.fipni("es", "redact", "--revision", "1", "--source", "1", "notes/talk")
	contains(t, "en español", out, fmt.Sprintf("También se cancelan estas solicitudes de cambiar la página, porque cada una guarda una copia del texto que pondría: #%d, #%d. ", approved, waiting))
	// If this fails, the dry run changed something, or the test no longer sets up what it is for.
	if got := filesHolding(t, in.dir, []string{marker}); !slices.Contains(got, "fipni.db") {
		t.Fatalf("before the redaction, the words are in %v, want fipni.db too", got)
	}

	code, out, errs = in.fipni("en", "redact", "--revision", "1", "--source", "1", "--yes", "notes/talk")
	if code != exitOK {
		t.Fatalf("redact: exit %d: %s", code, errs)
	}
	contains(t, "redact", out, named, "Done.")
	if got := filesHolding(t, in.dir, []string{marker}); len(got) > 0 {
		t.Errorf("after the redaction, the words are still in %v", got)
	}

	s, err := store.Open(in.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	in.store = s
	wantRequest(t, in, approved, store.ApprovalCancelled)
	wantRequest(t, in, waiting, store.ApprovalCancelled)
	wantRequest(t, in, other, store.ApprovalPending)
	made, err := backup.Create(s, backup.Options{DataDir: in.dir, Dir: filepath.Join(t.TempDir(), "backups"),
		Kind: backup.Manual, Keep: 1, Version: "test", Now: time.Now})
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
		if bytes.Contains(data, []byte(marker)) {
			t.Errorf("a backup made after the redaction holds the words, in %s", f.Name)
		}
	}
}

// A redaction cut off after the pages were scrubbed leaves the requests. Running
// it again with --yes cancels them, though no saved version has anything left to
// take out; without --yes it says nothing of them. A page with no request is
// redacted without a word about requests.
func TestRedactAgainCancelsTheRequestsThatWereLeft(t *testing.T) {
	in := newInstall(t)
	if _, err := in.service.Create("alice", core.NewPage{Path: "notes/talk", Title: "Talk", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	text := "madeupmarkerword"
	_, err := in.service.Update("bob", "notes/talk", 1, store.Change{Content: &text})
	id := waits(t, err)
	in.store.Close()

	if _, out, _ := in.fipni("en", "redact", "notes/talk"); strings.Contains(out, "cancelled") || !strings.Contains(out, "Nothing was changed.") {
		t.Errorf("without --yes: %q", out)
	}
	_, out, _ := in.fipni("en", "redact", "--yes", "notes/talk")
	contains(t, "with --yes", out, "no saved version was changed", fmt.Sprintf("the text it would save: #%d. ", id))
	if got := filesHolding(t, in.dir, []string{text}); len(got) > 0 {
		t.Errorf("the words are still in %v", got)
	}
	if _, out, _ = in.fipni("en", "redact", "--yes", "notes/talk"); strings.Contains(out, "cancelled") {
		t.Errorf("with no request left: %q", out)
	}
}
