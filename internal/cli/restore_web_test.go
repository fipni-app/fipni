package cli

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
)

// fipni restore tells the person that web page logins have ended too, and how
// to get a new link, in English and in Spanish.
func TestRestoreSaysWebLoginsEnd(t *testing.T) {
	in := newInstall(t)
	made, err := backup.Create(in.store, backup.Options{DataDir: in.dir, Dir: filepath.Join(t.TempDir(), "backups"),
		Kind: backup.Manual, Keep: 1, Version: "test", Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string]string{
		"en": "Web page logins end too: for a new link, run fipni web.",
		"es": "También se cierran las sesiones de la página web: para un enlace nuevo, ejecuta fipni web.",
	} {
		code, out, errs := in.fipni(lang, "restore", "--data", filepath.Join(t.TempDir(), "restored-"+lang), made.File)
		if code != exitOK {
			t.Fatalf("restore (%s): exit %d: %s", lang, code, errs)
		}
		contains(t, "restore "+lang, out, want)
	}
}
