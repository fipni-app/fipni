package cli

import (
	"strings"
	"testing"
)

// The person's round: list, read, save one's own, see agents get it, remove it.
func TestTemplatesCommand(t *testing.T) {
	in := newInstall(t)
	code, out, errs := in.fipni("en", "templates")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "list", out, "Nothing makes a page follow one", "decision     built in; tags: decision. A decision,",
		"how-to       built in; tags: how-to.", "mistake      built in; tags: mistake.", "project      built in; tags: project.",
		"To read one: fipni templates show NAME")

	if _, out, _ := in.fipni("en", "templates", "show", "decision"); !strings.Contains(out, `Template "decision" (built in); tags: decision`) ||
		!strings.Contains(out, "  | # Decision: <what was decided, in one line>") || strings.Contains(out, "description:") {
		t.Errorf("show:\n%s", out)
	}
	if _, out, _ := in.fipni("es", "templates", "show", "mistake"); !strings.Contains(out, "  | # Error: <lo que salió mal, en una línea>") {
		t.Errorf("show in Spanish:\n%s", out)
	}

	// One's own, from standard input; an agent's hidden characters do not
	// come from here, but the outline is shown safely anyway.
	text := "---\ndescription: \"Notes from a meeting.\"\ntags: [meeting]\n---\n# Meeting: <topic>\nodd \u202e text\n"
	code, out, errs = in.fipniInput(text, "en", "templates", "set", "meeting")
	if code != exitOK || !strings.Contains(out, `Saved your template "meeting" (version 1,`) {
		t.Fatalf("set: %d %q %q", code, out, errs)
	}
	if got, err := in.service.Template("alice", "meeting", "en"); err != nil || got.Text != "# Meeting: <topic>\nodd \u202e text\n" {
		t.Errorf("agents get: %+v, %v", got, err)
	}
	_, out, _ = in.fipni("en", "templates", "show", "--data", in.dir, "meeting")
	contains(t, "show own", out, `Template "meeting" (yours); tags: meeting`, "  Notes from a meeting.", `  | odd \u202e text`)
	_, out, _ = in.fipni("en", "templates")
	contains(t, "list own", out, "meeting      yours; tags: meeting. Notes from a meeting.")

	// Refused, saying why: a built-in name, a secret, a bad info block.
	for name, input := range map[string]string{
		"decision": "# Mine\n",
		"secretly": "# Outline\npass" + "word=" + strings.Repeat("Zq7", 4) + "\n",
		"broken":   "---\nowner: bob\n---\n# Outline\n",
	} {
		if code, _, errs := in.fipniInput(input, "en", "templates", "set", name); code == exitOK || errs == "" {
			t.Errorf("%s: accepted (%d)", name, code)
		}
	}

	if code, out, _ := in.fipni("en", "templates", "remove", "meeting"); code != exitOK || !strings.Contains(out, `Template "meeting" removed.`) {
		t.Errorf("remove: %d\n%s", code, out)
	}
	if code, _, errs := in.fipni("en", "templates", "remove", "decision"); code == exitOK || !strings.Contains(errs, "built in") {
		t.Errorf("remove built-in: %d %q", code, errs)
	}
	if code, _, _ := in.fipni("en", "templates", "show", "meeting"); code == exitOK {
		t.Error("a removed template is shown")
	}
	for _, bad := range [][]string{{"templates", "show"}, {"templates", "on", "decision"}, {"templates", "set"},
		{"templates", "show", "a", "b"}} {
		if code, _, errs := in.fipni("en", bad...); code != exitUsage || !strings.Contains(errs, "Usage: fipni templates") {
			t.Errorf("%v: %d %q", bad, code, errs)
		}
	}
}
