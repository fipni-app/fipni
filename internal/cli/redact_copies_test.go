package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/store"
)

// redact --yes names every copy of the database kept from before upgrades, with
// its date, as a redaction does not reach them: also when it found nothing left
// to take out, which is how one that was cut off is finished. With no copies
// there is nothing to say, and a dry run says nothing of them. The copies stay
// as they are. Made-up values.
func TestRedactNamesTheCopiesFromBeforeUpgrades(t *testing.T) {
	in := newInstall(t)
	value := strings.Join([]string{"AK", "IA", "ZYXWVUTSRQPONMLK"}, "")
	for _, path := range []string{"ops/one", "ops/two"} {
		if _, err := in.store.Create(path, "AWS", "the key\n"+value+"\nend", nil, store.Author{Name: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	in.store.Close()

	const named = "before-upgrade"
	if code, out, _ := in.fipni("en", "redact", "--yes", "ops/one"); code != exitOK || !strings.Contains(out, "Done.") || strings.Contains(out, named) || strings.Contains(out, "from before upgrades") {
		t.Errorf("with no copies: exit %d\n%s", code, out)
	}

	older, newer := filepath.Join(in.dir, "fipni.db.before-upgrade-from-9"), filepath.Join(in.dir, "fipni.db.before-upgrade-from-12")
	days := map[string]time.Time{older: time.Date(2026, 1, 2, 3, 4, 0, 0, time.Local), newer: time.Date(2026, 2, 3, 4, 5, 0, 0, time.Local)}
	for name, day := range days {
		if err := os.WriteFile(name, []byte("made up: "+value), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(name, day, day); err != nil {
			t.Fatal(err)
		}
	}
	const en = `
These copies of the database, from before upgrades, are in the data folder too. They may still hold text that was taken out:
  fipni.db.before-upgrade-from-9, dated 2026-01-02 03:04
  fipni.db.before-upgrade-from-12, dated 2026-02-03 04:05
Fipni does not delete them. Deleting one takes away that way back to the older Fipni: see docs/backups.md.
`
	const es = `
Estas copias de la base de datos, de antes de actualizar, también están en la carpeta de datos. Pueden conservar texto que se tachó:
  fipni.db.before-upgrade-from-9, con fecha 2026-01-02 03:04
  fipni.db.before-upgrade-from-12, con fecha 2026-02-03 04:05
Fipni no las borra. Si borras una, pierdes esa forma de volver al Fipni anterior: consulta docs/es/backups.md.
`
	if code, out, _ := in.fipni("en", "redact", "ops/two"); code != exitOK || strings.Contains(out, named) {
		t.Errorf("a dry run: exit %d\n%s", code, out)
	}
	for _, c := range []struct{ what, lang, says, want string }{
		{"the redaction", "en", "Done.", en}, {"nothing left", "en", "so no saved version was changed", en},
		{"nothing left, in Spanish", "es", "no se ha cambiado ninguna versión guardada", es},
	} {
		code, out, _ := in.fipni(c.lang, "redact", "--yes", "ops/two")
		if code != exitOK || !strings.Contains(out, c.says) || !strings.HasSuffix(out, c.want) {
			t.Errorf("%s: exit %d, got:\n%s\nwant at the end:%s", c.what, code, out, c.want)
		}
		if strings.Contains(out, value) {
			t.Errorf("%s: the value was shown", c.what)
		}
	}
	if code, out, _ := in.fipni("en", "redact", "ops/two"); code != exitOK || !strings.Contains(out, "Nothing was changed.") || strings.Contains(out, named) {
		t.Errorf("a dry run that finds nothing: exit %d\n%s", code, out)
	}
	for name, day := range days {
		data, err := os.ReadFile(name)
		info, err2 := os.Stat(name)
		if err != nil || err2 != nil || string(data) != "made up: "+value || !info.ModTime().Equal(day) {
			t.Errorf("%s was changed: %v %v", name, err, err2)
		}
	}
}

// When a redaction is the first command after an upgrade, the copy it makes of
// the database on opening it holds the text, so it is named too.
func TestRedactNamesTheCopyItsOwnUpgradeMade(t *testing.T) {
	in := newInstall(t)
	value := strings.Join([]string{"AK", "IA", "ZYXWVUTSRQPONMLK"}, "")
	if _, err := in.store.Create("ops/aws", "AWS", "the key\n"+value+"\nend", nil, store.Author{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	in.store.Close()
	layout16(t, in.dir)
	code, out, errs := in.fipni("en", "redact", "--yes", "ops/aws")
	if code != exitOK || !strings.Contains(out, "Done.") || !strings.Contains(out, "\n  fipni.db.before-upgrade-from-16, dated ") {
		t.Errorf("exit %d %s\n%s", code, errs, out)
	}
	// If this fails, the test no longer shows what the warning is for.
	copied, err := os.ReadFile(filepath.Join(in.dir, "fipni.db.before-upgrade-from-16"))
	if err != nil || !bytes.Contains(bytes.ToLower(copied), []byte(strings.ToLower(value))) {
		t.Errorf("the copy does not hold the text: %v", err)
	}
}
