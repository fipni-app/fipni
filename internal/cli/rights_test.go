package cli

import (
	"strings"
	"testing"
)

func TestInviteWithRights(t *testing.T) {
	in := newInstall(t)
	code, out, errs := in.fipni("en", "invite", "--rights", "pages-read", "reader")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "invite", out, "Its key may: pages-read")

	code, out, _ = in.fipni("en", "invite", "bot")
	if code != exitOK {
		t.Fatalf("default invite: exit %d", code)
	}
	contains(t, "default invite", out, "Its key may: pages-read,pages-write,secret-names,secret-create,secret-read")

	_, out, _ = in.fipni("en", "agents")
	contains(t, "agents", out, "the open invite's key may: pages-read (invited by person)")

	_, out, _ = in.fipni("es", "agents")
	contains(t, "agentes", out, "la clave de la invitación abierta podrá: pages-read (invitado por person)")

	for _, bad := range []string{"everything", "pages-write", ""} {
		code, _, errs := in.fipni("en", "invite", "--rights", bad, "x")
		if code != exitFailed || !strings.Contains(errs, "right") && !strings.Contains(errs, "needs") {
			t.Errorf("--rights %q: exit %d, %q", bad, code, errs)
		}
	}
	_, out, _ = in.fipni("en", "agents")
	if strings.Contains(out, "\n  x ") {
		t.Errorf("a refused invite was saved:\n%s", out)
	}
}

// "fipni agents" gives what each key may do. A new invite with other rights is
// shown apart until it is used, and not at all once it has run out.
func TestAgentsShowsTheKeysRightsAndAnOpenInviteApart(t *testing.T) {
	in := newInstall(t)
	all := "pages-read,pages-write,secret-names,secret-create,secret-read"
	if code, _, errs := in.fipni("en", "invite", "--replace", "--rights", "pages-read", "alice"); code != exitOK {
		t.Fatalf("invite: exit %d: %s", code, errs)
	}
	_, out, _ := in.fipni("en", "agents")
	alice := agentLines(out, "alice")
	contains(t, "alice's key", alice, "may: "+all+" (invited by person)")
	contains(t, "alice's open invite", alice, "the open invite's key may: pages-read (invited by person)")
	_, out, _ = in.fipni("es", "agents")
	alice = agentLines(out, "alice")
	contains(t, "la clave de alice", alice, "puede: "+all+" (invitado por person)")
	contains(t, "la invitación de alice", alice, "la clave de la invitación abierta podrá: pages-read (invitado por person)")
}

// agentLines is the part of "fipni agents" about one agent: its line and the
// indented lines under it.
func agentLines(out, name string) string {
	var lines []string
	in := false
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "  "+name+" "):
			in = true
		case strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   "):
			in = false
		}
		if in {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}
