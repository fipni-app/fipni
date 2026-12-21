package cli

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

// fipni restore tells the person that web page logins have ended too, and how
// to get a new link, in English and in Spanish. The web password set before
// the backup is not in the restored data.
func TestRestoreSaysWebLoginsEnd(t *testing.T) {
	in := newInstall(t)
	if _, err := core.SetWebPassword(in.store.Access, "me", "a good long password"); err != nil {
		t.Fatal(err)
	}
	made, err := backup.Create(in.store, backup.Options{DataDir: in.dir, Dir: filepath.Join(t.TempDir(), "backups"),
		Kind: backup.Manual, Keep: 1, Version: "test", Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	for lang, want := range map[string]string{
		"en": "Web page logins end too, and the web password is cleared: for a new link, run fipni web; to set the password again, fipni web password --user NAME.",
		"es": "También se cierran las sesiones de la página web y se borra la contraseña web: para un enlace nuevo, ejecuta fipni web; para volver a ponerla, fipni web password --user NOMBRE.",
	} {
		into := filepath.Join(t.TempDir(), "restored-"+lang)
		code, out, errs := in.fipni(lang, "restore", "--data", into, made.File)
		if code != exitOK {
			t.Fatalf("restore (%s): exit %d: %s", lang, code, errs)
		}
		contains(t, "restore "+lang, out, want)
		restored, err := store.OpenAccess(into)
		if err != nil {
			t.Fatal(err)
		}
		_, _, found, err := restored.WebAdmin()
		restored.Close()
		if err != nil || found {
			t.Errorf("restore (%s): the web password came back: %v %v", lang, found, err)
		}
	}
}
