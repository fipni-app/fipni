package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

func (in install) configText(text string) {
	in.t.Helper()
	if err := os.WriteFile(filepath.Join(in.dir, "config.json"), []byte(text), 0o600); err != nil {
		in.t.Fatal(err)
	}
}

// The person's whole round, while the server runs: look, share, look, take
// back. The agent's next change follows each step.
func TestShareCommand(t *testing.T) {
	in := newInstall(t)
	in.owned("alice", "games/one/rules", "")
	edit := func(revision int) error {
		text := "bob's text"
		_, err := in.service.Update("bob", "games/one/rules", revision, store.Change{Content: &text})
		return err
	}
	run := func(lang, want string, args ...string) {
		t.Helper()
		code, out, errs := in.fipni(lang, append([]string{"share"}, args...)...)
		if code != exitOK || out != want || errs != "" {
			t.Errorf("fipni share %v: exit %d, %q\n%s\nwant\n%s", args, code, errs, out, want)
		}
	}
	run("en", "No folder is shared: an agent's change to another agent's page waits for you everywhere.\nTo share one: fipni share on FOLDER AGENT\n")
	if err := edit(1); err == nil {
		t.Fatal("bob's edit did not wait")
	}
	run("en", `The folder "games/one/" is now shared with bob, which can edit every page in it and its subfolders without waiting for you. Pages there now: 1.
Trashing, moving or bringing back another agent's page still waits for you, and the pages keep their owners.
To take it back: fipni share off games/one bob
`, "on", "games/one/", "bob")
	if err := edit(1); err != nil {
		t.Fatal(err)
	}
	run("en", "The folder \"games/one/\" was already shared with bob. Nothing changed.\n", "on", "games/one", "bob")
	if code, out, _ := in.fipni("en", "share", "on", "games/one", "alice"); code != exitOK || strings.Contains(out, "Note:") {
		t.Errorf("with alice too: %d %s", code, out)
	}
	if _, out, _ := in.fipni("en", "share", "on", "empty", "bob"); !strings.Contains(out, "Pages there now: 0.") ||
		!strings.Contains(out, "Note: no page is in that folder yet.") {
		t.Errorf("an empty folder:\n%s", out)
	}
	run("es", `Carpetas compartidas. Estos agentes editan cualquier página de ellas, y de sus subcarpetas, sin esperarte:
  "empty/"                       bob
  "games/one/"                   alice, bob
`)
	run("es", "La carpeta \"games/one/\" ya no está compartida con bob: su próximo cambio en la página de otro agente de esa carpeta te espera. "+
		"Lo que cambió antes se queda; fipni undo puede deshacerlo.\n", "off", "games/one", "bob")
	if err := edit(2); err == nil {
		t.Error("bob's edit did not wait after share off")
	}
}

// Taking a folder back says when the agent may still edit there.
func TestShareOffSaysWhatIsLeft(t *testing.T) {
	in := newInstall(t)
	for _, args := range [][]string{{"games", "bob"}, {"games/one", "bob"}, {"games/one/deep", "bob"}, {"games/one-old", "bob"}, {"games/one", "alice"}, {"games/one/hers", "alice"}} {
		if code, _, errs := in.fipni("en", "share", "on", args[0], args[1]); code != exitOK {
			t.Fatal(errs)
		}
	}
	_, out, _ := in.fipni("en", "share", "off", "games/one", "bob")
	contains(t, "share off", out, `Note: the folder "games/" is still shared with bob.`, `Note: the folder "games/one/deep/" is still shared with bob.`)
	if strings.Contains(out, "one-old") || strings.Contains(out, "hers") || strings.Contains(out, "alice") {
		t.Errorf("share off:\n%s", out)
	}
}

func TestShareRefusals(t *testing.T) {
	in := newInstall(t)
	for _, args := range [][]string{{"on"}, {"on", "games"}, {"off", "games"}, {"on", "games", "bob", "alice"}, {"games", "bob"}, {"--nope"}, {"list"}} {
		if code, out, errs := in.fipni("en", append([]string{"share"}, args...)...); code != exitUsage || out != "" || errs == "" {
			t.Errorf("%v: exit %d %q %q", args, code, out, errs)
		}
	}
	for _, c := range []struct{ args, want string }{
		{"on / bob", "the whole wiki cannot be shared"},
		{"on games nobody", `there is no agent called "nobody"`},
		{"off games bob", `that folder is not shared with that agent: "games/", bob`},
	} {
		if code, out, errs := in.fipni("en", append([]string{"share"}, strings.Fields(c.args)...)...); code != exitFailed || out != "" || !strings.Contains(errs, c.want) {
			t.Errorf("%s: exit %d %q %q", c.args, code, out, errs)
		}
	}
	if all, _ := in.store.SharedFolders(); len(all) != 0 {
		t.Errorf("shared: %+v", all)
	}
}

// When another setting decides, the command says so. Taking a folder back
// works even when config.json cannot be read.
func TestShareAndTheApprovalSetting(t *testing.T) {
	in := newInstall(t)
	for value, want := range map[string]string{config.ApprovalAllChanges: "changes in shared folders wait too", config.ApprovalNothing: "approvals are off"} {
		in.configText(`{"approval_for": "` + value + `"}`)
		for _, args := range [][]string{{"share", "on", "games", "bob"}, {"share"}} {
			if code, out, errs := in.fipni("en", args...); code != exitOK || !strings.Contains(out, want) {
				t.Errorf("%s %v: %d %q\n%s", value, args, code, errs, out)
			}
		}
	}
	in.configText(`{"aproval_for": "nothing"}`)
	if code, _, _ := in.fipni("en", "share", "on", "other", "bob"); code != exitFailed {
		t.Errorf("share on with a mistyped setting: exit %d", code)
	}
	if code, _, errs := in.fipni("en", "share", "off", "games", "bob"); code != exitOK {
		t.Errorf("share off with a mistyped setting: %d %s", code, errs)
	}
	if all, _ := in.store.SharedFolders(); len(all) != 0 {
		t.Errorf("shared: %+v", all)
	}
}

// Sharing gives no right: when an agent's key may not write pages, or it has no
// key, the command and the list say that it edits nothing, once for each agent.
// Nothing is said of an agent that can.
func TestShareSaysWhenAnAgentCannotEdit(t *testing.T) {
	in := newInstall(t)
	share := func(lang string, args ...string) string {
		t.Helper()
		code, out, errs := in.fipni(lang, append([]string{"share"}, args...)...)
		if code != exitOK || errs != "" {
			t.Fatalf("fipni share %v: exit %d %q", args, code, errs)
		}
		return out
	}
	rejoin := func(rights ...string) {
		t.Helper()
		code, _, err := core.Invite(in.store.Access, store.Person, "bob", time.Hour, true, rights)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := in.service.Join(code); err != nil {
			t.Fatal(err)
		}
	}
	const (
		noRight = "Note: the key of bob does not have the pages-write right, so it can edit no page, in a shared folder or anywhere else.\n"
		noKey   = "Note: bob has no key now, so it can edit nothing. Sharing counts again once it joins with the pages-write right.\n"
		header  = "Shared folders. These agents edit any page in them, and in their subfolders, without waiting for you:\n"
		lines   = "  \"games/\"                       alice, bob\n  \"garden/\"                      bob\n  \"hall/\"                        alice\n"
	)
	share("en", "on", "games", "alice")
	share("en", "on", "hall", "alice") // so that neither agent's folders are all side by side in the list
	rejoin(core.RightPagesRead)
	for _, args := range [][]string{{"on", "games", "bob"}, {"on", "games", "bob"}, {"on", "garden", "bob"}} {
		if out := share("en", args...); !strings.HasSuffix(out, noRight) {
			t.Errorf("share %v:\n%s", args, out)
		}
	}
	if out := share("en"); out != header+lines+noRight {
		t.Errorf("the list, without the right:\n%s", out)
	}
	contains(t, "es", share("es"), "Nota: la clave de bob no tiene el permiso pages-write")

	rejoin(core.RightPagesRead, core.RightPagesWrite)
	if out := share("en"); out != header+lines {
		t.Errorf("the list, with the right:\n%s", out)
	}

	if err := in.store.RevokeAllKeys(); err != nil { // as a restore does
		t.Fatal(err)
	}
	if out := share("en"); out != header+lines+strings.Replace(noKey, "bob", "alice", 1)+noKey {
		t.Errorf("the list, without keys:\n%s", out)
	}
	if out := share("en", "on", "games", "bob"); !strings.HasSuffix(out, noKey) {
		t.Errorf("share on, without a key:\n%s", out)
	}
	contains(t, "es", share("es"), "Nota: bob no tiene clave ahora")
}
