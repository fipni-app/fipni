package cli

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/tlscert"
)

// The texts that are pasted, word for word. Each one was tried with the real program, in
// this form (docs/connect.md): after a change here, try it again before changing the test.
func TestPasteTexts(t *testing.T) {
	plain := connection{address: "http://127.0.0.1:8765", key: "/home/me/a.key"}
	encrypted := connection{address: "https://pc:8766", key: "/home/me/a.key", cert: "/home/me/fipni-cert.pem"}
	const (
		claude   = `claude mcp add-json --scope user fipni '{"type":"http","url":"ADDRESS/mcp","headersHelper":"printf '\''{\"Authorization\":\"Bearer %s\"}'\'' \"$(cat /home/me/a.key)\""}'`
		codex    = `codex mcp add fipni --url ADDRESS/mcp --bearer-token-env-var FIPNI_KEY`
		grok     = `grok mcp add --transport http --scope user fipni ADDRESS/mcp --header 'Authorization: Bearer ${FIPNI_KEY}'`
		opencode = `{"mcp":{"servers":{"fipni":{"type":"remote","url":"ADDRESS/mcp","oauth":false,"headers":{"Authorization":"Bearer {env:FIPNI_KEY}"}}}}}`
		key      = `FIPNI_KEY="$(cat /home/me/a.key)" `
	)
	for _, c := range []struct{ program, once, start, startEncrypted string }{
		{"claude", claude, "claude", "NODE_EXTRA_CA_CERTS=/home/me/fipni-cert.pem claude"},
		{"codex", codex, key + "codex", key + "CODEX_CA_CERTIFICATE=/home/me/fipni-cert.pem codex"},
		{"grok", grok, key + "grok", key + "GROK_EXTRA_CA_BUNDLE=/home/me/fipni-cert.pem grok"},
		{"opencode", opencode, key + "opencode", key + "NODE_EXTRA_CA_CERTS=/home/me/fipni-cert.pem opencode"},
	} {
		for at, start := range map[connection]string{plain: c.start, encrypted: c.startEncrypted} {
			p := pasteFor(c.program, at, shell{})
			once := p.once
			if c.program == "opencode" { // shown over many lines, for people
				var v any
				if err := json.Unmarshal([]byte(once), &v); err != nil || !strings.Contains(once, "\n") {
					t.Fatalf("not JSON over many lines: %v\n%s", err, once)
				}
				once = strings.NewReplacer("\n", "", "  ", "", `": `, `":`).Replace(once)
			}
			if want := strings.ReplaceAll(c.once, "ADDRESS", at.address); once != want {
				t.Errorf("%s:\n%s\nwant\n%s", c.program, once, want)
			}
			if p.start != start {
				t.Errorf("%s starts with\n%s\nwant\n%s", c.program, p.start, start)
			}
		}
	}

	// Windows' shell writes a variable another way. Claude Code gets one there too.
	windows := connection{address: "https://pc:8766", key: `C:\Users\it's\a.key`, cert: `C:\c.pem`}
	for program, want := range map[string][2]string{
		"claude": {`claude mcp add --transport http --scope user fipni 'https://pc:8766/mcp' --header 'Authorization: Bearer ${FIPNI_KEY}'`,
			`& { $before = $env:FIPNI_KEY, $env:NODE_EXTRA_CA_CERTS; try { $env:FIPNI_KEY = Get-Content -LiteralPath 'C:\Users\it''s\a.key'; $env:NODE_EXTRA_CA_CERTS = 'C:\c.pem'; claude } finally { $env:FIPNI_KEY, $env:NODE_EXTRA_CA_CERTS = $before } }`},
		"codex": {`codex mcp add fipni --url 'https://pc:8766/mcp' --bearer-token-env-var FIPNI_KEY`,
			`& { $before = $env:FIPNI_KEY, $env:CODEX_CA_CERTIFICATE; try { $env:FIPNI_KEY = Get-Content -LiteralPath 'C:\Users\it''s\a.key'; $env:CODEX_CA_CERTIFICATE = 'C:\c.pem'; codex } finally { $env:FIPNI_KEY, $env:CODEX_CA_CERTIFICATE = $before } }`},
	} {
		if p := pasteFor(program, windows, shell{windows: true}); p.once != want[0] || p.start != want[1] || p.reads {
			t.Errorf("%s on Windows:\n%s\n%s", program, p.once, p.start)
		}
	}
	windows.cert = ""
	if got, want := pasteFor("grok", windows, shell{windows: true}).start,
		`& { $before = $env:FIPNI_KEY; try { $env:FIPNI_KEY = Get-Content -LiteralPath 'C:\Users\it''s\a.key'; grok } finally { $env:FIPNI_KEY = $before } }`; got != want {
		t.Errorf("Grok Build on Windows, without a certificate:\n%s", got)
	}
	for _, program := range programs {
		if programNames[program] == "" || caVariable[program] == "" {
			t.Errorf("%s has no name or no variable for the certificate", program)
		}
	}
}

// A real shell takes the texts apart as they are meant, whatever is in a folder's name: the
// stand-in programs write down their words and the variables that they were started with.
func TestPasteTextsInARealShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the texts for sh; Windows has its own")
	}
	dir := t.TempDir()
	for _, program := range programs {
		script := "#!/bin/sh\nfor w in \"$@\"; do printf '[%s]' \"$w\"; done\nprintf '%s|%s' \"$FIPNI_KEY\" \"$" + caVariable[program] + "\"\n"
		if err := os.WriteFile(filepath.Join(dir, program), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	folder := filepath.Join(dir, `it's a "$(touch bad)" `+"`touch bad`; touch bad & é")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	at := connection{address: "https://pc:8766", key: filepath.Join(folder, "a.key"), cert: filepath.Join(folder, "c.pem")}
	if err := os.WriteFile(at.key, []byte("the-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(command string) string {
		t.Helper()
		sh := exec.Command("sh", "-c", command)
		sh.Dir, sh.Env = dir, []string{"PATH=" + dir + ":" + os.Getenv("PATH")}
		out, err := sh.CombinedOutput()
		if err != nil {
			t.Fatalf("%s\n%v: %s", command, err, out)
		}
		return string(out)
	}
	for _, program := range programs {
		p := pasteFor(program, at, shell{})
		key := "the-key"
		if program == "claude" {
			key = "" // it reads the file itself
		}
		if got, want := run(p.start), key+"|"+at.cert; got != want {
			t.Errorf("%s was started with %q, want %q", program, got, want)
		}
		if p.file != "" {
			continue // no command
		}
		words := regexp.MustCompile(`(?s)\[(.*?)\](?:\[|\||$)`)
		got := run(p.once)
		if program == "claude" {
			_, settings, _ := strings.Cut(got, "[fipni][")
			settings = strings.TrimSuffix(settings, "]|")
			var s struct{ Type, URL, HeadersHelper string }
			if err := json.Unmarshal([]byte(settings), &s); err != nil || s.Type != "http" || s.URL != "https://pc:8766/mcp" {
				t.Fatalf("Claude Code gets %q: %v", settings, err)
			}
			// What the helper prints is what Claude Code sends.
			if header := run(s.HeadersHelper); header != `{"Authorization":"Bearer the-key"}` {
				t.Errorf("the helper prints %q", header)
			}
		} else if !strings.Contains(got, "[https://pc:8766/mcp]") || !words.MatchString(got) || program == "grok" && !strings.Contains(got, "[Authorization: Bearer ${FIPNI_KEY}]") {
			t.Errorf("%s gets %q", program, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "bad")); err == nil {
		t.Error("a part of the folder's name was run as a command")
	}
}

// The same in a real PowerShell, on Windows: the program gets the key and the certificate, and
// the window has neither afterwards, but what was there before.
func TestStartInARealPowerShell(t *testing.T) {
	if runtime.GOOS != "windows" || wine() {
		t.Skip("this needs Windows")
	}
	folder := filepath.Join(t.TempDir(), "it's a [folder]")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(folder, "a.key")
	if err := os.WriteFile(key, []byte("the-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	say := `cmd /c "echo in:%FIPNI_KEY%:%NODE_EXTRA_CA_CERTS%"`
	start := shell{windows: true}.start(say, variable{name: "FIPNI_KEY", file: key}, variable{name: "NODE_EXTRA_CA_CERTS", text: "ours"})
	command := `$env:NODE_EXTRA_CA_CERTS = 'theirs'; ` + start + `; "after:$(Test-Path Env:FIPNI_KEY):$env:NODE_EXTRA_CA_CERTS"`
	ps := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", command)
	ps.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "FIPNI_KEY=") })
	out, err := ps.CombinedOutput()
	if got := strings.Fields(string(out)); err != nil || !slices.Equal(got, []string{"in:the-key:ours", "after:False:theirs"}) {
		t.Errorf("%v: %q", err, out)
	}
}

// What is printed, in both languages: the file with the key and never the key, the text for
// the one program that was asked for, and without one what any program needs.
func TestConnectPrintsWhatToPaste(t *testing.T) {
	fipni, dir := newStandIn(t, true), t.TempDir()
	save, cert := filepath.Join(dir, "k.key"), filepath.Join(dir, "fipni-cert.pem")
	f, err := newPrivate(save) // as Fipni makes it, or there is a warning on Windows
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(fipni.key + "\n"); errors.Join(err, f.Close()) != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "es"} {
		for _, program := range append([]string{""}, programs...) {
			args := []string{"--url", fipni.url, "--save", save, "--fingerprint", tlscert.Fingerprint(fipni.cert)}
			if program != "" {
				args = append(args, "--for", program)
			}
			code, out, errs := runConnect(lang, strings.NewReader(""), args...)
			if code != exitOK || errs != "" || strings.Contains(out, fipni.key) || strings.Contains(out, "%!") {
				t.Fatalf("%s %s: exit %d: %s%s", lang, program, code, out, errs)
			}
			if program == "" {
				for _, want := range []string{fipni.url + "/mcp\n", "Authorization: Bearer ", "FIPNI_URL=" + fipni.url + " FIPNI_KEY_FILE=", "--cacert ", save, cert, strings.Join(programs, ", ")} {
					if !strings.Contains(out, want) {
						t.Errorf("%s: %q is not in:\n%s", lang, want, out)
					}
				}
				continue
			}
			p := pasteFor(program, connection{fipni.url, save, cert}, thisShell)
			for _, want := range []string{"\n    " + strings.ReplaceAll(p.once, "\n", "\n    ") + "\n", "\n    " + p.start + "\n", programNames[program], p.file} {
				if !strings.Contains(out, want) {
					t.Errorf("%s %s: %q is not in:\n%s", lang, program, want, out)
				}
			}
			for _, other := range programs {
				if other != program && strings.Contains(out, programNames[other]) {
					t.Errorf("%s %s: it speaks of %s too", lang, program, other)
				}
			}
		}
	}
	// Claude Code on this computer needs nothing at its start.
	plain := newStandIn(t, false)
	if err := os.WriteFile(save, []byte(plain.key), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, errs := runConnect("en", strings.NewReader(""), "--url", plain.url, "--save", save, "--for", "claude")
	if always := strings.Contains(out, "Start Claude Code as you always do."); always == thisShell.windows || strings.Contains(out, "fipni-cert") {
		t.Errorf("%s%s", out, errs)
	}
}

// Under an invite stands the command that uses it, with the address and the fingerprint
// that this Fipni really has, and without the code: others can see what is typed.
func TestInvitePrintsTheCommand(t *testing.T) {
	saved := localAddresses
	localAddresses = func() ([]localAddress, error) {
		return []localAddress{{net.ParseIP("192.168.7.9"), "eth0"}, {net.ParseIP("100.64.0.1"), "ts0"}}, nil
	}
	t.Cleanup(func() { localAddresses = saved })
	command := regexp.MustCompile(`(?m)^    (.*connect .*)$`)
	for name, c := range map[string]struct {
		settings string
		covers   []string // what the certificate is for; none: there is no certificate
		there    string   // the address for another computer
	}{
		"this computer only":             {`{"listen":"127.0.0.1:9001"}`, nil, ""},
		"by name":                        {`{"network_listen":"100.64.0.1:8766","network_names":["my-pc"]}`, []string{"100.64.0.1", "my-pc"}, "my-pc:8766"},
		"by address":                     {`{"network_listen":"100.64.0.1:8766"}`, []string{"100.64.0.1"}, "100.64.0.1:8766"},
		"a name that is not covered yet": {`{"network_listen":"100.64.0.1:8766","network_names":["new"]}`, []string{"100.64.0.1"}, "100.64.0.1:8766"},
		"any IP":                         {`{"network_listen":"0.0.0.0:8766"}`, []string{"100.64.0.1", "127.0.0.1"}, "100.64.0.1:8766"},
		"any IP, by name":                {`{"network_listen":"0.0.0.0:8766","network_names":["my-pc"]}`, []string{"my-pc"}, "my-pc:8766"},
		"localhost and others":           {`{"network_listen":"0.0.0.0:8766","network_names":["localhost","127.0.0.1","my-pc","other"]}`, []string{"localhost", "127.0.0.1", "my-pc", "other", "100.64.0.1"}, "my-pc:8766"},
		"only localhost, a container":    {`{"network_listen":"0.0.0.0:8766","network_names":["localhost"]}`, []string{"localhost", "100.64.0.1"}, "localhost:8766"},
		"IPv6":                           {`{"network_listen":"[fd00::5]:8766"}`, []string{"fd00::5"}, "[fd00::5]:8766"},
		"IPv6 on this computer":          {`{"listen":"[::1]:8765"}`, nil, ""},
		"no certificate yet":             {`{"network_listen":"100.64.0.1:8766"}`, nil, "none"},
		"nothing of it is covered (old)": {`{"network_listen":"100.64.0.1:8766"}`, []string{"192.168.1.1"}, "none"},
		"settings that cannot be read":   {`{"network_listen":`, nil, "unread"},
	} {
		in := newInstall(t)
		dir := in.dir
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(c.settings), 0o600); err != nil {
			t.Fatal(err)
		}
		var print string
		if c.covers != nil {
			certificate, err := tlscert.Load(certificateDir(dir), c.covers, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			print = certificate.Fingerprint()
		}
		code, out, errs := in.fipni("en", "invite", "--data", dir, "bot")
		unread := c.there == "unread"
		if code != exitOK || !strings.Contains(out, "fipni_invite_") || unread != strings.Contains(errs, "config.json") ||
			unread == (strings.Contains(out, "Treat the code like a password") && strings.Contains(out, "claude, codex, grok, opencode")) {
			t.Fatalf("%s: exit %d: %s%s", name, code, out, errs)
		}
		var got []string
		for _, m := range command.FindAllStringSubmatch(out, -1) {
			got = append(got, m[1])
			if strings.Contains(m[1], "fipni_invite_") {
				t.Errorf("%s: the code is in the command: %s", name, m[1])
			}
		}
		listen := config.Default().Listen
		if name == "this computer only" {
			listen = "127.0.0.1:9001"
		}
		here, there := "http://"+listen, "https://"+c.there
		if name == "IPv6 on this computer" {
			here = "'http://[::1]:8765'" // zsh takes [ and ] for a pattern, and runs nothing
		}
		if name == "IPv6" {
			there = "'" + there + "'"
		}
		want := []string{thisProgram() + " connect --url " + here + " --save ~/bot.key"}
		switch c.there {
		case "", "none":
		case "unread":
			want = nil
		default:
			want = append(want, "fipni connect --url "+there+" --fingerprint "+print+" --save ~/bot.key")
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n%q\nwant\n%q", name, got, want)
		}
		if notYet := strings.Contains(out, "no certificate yet that covers"); notYet != (c.there == "none") {
			t.Errorf("%s: says that there is no certificate: %v", name, notYet)
		}
		if _, err := os.Stat(certificateDir(dir)); c.covers == nil && err == nil {
			t.Errorf("%s: an invite made a certificate", name)
		}
	}
}

// Both guides follow what is printed: they name each program as --for takes it, and the
// variable for the certificate, and the text for OpenCode is the same, sign for sign.
func TestTheGuidesShowWhatConnectPrints(t *testing.T) {
	for _, file := range []string{"connect.md", "es/connect.md"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "docs", filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		guide := strings.ReplaceAll(string(data), "\r\n", "\n")
		for _, program := range programs {
			for _, want := range []string{"\n## " + programNames[program] + "\n", "`fipni connect ... --for " + program + "`", caVariable[program]} {
				if !strings.Contains(guide, want) {
					t.Errorf("%s does not have %q", file, want)
				}
			}
		}
		if text := pasteFor("opencode", connection{address: "http://127.0.0.1:8765"}, shell{}).once; !strings.Contains(guide, "```json\n"+text+"\n```") {
			t.Errorf("%s has another text for OpenCode than\n%s", file, text)
		}
	}
}
