package cli

import (
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/store"
)

// fipni redact --source N takes out a page's Nth source, in the version given
// with --revision; the dry run names it and suggests the exact command. Made-up
// values only.
func TestRedactNamesASource(t *testing.T) {
	in := newInstall(t)
	page, err := in.store.Create("notes/src", "Src", "facts", nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.store.Update("notes/src", 1, store.Change{Sources: &[]store.Source{{From: "the madeupmeeting notes"}, {From: "https://someone:madeuppass77@example.com/feed"}}}); err != nil {
		t.Fatal(err)
	}
	in.store.Close()

	code, out, _ := in.fipni("en", "redact", "--revision", "2", "--source", "1", "notes/src")
	if code != exitOK {
		t.Fatalf("dry run: exit %d", code)
	}
	contains(t, "dry run", out, "version 2: source 2, a password; source 1, as you asked",
		"To do it: fipni redact --revision 2 --source 1 --yes notes/src")
	code, out, _ = in.fipni("es", suggested(t, out)...)
	if code != exitOK {
		t.Fatalf("the suggested command: exit %d", code)
	}
	contains(t, "hecho", out, "versión 2: fuente 2, una contraseña; fuente 1, como pediste", "Hecho.")
	if strings.Contains(out, "madeup") {
		t.Errorf("a value was shown: %q", out)
	}

	s, err := store.Open(in.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, n := range []int{2, 3} {
		v, err := s.Revision(page.ID, n)
		if err != nil {
			t.Fatal(err)
		}
		for _, src := range v.Sources {
			if strings.Contains(src.From, "madeup") {
				t.Errorf("version %d still holds a source: %+v", n, v.Sources)
			}
		}
	}
	s.Close()

	code, _, errs := in.fipni("en", "redact", "--source", "1", "notes/src")
	if code == exitOK || !strings.Contains(errs, "--revision") {
		t.Errorf("--source without --revision: exit %d, %q", code, errs)
	}
	code, _, errs = in.fipni("en", "redact", "--revision", "2", "--source", "5", "notes/src")
	if code == exitOK || !strings.Contains(errs, "version 2 has 2 source(s)") {
		t.Errorf("--source 5: exit %d, %q", code, errs)
	}
}

// A tag that looks like it holds a secret is named by its place, and goes whole.
// Made-up values only.
func TestRedactSaysWhichTagGoes(t *testing.T) {
	in := newInstall(t)
	token := "gh" + "p_" + strings.Repeat("a1", 18)
	if _, err := in.store.Create("notes/tags", "Tags", "facts", []string{"garden", token}, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	in.store.Close()
	code, out, _ := in.fipni("en", "redact", "notes/tags")
	if code != exitOK {
		t.Fatalf("dry run: exit %d", code)
	}
	contains(t, "dry run", out, "version 1: tag 2, a token (the whole tag goes)")
	code, again, _ := in.fipni("es", suggested(t, out)...)
	if code != exitOK {
		t.Fatalf("the suggested command: exit %d", code)
	}
	contains(t, "hecho", again, "versión 1: etiqueta 2, un token (se quita entera)", "Hecho.")
	if strings.Contains(out+again, token) {
		t.Errorf("the tag was shown: %q %q", out, again)
	}
}
