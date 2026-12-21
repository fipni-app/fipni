package cli

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/backup"
	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/store"
)

var inviteCode = regexp.MustCompile(`(?m)^    (\S+)$`)

// joinWith uses the invite code that "fipni invite" printed, with a running
// service, and returns the rights the new key holds.
func joinWith(t *testing.T, s *store.Store, service *core.Service, out string) string {
	t.Helper()
	m := inviteCode.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no invite code in:\n%s", out)
	}
	agent, _, err := service.Join(m[1])
	if err != nil {
		t.Fatal(err)
	}
	rights, err := s.AgentRights(agent)
	if err != nil {
		t.Fatal(err)
	}
	return rights
}

// After a restore every key is cancelled, and the guide says to invite each
// agent again. An invite without --rights, for a name Fipni knows, keeps the
// rights that agent had: rights grow only when a person types them.
func TestInviteWithoutRightsKeepsTheRightsAnAgentHad(t *testing.T) {
	in := newInstall(t)
	code, _, err := core.Invite(in.store.Access, store.Person, "reader", time.Hour, false, []string{core.RightPagesRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := in.service.Join(code); err != nil {
		t.Fatal(err)
	}
	made, err := backup.Create(in.store, backup.Options{DataDir: in.dir, Dir: filepath.Join(t.TempDir(), "backups"),
		Kind: backup.Manual, Keep: 1, Version: "test", Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "restored")
	if code, _, errs := in.fipni("en", "restore", "--data", restored, made.File); code != exitOK {
		t.Fatalf("restore: exit %d: %s", code, errs)
	}
	r, err := store.Open(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	rs := core.New(r, config.Default())

	// As the guide says: fipni invite NAME.
	code2, out, errs := in.fipni("en", "invite", "--data", restored, "reader")
	if code2 != exitOK {
		t.Fatalf("invite after the restore: exit %d: %s", code2, errs)
	}
	contains(t, "invite after the restore", out, "Its key may: pages-read: the same rights as before for reader")
	if got := joinWith(t, r, rs, out); got != core.RightPagesRead {
		t.Errorf("after a restore, fipni invite reader gave a key that may: %s; want pages-read", got)
	}

	// --replace without --rights: the same.
	_, out, _ = in.fipni("es", "invite", "--data", restored, "--replace", "reader")
	contains(t, "--replace, en español", out, "Su clave podrá: pages-read: los mismos permisos que antes para reader")
	if got := joinWith(t, r, rs, out); got != core.RightPagesRead {
		t.Errorf("fipni invite --replace reader gave a key that may: %s; want pages-read", got)
	}

	// Rights grow only when they are typed.
	_, out, _ = in.fipni("en", "invite", "--data", restored, "--replace", "--rights", "all", "reader")
	contains(t, "--rights all", out, "Its key may: "+strings.Join(core.AllRights, ","))
	if strings.Contains(out, "same rights as before") {
		t.Errorf("--rights all is said to keep the rights:\n%s", out)
	}
	if got := joinWith(t, r, rs, out); got != strings.Join(core.AllRights, ",") {
		t.Errorf("--rights all gave a key that may: %s", got)
	}

	// A new name still gets every right.
	_, out, _ = in.fipni("en", "invite", "--data", restored, "newcomer")
	if got := joinWith(t, r, rs, out); got != strings.Join(core.AllRights, ",") {
		t.Errorf("a new name got a key that may: %s; want every right", got)
	}
}

// A name invited with fewer rights that has not joined yet keeps them when it
// is invited again without --rights; and so does an agent whose open invite
// lowers its rights.
func TestInviteWithoutRightsKeepsTheLatestChoice(t *testing.T) {
	in := newInstall(t)
	in.fipni("en", "invite", "--rights", "pages-read", "later")
	_, out, _ := in.fipni("en", "invite", "later")
	if got := joinWith(t, in.store, in.service, out); got != core.RightPagesRead {
		t.Errorf("a name invited again before it joined: its key may %s; want pages-read", got)
	}
	in.fipni("en", "invite", "--replace", "--rights", "pages-read", "alice")
	_, out, _ = in.fipni("en", "invite", "--replace", "alice")
	if got := joinWith(t, in.store, in.service, out); got != core.RightPagesRead {
		t.Errorf("alice, invited again while a lower invite was open: her key may %s; want pages-read", got)
	}
}
