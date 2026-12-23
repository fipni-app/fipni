package service

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// isErr says whether an error is the message called key.
func isErr(err error, key string) bool {
	return strings.HasPrefix(fmt.Sprintf("%#v", err), `&i18n.Error{key:"`+key+`"`)
}

// The service file names the places and the user that the code uses, and keeps
// what shuts Fipni in.
func TestOwnServiceFile(t *testing.T) {
	lines := strings.Split(ownText, "\n")
	for _, want := range []string{"User=" + Name, "Group=" + Name, "ExecStart=" + ownProgram + " serve", "ReadWritePaths=" + ownHome,
		"Restart=on-failure", "WantedBy=multi-user.target", "UMask=0077",
		"NoNewPrivileges=yes", "ProtectSystem=strict", "ProtectHome=yes", "PrivateTmp=yes", "PrivateDevices=yes",
		"ProtectKernelTunables=yes", "ProtectKernelModules=yes", "ProtectControlGroups=yes", "RestrictSUIDSGID=yes", "LockPersonality=yes"} {
		if !slices.Contains(lines, want) {
			t.Errorf("no line %q", want)
		}
	}
	if es := ownUnit("es"); !strings.Contains(es, "\nEnvironment=FIPNI_LANG=es\n") || strings.Contains(es, "FIPNI_LANG=en") {
		t.Errorf("in Spanish:\n%s", es)
	}
}

// A folder's name can hold what has a meaning in a service file. Tried with
// systemd itself on 2026-12-22: this way of writing it gives the name back whole.
func TestJustMeServiceFile(t *testing.T) {
	const program, data = `/home/a b/.local/bin/fipni`, `/mnt/da ta%h$X"q\z ñ`
	text := justMeUnit(program, data, "es")
	for _, want := range []string{
		"\n" + `ExecStart="/home/a b/.local/bin/fipni" serve` + "\n",
		"\n" + `Environment="FIPNI_DATA=/mnt/da ta%%h$X\"q\\z ñ"` + "\n",
		"\nEnvironment=FIPNI_LANG=es\n", "\nUMask=0077\n", "\nNoNewPrivileges=yes\n", "\nRestart=on-failure\n", "\nWantedBy=default.target\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "@") {
		t.Errorf("a blank was left:\n%s", text)
	}
	if strings.Contains(text, "\nUser=") {
		t.Error("a person's own service cannot choose a user")
	}
	for _, name := range []string{data, `/a`, `/%%`, `/\\"`, `/ends with "`, `/%h`} {
		if got := dataIn(justMeUnit(program, name, "en")); got != name {
			t.Errorf("the folder %q is read back as %q", name, got)
		}
	}
	if got := dataIn(ownText); got != "" {
		t.Errorf("the own user's file names no folder, got %q", got)
	}
}

// Only what changes how Fipni runs counts as a change of the person's.
func TestDiffers(t *testing.T) {
	mine := justMeUnit("/p", "/d", "en")
	for _, c := range []struct {
		what string
		a, b string
		want bool
	}{
		{"the same", ownText, ownText, false},
		{"another language", ownUnit("es"), ownText, false},
		{"another data folder", justMeUnit("/p", "/other", "en"), mine, false},
		{"comments and empty lines", "# mine\n\n; too\n" + ownText + "\n\n", ownText, false},
		{"spaces at the ends", strings.ReplaceAll(ownText, "\n", "  \n"), ownText, false},
		{"another program", justMeUnit("/q", "/d", "en"), mine, true},
		{"a backup folder", strings.Replace(ownText, "ReadWritePaths=/var/lib/fipni", "ReadWritePaths=/var/lib/fipni -/media/usb", 1), ownText, true},
		{"a line more", ownText + "MemoryMax=1G\n", ownText, true},
		{"a line less", strings.Replace(ownText, "ProtectHome=yes\n", "", 1), ownText, true},
		{"a variable of the person's", strings.Replace(ownText, "[Install]", "Environment=TZ=UTC\n[Install]", 1), ownText, true},
		{"a variable next to the language", strings.Replace(ownText, "FIPNI_LANG=en", "FIPNI_LANG=en TZ=UTC", 1), ownText, true},
		{"empty", "", ownText, true},
	} {
		if got := differs(c.a, c.b); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}
