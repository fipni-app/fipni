package cli

import (
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

func TestRedactCommand(t *testing.T) {
	in := newInstall(t)
	value := strings.Join([]string{"AK", "IA", "ZYXWVUTSRQPONMLK"}, "")
	// Written straight to the store, as an older Fipni without the scanner would.
	page, err := in.store.Create("ops/aws", "AWS", "the key\n"+value+"\nend", nil, store.Author{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}

	// While the server holds the data, it is refused, like accept and revert.
	code, _, errs := in.fipni("en", "redact", "ops/aws")
	if code != exitFailed || !strings.Contains(errs, "Stop it first") {
		t.Errorf("while serving: exit %d, %q", code, errs)
	}
	in.store.Close()

	code, out, _ := in.fipni("en", "redact", "ops/aws")
	if code != exitOK {
		t.Fatalf("dry run: exit %d", code)
	}
	contains(t, "dry run", out, `Redacting "ops/aws"`, "version 1: line 2, a token in the text",
		"the scrubbed text is saved as a new version 2", "Nothing has been changed yet. To do it: fipni redact --yes ops/aws")
	// The person types what Fipni suggested: it must work.
	code, out, _ = in.fipni("es", suggested(t, out)...)
	if code != exitOK {
		t.Fatalf("the suggested command: exit %d", code)
	}
	contains(t, "hecho", out, "versión 1: línea 2, un token en el texto", "Hecho.", "conflicts/")
	for _, shown := range []string{out, errs} {
		if strings.Contains(shown, value) {
			t.Errorf("the value was shown: %q", shown)
		}
	}
	_, out, _ = in.fipni("en", "redact", "ops/aws")
	contains(t, "again", out, "Nothing that looks like a secret was found")

	_, out, _ = in.fipni("en", "log")
	contains(t, "log", out, `person       redact "ops/aws" r1 ("revision 1: 1 taken out")`)

	s, err := store.Open(in.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, n := range []int{1, 2} {
		if p, err := s.Revision(page.ID, n); err != nil || strings.Contains(p.Content, value) {
			t.Errorf("revision %d: %v", n, err)
		}
	}

	for _, bad := range [][]string{{"redact"}, {"redact", "--line", "2", "ops/aws"}, {"redact", "--line", "x", "--revision", "1", "ops/aws"}} {
		if code, _, _ := in.fipni("en", bad...); code == exitOK {
			t.Errorf("%v: exit OK", bad)
		}
	}
}

// With --revision and --line, the suggested command carries them, in the
// order the program reads them, and works as typed.
func TestRedactSuggestsTheExactCommand(t *testing.T) {
	in := newInstall(t)
	if _, err := in.service.Create("alice", core.NewPage{Path: "home/door", Title: "Door", Content: "code\n4321\nend"}); err != nil {
		t.Fatal(err)
	}
	in.store.Close()
	_, out, _ := in.fipni("en", "redact", "--revision", "1", "--line", "2", "home/door")
	contains(t, "dry run", out, "To do it: fipni redact --revision 1 --line 2 --yes home/door")
	if code, out, errs := in.fipni("en", suggested(t, out)...); code != exitOK || !strings.Contains(out, "Done.") {
		t.Errorf("the suggested command: exit %d %q %q", code, out, errs)
	}
}
