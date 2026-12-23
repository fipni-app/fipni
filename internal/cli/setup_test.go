package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/core"
	"github.com/fipni-app/fipni/internal/i18n"
	"github.com/fipni-app/fipni/internal/service"
)

// setup runs "fipni setup ARGS" on the data folder dir, in a language.
func setup(t *testing.T, lang, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	getenv := func(key string) string {
		switch key {
		case "FIPNI_LANG":
			return lang
		case "FIPNI_DATA":
			return dir
		}
		return ""
	}
	var out, errs bytes.Buffer
	code = Run(context.Background(), append([]string{"setup"}, args...), getenv, strings.NewReader(""), &out, &errs)
	return code, out.String(), errs.String()
}

// fakeAddresses makes this computer seem to have the given addresses, on
// connections called net0, net1 and so on.
func fakeAddresses(t *testing.T, cidrs ...string) {
	t.Helper()
	var addresses []localAddress
	for i, c := range cidrs {
		ip, _, err := net.ParseCIDR(c)
		if err != nil {
			t.Fatal(err)
		}
		addresses = append(addresses, localAddress{ip, fmt.Sprintf("net%d", i)})
	}
	saved := localAddresses
	localAddresses = func() ([]localAddress, error) { return slices.Clone(addresses), nil }
	t.Cleanup(func() { localAddresses = saved })
}

// The questions for a data folder that does not exist yet: the defaults, in
// both languages, and nothing is created, because the wizard runs before the
// first start.
func TestSetupQuestionsBeforeTheFirstStart(t *testing.T) {
	fakeAddresses(t, "192.168.1.5/24")
	dir := filepath.Join(t.TempDir(), "data")
	code, out, errs := setup(t, "en", dir, "questions")
	if code != exitOK || errs != "" {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "questions", out, "It has no config.json yet", "ask the person these one at a time",
		"1. Language (now: en)", "FIPNI_LANG=es fipni setup questions",
		"2. How often to make a backup (now: 24h)", "--backup-every 24h",
		"3. How many backups to keep (now: 14)",
		"4. Where to keep backups (now: "+dir+"-backups)", "--backup-dir default",
		"5. Other computers (now: off)", "The private addresses it has now:\n     192.168.1.5:8766  (net0)\n   - Any IP, 0.0.0.0:8766: every IPv4 address",
		"6. Names other computers use for this one (now: none)",
		"7. Folder depth warning (now: 10)", "8. When a source counts as old (now: 180 days)",
		"9. When a to-do counts as stale (now: 30 days)", "--todo-stale-days 30",
		"approval_for is others_pages (", "agents_may_stop is true (", "brake_window and brake_changes, is at most 60 changes in 10m (refused requests are counted apart, with the same numbers)",
		"Not asked either: the AI helper (ai_url and ai_model), now off.",
		"the text of every page in use and the words of every search are sent to the model server at ai_url",
		"a free online service may keep what it is sent, train on it, and change its terms",
		"Only the person turns it on, on the web page's Settings page, or by editing config.json and restarting Fipni (docs/ai.md).")
	if strings.Contains(out, "Careful:") {
		t.Errorf("warned that text leaves this computer with the helper off:\n%s", out)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("asking the questions made the data folder: %v", err)
	}

	code, out, _ = setup(t, "es", dir, "questions")
	if code != exitOK {
		t.Fatalf("es: exit %d", code)
	}
	contains(t, "questions es", out, "Aún no tiene config.json", "1. Idioma (ahora: es)", "FIPNI_LANG=en fipni setup questions",
		"2. Cada cuánto hacer una copia de seguridad (ahora: 24h)", "(ahora: ninguno)",
		"9. Cuándo una tarea se considera parada (ahora: 30 días)", "No se pregunta, a propósito",
		"agents_may_stop es true (si los agentes pueden activar el interruptor de emergencia)",
		"Tampoco se pregunta: el ayudante de IA (ai_url y ai_model), ahora off.",
		"un servicio gratuito en internet puede guardar lo que recibe, usarlo para entrenar y cambiar sus condiciones")
}

// With a config.json, each question shows the value it has now, and asking
// changes nothing in the folder.
func TestSetupQuestionsShowTheSettingsNow(t *testing.T) {
	fakeAddresses(t)
	dir := t.TempDir()
	// A full path on any system: /mnt/... is not one on Windows.
	backups := filepath.Join(t.TempDir(), "fipni-backups")
	quoted, _ := json.Marshal(backups)
	settings := []byte(`{"backup_every":"6h","backup_keep":3,"backup_dir":` + string(quoted) + `,
		"network_listen":"10.0.0.5:8766","network_names":["fipni.example"],"depth_warning":7,"source_max_age_days":30,"todo_stale_days":12,
		"approval_for":"all_changes","agents_may_stop":false,"brake_window":"off",
		"ai_url":"http://192.168.1.30:1234/","ai_model":"m"}`)
	file := filepath.Join(dir, "config.json")
	if err := os.WriteFile(file, settings, 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(file)
	code, out, errs := setup(t, "en", dir, "questions")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "questions", out, "come from its config.json", "(now: 6h)", "(now: 3)", "(now: "+backups+")",
		"(now: 10.0.0.5:8766)", "(now: fipni.example)", "(now: 7)", "(now: 30 days)", "(now: 12 days)", "The private addresses it has now:\n     none found",
		"approval_for is all_changes (", "agents_may_stop is false (", "brake_window and brake_changes, is off",
		"the AI helper (ai_url and ai_model), now http://192.168.1.30:1234.",
		"Careful: http://192.168.1.30:1234 is not this computer, so page text and search words leave this computer.")
	if strings.Contains(out, "It has no config.json") {
		t.Error("said there is no config.json when there is one")
	}
	after, _ := os.Stat(file)
	if got, _ := os.ReadFile(file); !bytes.Equal(got, settings) || !after.ModTime().Equal(before.ModTime()) {
		t.Error("asking the questions changed config.json")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("asking the questions added files: %v", entries)
	}
}

// The wizard offers only the settings it may fill in: never a safety
// setting, which an agent must not be able to loosen through it.
func TestSetupNeverOffersASafetySetting(t *testing.T) {
	fakeAddresses(t)
	allowed := []string{"--backup-every", "--backup-keep", "--backup-dir", "--network-listen", "--network-names",
		"--depth-warning", "--source-max-age-days", "--todo-stale-days"}
	for _, lang := range []string{"en", "es"} {
		_, out, _ := setup(t, lang, t.TempDir(), "questions")
		offered := regexp.MustCompile(`--[a-z-]+`).FindAllString(out, -1)
		if len(offered) < len(allowed) {
			t.Fatalf("%s: only %v offered:\n%s", lang, offered, out)
		}
		for _, option := range offered {
			if !slices.Contains(allowed, option) {
				t.Errorf("%s: the questions offer %s", lang, option)
			}
		}
		for _, word := range []string{"approval", "brake", "agents_may_stop", "agents-may-stop"} {
			if strings.Contains(strings.ToLower(out), "--"+word) {
				t.Errorf("%s: the questions offer a safety setting: %s", lang, word)
			}
		}
	}
}

func TestSetupRefusals(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{}, {"nonsense"}, {"questions", "more"}} {
		code, out, errs := setup(t, "en", dir, args...)
		if code != exitUsage || out != "" || !strings.HasPrefix(errs, "Usage: fipni setup") {
			t.Errorf("%v: exit %d, %q, %q", args, code, out, errs)
		}
	}

	// A settings file Fipni would refuse at startup is refused here too.
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"backup_evry":"6h"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := setup(t, "en", dir, "questions")
	if code != exitFailed || out != "" || !strings.Contains(errs, "backup_evry") {
		t.Errorf("a mistyped setting: exit %d, %q, %q", code, out, errs)
	}
}

// An install that runs as its own user cannot be read by the agent's user:
// the wizard says whom to run it as.
func TestSetupOnAFolderOfAnotherUser(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions that apply to this user")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	code, out, errs := setup(t, "en", dir, "questions")
	if code != exitFailed || out != "" || !strings.Contains(errs, "it belongs to another user") ||
		!strings.Contains(errs, typedAsOwn()+" setup questions") {
		t.Errorf("exit %d, %q, %q", code, out, errs)
	}
}

// Only the addresses network_listen accepts are suggested, each as the answer
// takes it, IPv6 in brackets, with the connection it is on.
func TestSetupSuggestsOnlyPrivateAddresses(t *testing.T) {
	fakeAddresses(t, "127.0.0.1/8", "::1/128", "169.254.3.4/16", "fe80::1/64", "203.0.113.7/24",
		"192.168.1.5/24", "fd00::5/64", "100.64.1.2/10", "2001:db8::9/64")
	got := env{}.addressChoices()
	want := "     192.168.1.5:8766  (net5)\n     [fd00::5]:8766  (net6)\n     100.64.1.2:8766  (net7)"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, line := range strings.Split(got, "\n") {
		if address := strings.Fields(line)[0]; config.CheckNetwork(address) != nil {
			t.Errorf("%s is offered and would be refused", address)
		}
	}
}

// The real list, not the one the tests make up: this computer's own 127.0.0.1 is
// in it, and each address has the name of its connection.
func TestThisComputersAddresses(t *testing.T) {
	addresses, err := localAddresses()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(addresses, func(a localAddress) bool { return a.ip.String() == "127.0.0.1" }) {
		t.Errorf("no 127.0.0.1 in %v", addresses)
	}
	for _, a := range addresses {
		if a.on == "" {
			t.Errorf("%v has no connection's name", a.ip)
		}
	}
}

// unchanged fails the test if the folder's files differ from before: what a
// refused setup must leave behind.
func unchanged(t *testing.T, what, dir string, before map[string]string) {
	t.Helper()
	if now := folderFiles(t, dir); !maps.Equal(now, before) {
		t.Errorf("%s changed the folder: before %v, after %v", what, before, now)
	}
}

// folderFiles is each file in dir with its contents and modification time;
// nil if dir does not exist.
func folderFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		info, _ := entry.Info()
		data, _ := os.ReadFile(filepath.Join(dir, entry.Name()))
		files[entry.Name()] = info.ModTime().String() + " " + info.Mode().String() + " " + string(data)
	}
	return files
}

// On a new install, apply makes the data folder, only for this user, and a
// config.json holding only the answers; Fipni reads them back as given.
func TestSetupApplyOnANewInstall(t *testing.T) {
	fakeAddresses(t, "10.0.0.5/24")
	dir := filepath.Join(t.TempDir(), "data")
	code, out, errs := setup(t, "en", dir, "apply", "--backup-every", "12h", "--backup-keep", "30",
		"--network-listen", "10.0.0.5:8766", "--network-names", " fipni.example , ", "--depth-warning", "5", "--source-max-age-days", "90",
		"--todo-stale-days", "14")
	if code != exitOK || errs != "" {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "apply", out, "Saved in "+filepath.Join(dir, "config.json"),
		"  backup_every: 24h -> 12h\n  backup_keep: 14 -> 30\n  network_listen: off -> 10.0.0.5:8766\n  network_names: none -> fipni.example\n  depth_warning: 10 -> 5\n  source_max_age_days: 180 -> 90\n  todo_stale_days: 30 -> 14\n",
		"start it (fipni serve)", "fipni invite NAME", "fipni secrets init", "See the safety settings with fipni setup show", "Other computers")
	if strings.Contains(out, "backup_dir") || strings.Contains(out, "Careful") {
		t.Errorf("shows a setting that did not change, or warns about an address of this computer:\n%s", out)
	}
	folder, _ := os.Stat(dir)
	file, _ := os.Stat(filepath.Join(dir, "config.json"))
	if runtime.GOOS != "windows" && (folder.Mode().Perm() != 0o700 || file.Mode().Perm() != 0o600) {
		t.Errorf("folder %v, file %v: others can read the settings", folder.Mode(), file.Mode())
	}
	if files := folderFiles(t, dir); len(files) != 1 {
		t.Errorf("left more than config.json behind: %v", files)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	var written map[string]any
	if err := json.Unmarshal(data, &written); err != nil || len(written) != 7 {
		t.Errorf("config.json holds more than the answers: %v %s", err, data)
	}
	c, err := config.Load(dir)
	if err != nil || c.BackupEvery != "12h" || c.BackupKeep != 30 || c.NetworkListen != "10.0.0.5:8766" ||
		!slices.Equal(c.NetworkNames, []string{"fipni.example"}) || c.DepthWarning != 5 || c.SourceMaxAgeDays != 90 ||
		c.TodoStaleDays != 14 {
		t.Errorf("read back: %+v, %v", c, err)
	}
	if c.ApprovalFor != config.Default().ApprovalFor || !c.AgentsMayStop || c.BrakeWindow != "10m" {
		t.Errorf("the safety settings are not the defaults: %+v", c)
	}

	// The same answers again: nothing to write.
	before := folderFiles(t, dir)
	code, out, _ = setup(t, "es", dir, "apply", "--backup-every", "12h")
	if code != exitOK || !strings.Contains(out, "Nada que cambiar") {
		t.Errorf("the same answer again: exit %d, %q", code, out)
	}
	unchanged(t, "the same answer again", dir, before)
}

// A first setup that keeps every default writes nothing, says why, and
// still gives the person the next steps (M15). Seen on a fresh machine at
// M13: it said a file that was not there "already holds these answers".
func TestSetupApplyOnlyDefaultsAndNoFile(t *testing.T) {
	fakeAddresses(t)
	for _, c := range []struct{ lang, says, next, wrong string }{
		{"en", "Nothing to write: these answers are Fipni's defaults, which it uses while there is no ", "Next, for the person:", "already holds"},
		{"es", "Nada que escribir: estas respuestas son los valores por defecto de Fipni, que usa mientras no exista ", "A continuación, para la persona:", "ya tiene"},
	} {
		for _, answers := range [][]string{
			{"--backup-every", "24h"},
			{"--backup-keep", "14", "--backup-dir", "default", "--network-listen", "off", "--network-names", "none"},
		} {
			for _, made := range []bool{false, true} {
				dir := filepath.Join(t.TempDir(), "data")
				if made {
					if err := os.Mkdir(dir, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				before := folderFiles(t, dir)
				code, out, errs := setup(t, c.lang, dir, append([]string{"apply"}, answers...)...)
				what := c.lang + " " + strings.Join(answers, " ")
				if code != exitOK || errs != "" {
					t.Fatalf("%s: exit %d: %s", what, code, errs)
				}
				contains(t, what, out, c.says+filepath.Join(dir, "config.json")+".", c.next, "fipni invite")
				if strings.Contains(out, c.wrong) || strings.Contains(out, "->") {
					t.Errorf("%s: names a file that is not there, or a change:\n%s", what, out)
				}
				unchanged(t, what, dir, before)
				if _, err := os.Stat(dir); made == os.IsNotExist(err) {
					t.Errorf("%s: the data folder was made or removed (%v)", what, err)
				}
			}
		}

		// With a file that already holds the answer, the old words stay,
		// with no next steps: that setup was done before.
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"backup_every":"12h"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, _ := setup(t, c.lang, dir, "apply", "--backup-every", "12h")
		if code != exitOK || !strings.Contains(out, c.wrong) || strings.Contains(out, c.next) || strings.Contains(out, c.says) {
			t.Errorf("%s, a file with the answer: exit %d, %q", c.lang, code, out)
		}
	}
}

// The next steps also show the form for an install under its own user, in
// one fixed line after the numbered steps and before any warning (M15):
// after a change, with and without the network step, and after a first
// setup that keeps every default.
func TestSetupNextStepsShowTheOwnUserForm(t *testing.T) {
	fakeAddresses(t, "10.0.0.5/24")
	line := func(lang string) string {
		text := i18n.New(lang)
		return text.T(text.Pick("setup_next_own_user", service.Words()), typedAsOwn()) + "\n"
	}
	if runtime.GOOS != "windows" && line("en") != "  If Fipni runs as its own user (docs/own-user.md), run each fipni command as that user, for example: "+typedAsOwn()+" invite NAME\n" {
		t.Errorf("the line is %q", line("en"))
	}
	for _, c := range []struct{ lang, line, four, five string }{
		{"en", line("en"), "  4. ", "  5. "},
		{"es", line("es"), "  4. ", "  5. "},
	} {
		for _, run := range []struct {
			what    string
			answers []string
			five    bool
		}{
			{"a change", []string{"--backup-every", "12h"}, false},
			{"the network", []string{"--network-listen", "10.0.0.5:8766"}, true},
			{"the network, an address not here", []string{"--network-listen", "10.0.0.9:8766"}, true},
			{"only defaults", []string{"--backup-every", "24h"}, false},
		} {
			dir := filepath.Join(t.TempDir(), "data")
			code, out, errs := setup(t, c.lang, dir, append([]string{"apply"}, run.answers...)...)
			what := c.lang + ", " + run.what
			if code != exitOK || errs != "" {
				t.Fatalf("%s: exit %d: %s", what, code, errs)
			}
			at := strings.Index(out, c.line)
			if at < 0 || strings.Count(out, c.line) != 1 {
				t.Errorf("%s: the own-user line is not there once:\n%s", what, out)
				continue
			}
			last := c.four
			if run.five {
				last = c.five
			}
			if step := strings.LastIndex(out, last); step < 0 || step > at || strings.Contains(out[at:], c.five) {
				t.Errorf("%s: the own-user line is not right after step %q:\n%s", what, last, out)
			}
			// The address shows in the changes too; the warning is its last place.
			if warn := strings.LastIndex(out, "10.0.0.9 "); strings.Contains(run.what, "not here") && warn < at {
				t.Errorf("%s: no warning, or the line comes after it:\n%s", what, out)
			}
		}
	}

	// Words that change nothing give no next steps, so no line either.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"backup_every":"12h"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := setup(t, "en", dir, "apply", "--backup-every", "12h"); strings.Contains(out, typedAsOwn()) {
		t.Errorf("nothing changed, yet it gives the own-user line:\n%s", out)
	}
}

// Everything the wizard was not asked to change stays as the person wrote
// it: above all the safety settings, and settings it never asks about.
func TestSetupApplyKeepsEverythingElse(t *testing.T) {
	fakeAddresses(t)
	dir := t.TempDir()
	own := `{"listen":"127.0.0.1:9000","approval_for":"all_changes","agents_may_stop":false,
		"ai_url":"http://127.0.0.1:1234","ai_model":"text-embedding-nomic-embed-text-v1.5",
		"brake_window":"5m","brake_changes":20,"backup_every":"6h","network_listen":"10.0.0.5:8766","network_names":["a.example","b.example"]}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	usb := filepath.Join(t.TempDir(), "usb", "fipni") // a full path on any system
	code, out, errs := setup(t, "en", dir, "apply", "--backup-every", "off", "--backup-dir", usb)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "apply", out, "backup_every: 6h -> off", "backup_dir: "+dir+"-backups -> "+usb,
		"Careful: 10.0.0.5 is not one of this computer's addresses")
	var was, now map[string]json.RawMessage
	json.Unmarshal([]byte(own), &was)
	data, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	json.Unmarshal(data, &now)
	for key, value := range was {
		if key == "backup_every" {
			continue
		}
		var a, b bytes.Buffer
		json.Compact(&a, value)
		json.Compact(&b, now[key])
		if a.String() != b.String() {
			t.Errorf("%s was %s, now %s", key, a.String(), b.String())
		}
	}
	if len(now) != len(was)+1 {
		t.Errorf("settings added or lost: %s", data)
	}

	// default, off and none take a setting out, so its default applies.
	code, _, errs = setup(t, "en", dir, "apply", "--backup-dir", "default", "--network-listen", "off", "--network-names", "none")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "config.json"))
	now = nil
	json.Unmarshal(data, &now)
	for _, key := range []string{"backup_dir", "network_listen", "network_names"} {
		if _, found := now[key]; found {
			t.Errorf("%s is still there: %s", key, data)
		}
	}
	if _, found := now["approval_for"]; !found {
		t.Errorf("a safety setting went with them: %s", data)
	}
	if _, found := now["ai_url"]; !found {
		t.Errorf("the AI helper's setting went with them: %s", data)
	}
}

// A file that holds only null has no settings; a name written with capitals is the
// same setting; written twice, it is left for the person to correct.
func TestSetupApplyOnAnUnusualFile(t *testing.T) {
	fakeAddresses(t)
	for file, want := range map[string]string{
		"null":                                 "{\n  \"backup_keep\": 3\n}\n",
		`{"Backup_Keep": 7}`:                   "{\n  \"backup_keep\": 3\n}\n",
		`{"Depth_Warning": 7}`:                 "{\n  \"Depth_Warning\": 7,\n  \"backup_keep\": 3\n}\n",
		`{"backup_keep": 7, "Backup_Keep": 5}`: "",
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _, errs := setup(t, "en", dir, "apply", "--backup-keep", "3")
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" {
			if code != exitFailed || string(got) != file || !strings.Contains(errs, "more than once") || strings.Contains(errs, "would not start") {
				t.Errorf("%s: exit %d, %s\n%s", file, code, errs, got)
			}
		} else if code != exitOK || string(got) != want {
			t.Errorf("%s: exit %d, %s\n%s", file, code, errs, got)
		}
	}
}

// New settings that are in place, but not confirmed by the disk, are a warning and
// not a failure: the command goes on to say what changed and what comes next.
func TestSetupApplySavedButNotConfirmedByTheDisk(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder that can be written to but not read")
	}
	fakeAddresses(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	code, out, errs := setup(t, "en", dir, "apply", "--backup-every", "6h")
	if code != exitOK || !strings.Contains(errs, "the disk did not confirm it") {
		t.Errorf("exit %d: %s", code, errs)
	}
	contains(t, "apply", out, "backup_every: 24h -> 6h")
	if data, err := os.ReadFile(filepath.Join(dir, "config.json")); err != nil || !strings.Contains(string(data), `"6h"`) {
		t.Errorf("the file: %s %v", data, err)
	}
}

// What only the person changes, they can change on the web page's Settings page
// too, and every text of the setup that sends them to config.json says so. The
// help does not call that page read-only.
func TestSetupNamesTheSettingsPage(t *testing.T) {
	fakeAddresses(t)
	for lang, page := range map[string]string{"en": "the web page's Settings page", "es": "la página de Ajustes de la página web"} {
		dir := t.TempDir()
		_, asked, _ := setup(t, lang, dir, "questions")
		_, applied, _ := setup(t, lang, dir, "apply", "--backup-every", "6h")
		_, shown, _ := setup(t, lang, dir, "show")
		_, _, safety := setup(t, lang, dir, "apply", "--approval-for", "nothing")
		_, _, ai := setup(t, lang, dir, "apply", "--ai-url", "http://127.0.0.1:1")
		for name, c := range map[string]struct {
			text  string
			times int
		}{"questions": {asked, 2}, "apply": {applied, 1}, "show": {shown, 1}, "a safety setting": {safety, 1}, "the AI helper": {ai, 1}} {
			if got := strings.Count(c.text, page); got != c.times {
				t.Errorf("%s, %s: names the page %d times, want %d:\n%s", lang, name, got, c.times, c.text)
			}
		}
		if elsewhere := i18n.New(lang).T("ai_elsewhere", "http://ai.example"); !strings.Contains(elsewhere, page) {
			t.Errorf("%s: %s", lang, elsewhere)
		}
		help := i18n.New(lang).T("usage")
		if strings.Contains(help, "read-only web") || strings.Contains(help, "web de solo lectura") {
			t.Errorf("%s: the help calls the web page read-only", lang)
		}
	}
}

// The wizard refuses to touch a safety setting, however it is written, in
// either language, and changes nothing else in the same call.
func TestSetupApplyRefusesSafetySettings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"backup_keep":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before := folderFiles(t, dir)
	for _, option := range [][]string{{"--approval-for", "nothing"}, {"-approval-for=nothing"}, {"--agents-may-stop=false"},
		{"--agents_may_stop", "false"}, {"--brake-window", "off"}, {"--brake-changes=100000"}} {
		args := append([]string{"apply", "--backup-keep", "5"}, option...)
		code, out, errs := setup(t, "en", dir, args...)
		if code != exitFailed || out != "" || !strings.Contains(errs, "it is a safety setting") || !strings.Contains(errs, "Nothing was changed") {
			t.Errorf("%v: exit %d, %q, %q", option, code, out, errs)
		}
		unchanged(t, strings.Join(option, " "), dir, before)
	}
	code, _, errs := setup(t, "es", dir, "apply", "--brake-window", "off")
	if code != exitFailed || !strings.Contains(errs, "fipni setup no cambia brake_window: es un ajuste de seguridad") {
		t.Errorf("es: exit %d, %q", code, errs)
	}
}

// The wizard never turns the AI helper on (M11): that sends page text to a
// model, and only the person chooses it. Refused however it is written, in
// either language, changing nothing else in the same call.
func TestSetupApplyRefusesTheAIHelper(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"backup_keep":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before := folderFiles(t, dir)
	for _, option := range [][]string{{"--ai-url", "http://127.0.0.1:1234"}, {"-ai-url=http://127.0.0.1:1234"},
		{"--ai_url", "http://127.0.0.1:1234"}, {"--ai-model", "m"}, {"--ai_model=m"}} {
		args := append([]string{"apply", "--backup-keep", "5"}, option...)
		code, out, errs := setup(t, "en", dir, args...)
		if code != exitFailed || out != "" || !strings.Contains(errs, "turning the AI helper on sends page text to a model") ||
			!strings.Contains(errs, "Nothing was changed") {
			t.Errorf("%v: exit %d, %q, %q", option, code, out, errs)
		}
		unchanged(t, strings.Join(option, " "), dir, before)
	}
	code, _, errs := setup(t, "es", dir, "apply", "--ai-url", "http://127.0.0.1:1234")
	if code != exitFailed || !strings.Contains(errs, "fipni setup no cambia ai_url: activar el ayudante de IA") {
		t.Errorf("es: exit %d, %q", code, errs)
	}
}

// An answer Fipni would refuse at startup is refused before anything is
// written: on a new install, not even the folder is made.
func TestSetupApplyRefusesWhatFipniWouldNotStartWith(t *testing.T) {
	fakeAddresses(t)
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	for _, args := range [][]string{
		{"--backup-every", "2"}, {"--backup-every", "1s"}, {"--backup-keep", "0"}, {"--backup-keep", "many"},
		{"--depth-warning", "-1"}, {"--source-max-age-days", "1.5"},
		{"--todo-stale-days", "0"}, {"--todo-stale-days", "a month"}, {"--backup-dir", "backups"},
		{"--backup-dir", filepath.Join(dir, "backups")}, {"--backup-dir", dir},
		{"--network-listen", "[::]:8766"}, {"--network-listen", ":8766"}, {"--network-listen", "0.0.0.0"}, {"--network-listen", "203.0.113.7:8766"}, {"--network-listen", "fipni.example:8766"},
		{"--network-listen", "10.0.0.5"}, {"--network-names", "fipni.example"},
		{"--network-listen", "10.0.0.5:8766", "--network-names", "Fipni.Example"},
	} {
		code, out, errs := setup(t, "en", dir, append([]string{"apply"}, args...)...)
		if code != exitFailed || out != "" || !strings.Contains(errs, "Nothing was changed") && !strings.Contains(errs, "nothing was changed") {
			t.Errorf("%v: exit %d, %q, %q", args, code, out, errs)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("%v: refused, but the data folder was made", args)
		}
	}

	// A config.json with a mistake is the person's to fix.
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"backup_evry":"6h"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before := folderFiles(t, dir)
	code, _, errs := setup(t, "en", dir, "apply", "--backup-every", "6h")
	if code != exitFailed || !strings.Contains(errs, "a person must fix by hand first") || !strings.Contains(errs, "backup_evry") {
		t.Errorf("a broken config.json: exit %d, %q", code, errs)
	}
	unchanged(t, "a broken config.json", dir, before)
}

func TestSetupApplyUsage(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"apply"}, {"apply", "--backup-every", "6h", "extra"}, {"apply", "--listen", "127.0.0.1:9"}, {"apply", "--backup-every"}} {
		code, out, _ := setup(t, "en", dir, args...)
		if code != exitUsage || out != "" {
			t.Errorf("%v: exit %d, %q", args, code, out)
		}
	}
	if files := folderFiles(t, dir); len(files) != 0 {
		t.Errorf("a mistyped command wrote %v", files)
	}
}

func TestSetupApplyOnAFolderOfAnotherUser(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions that apply to this user")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	code, _, errs := setup(t, "en", dir, "apply", "--backup-every", "6h")
	if code != exitFailed || !strings.Contains(errs, typedAsOwn()+" setup apply") {
		t.Errorf("exit %d, %q", code, errs)
	}
}

// A first setup where the person keeps every default (M15 step 10): the
// questions tell the agent to give one answer as it is, since apply needs one,
// and that answer gives the next steps, whose step 4 shows the safety settings
// with fipni setup show rather than in a config.json that is not there. Nothing
// is made. Both languages, from the questions to the next steps.
func TestSetupKeepingEveryDefault(t *testing.T) {
	fakeAddresses(t)
	for lang, words := range map[string]struct{ keep, step4 string }{
		"en": {"If none differs and there is no config.json yet, still give one answer as it is, such as ",
			"\n  4. See the safety settings with fipni setup show, and change them, if you want to, on the web page's Settings page or by hand in config.json (docs/safety.md).\n"},
		"es": {"Si ninguna es distinta y aún no hay config.json, da igualmente una respuesta tal como está, como ",
			"\n  4. Mira los ajustes de seguridad con fipni setup show, y cámbialos, si quieres, en la página de Ajustes de la página web o a mano en config.json (docs/es/safety.md).\n"},
	} {
		dir := filepath.Join(t.TempDir(), "data")
		_, out, _ := setup(t, lang, dir, "questions")
		_, example, _ := strings.Cut(out, words.keep)
		answer := regexp.MustCompile(`^(--[a-z-]+) ([^\s,]+),`).FindStringSubmatch(example)
		if answer == nil {
			t.Fatalf("%s: the questions do not say what to do when every answer stays:\n%s", lang, out)
		}
		code, out, errs := setup(t, lang, dir, "apply", answer[1], answer[2])
		if code != exitOK || errs != "" || !strings.Contains(out, words.step4) || strings.Contains(out, "->") {
			t.Errorf("%s: apply %s %s: exit %d, stdout %q, stderr %q", lang, answer[1], answer[2], code, out, errs)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s: the data folder was made (%v)", lang, err)
		}
	}
}

// Every example answer the questions give (in either language) is one apply
// takes: a suggestion the program would refuse is a bug.
func TestSetupQuestionsExamplesWork(t *testing.T) {
	fakeAddresses(t)
	for _, lang := range []string{"en", "es"} {
		dir := t.TempDir()
		_, out, _ := setup(t, lang, dir, "questions")
		tried := 0
		for _, m := range regexp.MustCompile(`--([a-z-]+) ([^\s,]+)`).FindAllStringSubmatch(out, -1) {
			if strings.ToLower(m[2]) != m[2] { // a placeholder, such as ADDRESS:8766
				continue
			}
			tried++
			answer := m[2]
			if runtime.GOOS == "windows" && strings.HasPrefix(answer, "/") {
				// A full path in the examples, /full/path, is written the
				// Unix way; on Windows it is one only on a drive.
				answer = filepath.VolumeName(dir) + filepath.FromSlash(answer)
			}
			if code, _, errs := setup(t, lang, dir, "apply", "--"+m[1], answer); code != exitOK {
				t.Errorf("%s: the example --%s %s is refused: %s", lang, m[1], m[2], errs)
			}
		}
		if tried < 8 {
			t.Errorf("%s: only %d examples found", lang, tried)
		}
	}
}

// "fipni setup show" lists every setting, the wizard's and the person's own,
// and only reads.
func TestSetupShow(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	code, out, errs := setup(t, "en", dir, "show")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errs)
	}
	contains(t, "show, new", out, "There is no "+filepath.Join(dir, "config.json")+" yet", "  backup_every         24h\n",
		"  backup_dir           "+dir+"-backups\n", "  network_names        none\n", "  todo_stale_days      30\n", "The person's own, which fipni setup never changes",
		"  approval_for         others_pages\n", "  agents_may_stop      true\n", "  brake_window         10m\n",
		"  brake_changes        60\n", "  listen               127.0.0.1:8765\n", "  ai_url               off\n",
		"  ai_model             \n", "  trusted_proxies      none\n", "AI helper: off. Fipni sends page text nowhere. Setting ai_url would send page text and search words",
		"Language: en")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("show made the data folder: %v", err)
	}

	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"backup_keep":3,"network_listen":"10.0.0.5:8766","todo_stale_days":45,
		"approval_for":"nothing","agents_may_stop":false,"brake_window":"off","brake_changes":5,"listen":"127.0.0.1:9000",
		"ai_url":"http://127.0.0.1:1234","ai_model":"text-embedding-nomic-embed-text-v1.5",
		"trusted_proxies":["127.0.0.1","10.0.0.0/8"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before := folderFiles(t, dir)
	code, out, _ = setup(t, "es", dir, "show")
	if code != exitOK {
		t.Fatalf("es: exit %d", code)
	}
	contains(t, "show es", out, "Ajustes en "+filepath.Join(dir, "config.json"), "  backup_keep          3\n",
		"  network_listen       10.0.0.5:8766\n", "  todo_stale_days      45\n", "Los de la persona", "  approval_for         nothing\n",
		"  agents_may_stop      false\n", "  brake_window         off\n", "  brake_changes        5\n",
		"  listen               127.0.0.1:9000\n", "  ai_url               http://127.0.0.1:1234\n",
		"  ai_model             text-embedding-nomic-embed-text-v1.5\n",
		"  trusted_proxies      127.0.0.1, 10.0.0.0/8\n",
		"Ayudante de IA: activado. Mientras Fipni funcione con estos ajustes, el texto de cada página en uso y las palabras de cada búsqueda se envían al modelo en http://127.0.0.1:1234 (docs/es/ai.md).",
		"Idioma: es")
	if strings.Contains(out, "Atención:") {
		t.Errorf("warned that text leaves this computer for 127.0.0.1:\n%s", out)
	}
	unchanged(t, "show", dir, before)

	// Pointed at another computer, show says that page text leaves this one.
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"ai_url":"https://embed.example","ai_model":"m"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, _ = setup(t, "en", dir, "show")
	contains(t, "show elsewhere", out, "AI helper: on. While Fipni runs with these settings, the text of every page in use and the words of every search are sent to the model at https://embed.example (docs/ai.md).",
		"Careful: https://embed.example is not this computer")

	if code, _, _ := setup(t, "en", dir, "show", "more"); code != exitUsage {
		t.Errorf("show more: exit %d", code)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		os.Chmod(dir, 0)
		defer os.Chmod(dir, 0o700)
		if code, _, errs := setup(t, "en", dir, "show"); code != exitFailed || !strings.Contains(errs, "fipni setup show") {
			t.Errorf("a folder of another user: exit %d, %q", code, errs)
		}
	}
}

// Errors reach a person in their language, from deep in Fipni (the database,
// the settings file) as from the command itself; English stays as it was.
func TestErrorsInThePersonsLanguage(t *testing.T) {
	in := newInstall(t)
	for _, c := range []struct {
		args   []string
		en, es string
	}{
		{[]string{"revoke", "nobody"}, `no such agent: "nobody" (or it is already revoked)`, `no existe ese agente: "nobody" (o ya está revocado)`},
		{[]string{"approve", "99"}, "no such approval request", "no existe esa solicitud de aprobación"},
		{[]string{"links", "Bad Path"}, "invalid page path: use only small letters", "ruta de página no válida: usa solo minúsculas"},
		{[]string{"todos", "999"}, "no such to-do", "no existe esa tarea"},
		// Refusals that were English sentences until the cleanup review.
		{[]string{"invite", "--rights", "pages-read,flying", "testbot"}, `unknown right "flying": the rights are pages-read`, `permiso desconocido "flying": los permisos son pages-read`},
		{[]string{"templates", "remove", "decision"}, `"decision" is built in and cannot be removed`, `"decision" está incluida y no se puede borrar`},
	} {
		code, _, errs := in.fipni("en", c.args...)
		if code == exitOK || !strings.Contains(errs, c.en) {
			t.Errorf("en %v: exit %d, %q", c.args, code, errs)
		}
		code, _, errs = in.fipni("es", c.args...)
		if code == exitOK || !strings.Contains(errs, c.es) || !strings.Contains(errs, "Fipni no pudo hacerlo") {
			t.Errorf("es %v: exit %d, %q", c.args, code, errs)
		}
	}

	// The settings file's checks, in setup.
	code, _, errs := setup(t, "es", t.TempDir(), "apply", "--backup-every", "2")
	if code != exitFailed || !strings.Contains(errs, `config.json: backup_every debe ser "off" o al menos 1m0s, como "24h"; se recibió "2"`) {
		t.Errorf("setup es: exit %d, %q", code, errs)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"backup_evry":"6h"}`), 0o600)
	code, _, errs = setup(t, "es", dir, "show")
	if code != exitFailed || !strings.Contains(errs, `config.json: "backup_evry" no es un ajuste que Fipni conozca`) {
		t.Errorf("a mistyped setting, es: exit %d, %q", code, errs)
	}
}

// A step of undo that fails says why in the person's language.
func TestUndoFailureInThePersonsLanguage(t *testing.T) {
	in := newInstall(t)
	if _, err := in.service.Create("bob", core.NewPage{Path: "notes/b", Title: "Bob's", Content: "x\n"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(in.dir, "pages", "notes", "b.md")); err != nil {
		t.Fatal(err)
	}
	in.store.Close()
	_, out, errs := in.fipni("es", "undo", "--since", "1h", "--yes", "bob")
	contains(t, "undo es", out+errs, "NO hecho", "se cambió un archivo fuera de Fipni")
}

// --data may come before or after the wizard's word: agents try both.
func TestSetupDataBeforeOrAfter(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	// The folder used when --data is not read: a decoy, never a real one.
	decoy := filepath.Join(t.TempDir(), "decoy")
	getenv := func(key string) string {
		if key == "FIPNI_DATA" {
			return decoy
		}
		return ""
	}
	run := func(args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := Run(context.Background(), args, getenv, strings.NewReader(""), &out, &errs)
		return code, out.String(), errs.String()
	}
	defer func() {
		if _, err := os.Stat(decoy); !os.IsNotExist(err) {
			t.Errorf("--data was not used: the default folder was written: %v", err)
		}
	}()
	for _, args := range [][]string{{"setup", "questions", "--data", dir}, {"setup", "--data", dir, "questions"},
		{"setup", "show", "--data=" + dir}} {
		if code, out, errs := run(args...); code != exitOK || !strings.Contains(out, dir) {
			t.Errorf("%v: exit %d, %q", args, code, errs)
		}
	}
	if code, out, errs := run("setup", "apply", "--backup-every", "6h", "--data", dir); code != exitOK || !strings.Contains(out, "backup_every: 24h -> 6h") {
		t.Fatalf("apply with --data after: exit %d, %q %q", code, out, errs)
	}
	if c, err := config.Load(dir); err != nil || c.BackupEvery != "6h" {
		t.Errorf("not saved in the folder given: %+v %v", c, err)
	}
	if code, _, _ := run("setup", "apply", "--data", dir); code != exitUsage {
		t.Errorf("--data alone is not an answer: exit %d", code)
	}
	if code, _, _ := run("setup", "questions", "--data", dir, "extra"); code != exitUsage {
		t.Errorf("a stray word after --data: exit %d", code)
	}
}
