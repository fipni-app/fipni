package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		lang       string
		wantCode   int
		wantStdout string // text that must appear; "" means stdout must be empty
		wantStderr string // same for stderr
	}{
		{"version", []string{"version"}, "en", exitOK, "Fipni version ", ""},
		{"version in Spanish", []string{"version"}, "es", exitOK, "Fipni versión ", ""},
		{"version flag", []string{"--version"}, "en", exitOK, "Fipni version ", ""},
		{"help", []string{"help"}, "en", exitOK, "Usage:", ""},
		{"help in Spanish", []string{"help"}, "es", exitOK, "Uso:", ""},
		{"no command", nil, "en", exitUsage, "", "Usage:"},
		{"unknown command", []string{"dance"}, "en", exitUsage, "", `Unknown command: "dance"`},
		{"extra argument", []string{"version", "now"}, "en", exitUsage, "", `Unexpected argument: "now"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string {
				if key == "FIPNI_LANG" {
					return tt.lang
				}
				return ""
			}
			var stdout, stderr bytes.Buffer
			if code := Run(context.Background(), tt.args, getenv, strings.NewReader(""), &stdout, &stderr); code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			check(t, "stdout", stdout.String(), tt.wantStdout)
			check(t, "stderr", stderr.String(), tt.wantStderr)
		})
	}
}

func check(t *testing.T, stream, got, want string) {
	t.Helper()
	if want == "" && got != "" {
		t.Errorf("%s should be empty, got %q", stream, got)
	}
	if !strings.Contains(got, want) {
		t.Errorf("%s = %q, want it to contain %q", stream, got, want)
	}
}

func TestVersionPrefersReleaseNumber(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })

	version = "v9.9.9"
	if got := Version(); got != "v9.9.9" {
		t.Errorf("Version() = %q, want v9.9.9", got)
	}
}

func TestRefusesToRunAsTheAdministrator(t *testing.T) {
	old := geteuid
	t.Cleanup(func() { geteuid = old })
	geteuid = func() int { return 0 }
	getenv := func(string) string { return "" }
	for _, command := range []string{"approvals", "approve", "serve", "undo", "stop", "resume", "invite", "backup", "restore", "join", "cert"} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), []string{command}, getenv, strings.NewReader(""), &stdout, &stderr); code != exitFailed ||
			!strings.Contains(stderr.String(), "Do not run fipni as the administrator") {
			t.Errorf("%s as root: exit %d, %q", command, code, stderr.String())
		}
	}
	for _, command := range []string{"version", "help"} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), []string{command}, getenv, strings.NewReader(""), &stdout, &stderr); code != exitOK {
			t.Errorf("%s as root: exit %d", command, code)
		}
	}
}

// "fipni COMMAND --help" shows the help, wherever --help is among the
// arguments; it printed "flag: help requested" (found by a test agent,
// 2026-12-02). After "--" it belongs to the program fipni run starts.
func TestHelpAfterAnyCommand(t *testing.T) {
	getenv := func(key string) string {
		if key == "FIPNI_DATA" {
			return t.TempDir()
		}
		return ""
	}
	for _, args := range [][]string{{"show", "--help"}, {"log", "--help"}, {"show", "3", "--help"}, {"undo", "--since", "2h", "-h", "bob"},
		{"rules", "show", "-help"}, {"links", "--data", "x", "--help"}, {"serve", "--help"}, {"run", "--help", "--", "x"}} {
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), args, getenv, strings.NewReader(""), &stdout, &stderr)
		if code != exitOK || !strings.HasPrefix(stdout.String(), "Usage: fipni <command>") || stderr.Len() != 0 {
			t.Errorf("%v: exit %d, %q, %q", args, code, stdout.String(), stderr.String())
		}
	}
	var stdout, stderr bytes.Buffer
	Run(context.Background(), []string{"run", "--secret", "X", "--", "echo", "--help"}, getenv, strings.NewReader(""), &stdout, &stderr)
	if strings.Contains(stdout.String(), "Usage: fipni") {
		t.Errorf("fipni run gave the help for its program's --help: %q", stdout.String())
	}
}
