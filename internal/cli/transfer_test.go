package cli

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
	_ "modernc.org/sqlite"
)

// owned makes a page owned by one agent, with a backup owner or "".
func (in install) owned(who, path, backup string) {
	in.t.Helper()
	if _, err := in.service.Create(who, core.NewPage{Path: path, Title: "T", Content: "x", BackupOwner: backup}); err != nil {
		in.t.Fatal(err)
	}
}

// owner is a page's owner and revision in a closed data folder.
func (in install) owner(path string) (string, int) {
	in.t.Helper()
	s, err := store.Open(in.dir)
	if err != nil {
		in.t.Fatal(err)
	}
	defer s.Close()
	p, err := s.Get(path)
	if err != nil {
		in.t.Fatal(err)
	}
	return p.Owner, p.Revision
}

// The whole output of a dry run and of doing it, in both languages. The dry
// run works while the server runs and changes nothing; the command it prints
// works as typed.
func TestTransferOwnerFromTheCommandLine(t *testing.T) {
	in := newInstall(t)
	in.owned("alice", "wiki/mine", "")
	in.owned("alice", "wiki/with-bob", "bob")
	in.owned("alice", "other/mine", "")
	in.owned("bob", "wiki/bobs", "alice")

	const wantEN = `Giving the pages alice owns to bob, in the folder "wiki/", would change 2 page(s):
  "wiki/mine"
  "wiki/with-bob"                left without a backup owner, as bob cannot be both
Pages in use where alice is only the backup owner: 1. They are left as they are.
Only owners change. Pages in the trash, to-dos and secrets stay as they are.
Nothing has been changed yet. To do it: fipni transfer-owner --from alice --to bob --folder wiki --yes
`
	const wantES = `El cambio de dueño de las páginas de alice a bob, en la carpeta "wiki/", afectaría a 2 página(s):
  "wiki/mine"
  "wiki/with-bob"                se queda sin dueño suplente, porque bob no puede ser las dos cosas
Páginas en uso donde alice es solo el dueño suplente: 1. Se quedan como están.
Solo cambian los dueños. Las páginas de la papelera, las tareas y los secretos se quedan como están.
Todavía no se ha cambiado nada. Para hacerlo: fipni transfer-owner --from alice --to bob --folder wiki --yes
`
	var out string
	for lang, want := range map[string]string{"es": wantES, "en": wantEN} {
		code, got, errs := in.fipni(lang, "transfer-owner", "--from", "alice", "--to", "bob", "--folder", "wiki/")
		if code != exitOK || got != want {
			t.Fatalf("%s: exit %d %q, got:\n%s\nwant:\n%s", lang, code, errs, got, want)
		}
		if lang == "en" {
			out = got
		}
	}
	in.store.Close()
	if owner, revision := in.owner("wiki/mine"); owner != "alice" || revision != 1 {
		t.Fatalf("the dry run changed a page: %s r%d", owner, revision)
	}

	code, out, errs := in.fipni("en", suggested(t, out)...)
	const did = `Giving the pages alice owns to bob, in the folder "wiki/": 2 page(s).
  "wiki/mine"                    done
  "wiki/with-bob"                done; left without a backup owner, as bob cannot be both
Pages in use where alice is only the backup owner: 1. They are left as they are.
Only owners change. Pages in the trash, to-dos and secrets stay as they are.
`
	if code != exitOK || out != did {
		t.Fatalf("the suggested command: exit %d %q, got:\n%s\nwant:\n%s", code, errs, out, did)
	}
	for path, want := range map[string]string{"wiki/mine": "bob", "wiki/with-bob": "bob", "other/mine": "alice", "wiki/bobs": "bob"} {
		if owner, _ := in.owner(path); owner != want {
			t.Errorf("%s: owned by %s, want %s", path, owner, want)
		}
	}
	_, out, _ = in.fipni("en", "log")
	contains(t, "log", out, `person       transfer_owner "wiki/mine" r2 ("owner alice to bob")`)
	if code, out, _ := in.fipni("en", "check"); code != exitOK {
		t.Errorf("fipni check: exit %d\n%s", code, out)
	}

	// The rest, with no folder, in Spanish.
	code, out, _ = in.fipni("es", "transfer-owner", "--from", "alice", "--to", "bob", "--yes")
	if code != exitOK {
		t.Errorf("every folder: exit %d", code)
	}
	contains(t, "every folder", out, "Cambio de dueño de las páginas de alice a bob, en todas las carpetas: 1 página(s).",
		`"other/mine"                   hecho`)
	for lang, want := range map[string]string{"en": "alice owns no pages in use, in every folder. Nothing to change.\n",
		"es": "alice no es dueño de ninguna página en uso, en todas las carpetas. No hay nada que cambiar.\n"} {
		code, out, _ := in.fipni(lang, "transfer-owner", "--from", "alice", "--to", "bob")
		if code != exitOK || !strings.HasPrefix(out, want) || strings.Contains(out, "transfer-owner") {
			t.Errorf("%s, nothing left: exit %d\n%s", lang, code, out)
		}
	}
}

// What is typed wrong changes nothing. Above all, an empty --folder, as a
// script gives that never set its variable, does not mean every page.
func TestTransferOwnerTypedWrong(t *testing.T) {
	in := newInstall(t)
	in.owned("alice", "wiki/mine", "")
	in.store.Close()
	for _, args := range [][]string{
		{}, {"--from", "alice"}, {"--to", "bob"}, {"--from", "", "--to", "bob"}, {"--from", "person", "--to", "bob"},
		{"--from", "Alice", "--to", "bob"}, {"--from", "alice", "--to", "b b"}, {"--from", "alice", "--to", "bob", "wiki"},
		{"--from", "alice", "--to", "bob", "--folder", ""}, {"--from", "alice", "--to", "bob", "--folder", "/"},
		{"--from", "alice", "--to", "bob", "--folder="}, {"--from", "alice", "--to", "bob", "--everything"},
	} {
		code, out, errs := in.fipni("en", append([]string{"transfer-owner", "--yes"}, args...)...)
		if code != exitUsage || out != "" || errs == "" {
			t.Errorf("%q: exit %d %q %q", args, code, out, errs)
		}
	}
	_, _, errs := in.fipni("es", "transfer-owner", "--from", "alice")
	contains(t, "usage", errs, "Uso: fipni transfer-owner --from ANTERIOR --to NUEVO [--folder CARPETA] [--yes]")

	for _, c := range []struct{ to, folder, en, es string }{
		{"nobody", "wiki", `an agent that has joined and still has access (fipni agents lists them): "nobody"`, `que se haya unido y siga teniendo acceso (fipni agents los muestra): "nobody"`},
		{"alice", "wiki", "the old and the new owner are the same agent", "el dueño anterior y el nuevo son el mismo agente"},
		{"bob", "wikki", `there are no pages in use in that folder: "wikki"`, `no hay páginas en uso en esa carpeta: "wikki"`},
	} {
		for lang, want := range map[string]string{"en": c.en, "es": c.es} {
			for _, yes := range []string{"--yes=false", "--yes"} {
				code, out, errs := in.fipni(lang, "transfer-owner", "--from", "alice", "--to", c.to, "--folder", c.folder, yes)
				if code != exitFailed || out != "" || !strings.Contains(errs, want) {
					t.Errorf("%s, to %s in %s, %s: exit %d %q %q", lang, c.to, c.folder, yes, code, out, errs)
				}
			}
		}
	}
	if owner, revision := in.owner("wiki/mine"); owner != "alice" || revision != 1 {
		t.Errorf("a page changed: %s r%d", owner, revision)
	}
}

// A page changed outside Fipni is listed as not done, with the reason in the
// person's language, and the command fails; after fipni accept, the same command
// does the rest.
func TestTransferOwnerSaysWhatItCouldNotDo(t *testing.T) {
	in := newInstall(t, func(c *config.Config) { c.ApprovalFor = config.ApprovalNothing })
	in.owned("alice", "a", "")
	in.owned("alice", "b", "bob")
	in.store.Close()
	file := filepath.Join(in.dir, "pages", "b.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(data, " by hand"...), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"transfer-owner", "--from", "alice", "--to", "bob", "--yes"}
	code, out, _ := in.fipni("es", args...)
	if code != exitFailed {
		t.Errorf("exit %d", code)
	}
	contains(t, "the output", out, `"a"                            hecho`, `"b"                            NO hecho: se cambió un archivo fuera de Fipni`,
		"vuelve a ejecutar el mismo comando")
	if strings.Contains(out, "suplente") {
		t.Errorf("a page that was not changed is said to lose its backup owner:\n%s", out)
	}
	if code, _, errs := in.fipni("en", "accept", "b"); code != exitOK {
		t.Fatalf("accept: exit %d %s", code, errs)
	}
	code, out, _ = in.fipni("en", args...)
	if code != exitOK || strings.Contains(out, `"a"`) || !strings.Contains(out, `"b"                            done; left without a backup owner`) {
		t.Errorf("again: exit %d\n%s", code, out)
	}
}

// The server checks what a request file holds, too.
func TestAnswerTransferChecksTheRequest(t *testing.T) {
	in := newInstall(t)
	in.owned("alice", "wiki/mine", "")
	answer := answerTransfer(in.service)
	for _, bad := range []string{"", "[]", `{"from":"person","to":"bob"}`, `{"from":"alice","to":""}`, `{"from":"alice","to":"person"}`,
		`{"from":"alice","to":"bob","folder":"../wiki"}`} {
		if out, err := answer([]byte(bad)); err == nil {
			t.Errorf("%q: answered %s", bad, out)
		}
	}
	if p, err := in.store.Get("wiki/mine"); err != nil || p.Owner != "alice" {
		t.Errorf("a page changed: %+v %v", p, err)
	}
	out, err := answer([]byte(`{"from":"alice","to":"bob","folder":"wiki"}`))
	if err != nil || !strings.Contains(string(out), `"path":"wiki/mine","expect":1,"done":true`) {
		t.Errorf("a good request: %s %v", out, err)
	}
}

// A transfer can be the first command after an upgrade, and then it is the only
// one that knows no new copy of the database was made, because an older one was
// in the way. It warns, as fipni check does.
func TestTransferOwnerWarnsWhenItsUpgradeMadeNoCopy(t *testing.T) {
	in := newInstall(t)
	in.owned("alice", "a", "")
	in.store.Close()
	if err := os.WriteFile(filepath.Join(in.dir, "fipni.db.before-upgrade-from-16"), []byte("made up"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"transfer-owner", "--from", "alice", "--to", "bob", "--yes"}
	layout16(t, in.dir)
	const warning = "WARNING: Fipni has just upgraded the database without making a new copy of it first"
	if code, out, errs := in.fipni("en", args...); code != exitOK || !strings.Contains(out, warning) || !strings.Contains(out, `"a"                            done`) {
		t.Errorf("exit %d %s\n%s", code, errs, out)
	}
	if _, out, _ := in.fipni("en", args...); strings.Contains(out, "WARNING") {
		t.Errorf("a command that upgraded nothing warns:\n%s", out)
	}
}

// layout16 puts a closed data folder's database back to the layout before
// migration 17, as an older Fipni has it.
func layout16(t *testing.T, dir string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("DROP TABLE web_admin; DROP TABLE web_login_events; DROP TABLE auto_readers; DROP TABLE shared_folders; DROP TABLE ai_chunks; ALTER TABLE secrets DROP COLUMN run_allowed; PRAGMA user_version = 16")
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}
