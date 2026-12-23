package i18n

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// No message may be written twice in a file: the program would use the later
// one without a word, and the first would be lost. A new message was once
// given the name of an old one (M13); this test is what would have said so.
func TestNoMessageIsWrittenTwice(t *testing.T) {
	for _, lang := range []string{English, Spanish} {
		data, err := files.ReadFile("messages/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		if _, err := decoder.Token(); err != nil { // the opening brace
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				t.Fatal(err)
			}
			name, _ := key.(string)
			if seen[name] {
				t.Errorf("%s.json has %q twice", lang, name)
			}
			seen[name] = true
			if _, err := decoder.Token(); err != nil { // its text
				t.Fatal(err)
			}
		}
		if len(seen) != len(catalogs[lang]) {
			t.Errorf("%s.json: %d messages read here, %d in the program", lang, len(seen), len(catalogs[lang]))
		}
	}
}

// verbs finds the blanks in a message, such as %s or %q.
var verbs = regexp.MustCompile(`%[a-zA-Z%]`)

// Both languages must have every message, with the same blanks in the same
// order. This fails as soon as someone adds text in only one language.
func TestLanguagesMatch(t *testing.T) {
	english, spanish := catalogs[English], catalogs[Spanish]
	for key, en := range english {
		es, ok := spanish[key]
		if !ok {
			t.Errorf("es.json is missing %q", key)
			continue
		}
		if strings.TrimSpace(en) == "" || strings.TrimSpace(es) == "" {
			t.Errorf("%q is empty in one language", key)
		}
		if a, b := verbs.FindAllString(en, -1), verbs.FindAllString(es, -1); !slices.Equal(a, b) {
			t.Errorf("%q has blanks %v in English but %v in Spanish", key, a, b)
		}
	}
	for key := range spanish {
		if _, ok := english[key]; !ok {
			t.Errorf("en.json is missing %q", key)
		}
	}
}

// guide finds the files of this repository that a message sends the reader to.
var guide = regexp.MustCompile(`\b(?:docs|internal|scripts)/[\w./-]+\.[a-z]+\b`)

// A message that names a file is of use only while the file is there. The setup
// wizard went on naming docs/fipni.service after that file had moved (M17).
func TestFilesInMessagesAreThere(t *testing.T) {
	found := 0
	for lang, messages := range catalogs {
		for key, text := range messages {
			for _, name := range guide.FindAllString(text, -1) {
				found++
				if _, err := os.Stat(filepath.Join("..", "..", filepath.FromSlash(name))); err != nil {
					t.Errorf("%s.json, %q names %s: %v", lang, key, name, err)
				}
			}
		}
	}
	if found < 20 {
		t.Fatalf("only %d files named: the pattern no longer matches the messages", found)
	}
}

// A Spanish message leads to the Spanish guide, wherever there is one: the person who
// reads it chose Spanish. Many went on naming the English one.
func TestSpanishMessagesNameTheSpanishGuides(t *testing.T) {
	found := 0
	for key, text := range catalogs[Spanish] {
		for _, name := range guide.FindAllString(text, -1) {
			if strings.HasPrefix(name, "docs/es/") {
				found++
				continue
			}
			spanish := "docs/es/" + strings.TrimPrefix(name, "docs/")
			if _, err := os.Stat(filepath.Join("..", "..", filepath.FromSlash(spanish))); err == nil {
				t.Errorf("es.json, %q names %s, and there is %s", key, name, spanish)
			}
		}
	}
	if found < 20 {
		t.Errorf("only %d Spanish guides named: they are somewhere else now", found)
	}
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"nothing set", nil, English},
		{"system Spanish", map[string]string{"LANG": "es_ES.UTF-8"}, Spanish},
		{"dash form", map[string]string{"FIPNI_LANG": "es-MX"}, Spanish},
		{"capitals", map[string]string{"FIPNI_LANG": "ES"}, Spanish},
		{"unsupported language", map[string]string{"LANG": "fr_FR.UTF-8"}, English},
		{"similar prefix is not Spanish", map[string]string{"LANG": "est_EE.UTF-8"}, English},
		{"FIPNI_LANG beats system", map[string]string{"FIPNI_LANG": "en", "LANG": "es_ES"}, English},
		{"LC_ALL beats LANG", map[string]string{"LC_ALL": "es_ES", "LANG": "en_US"}, Spanish},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Detect(func(k string) string { return tt.env[k] }); got != tt.want {
				t.Errorf("Detect() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrinter(t *testing.T) {
	if got := New(Spanish).T("version", "1"); got != "Fipni versión 1" {
		t.Errorf("Spanish message = %q", got)
	}
	if got := New("fr").T("version", "1"); got != "Fipni version 1" {
		t.Errorf("unsupported language should use English, got %q", got)
	}
	if got := New(English).T("no_such_key"); got != "no_such_key" {
		t.Errorf("unknown key = %q", got)
	}
}

// keyUse finds a message key written out in the code, as in text.T("key"),
// e.say("key") or i18n.Err("key").
var keyUse = regexp.MustCompile(`(?:\.T|\bsay|\bwarn|\bErr)\("([a-z0-9_]+)"\s*[,)]`)

// Every message the program asks for by name must exist. A missing one would
// not fail: the person would just see its name, such as "invite_rights".
func TestEveryKeyInTheCodeExists(t *testing.T) {
	found := 0
	err := filepath.WalkDir("../..", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return err
		}
		source, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		for _, m := range keyUse.FindAllStringSubmatch(string(source), -1) {
			found++
			if _, ok := catalogs[English][m[1]]; !ok {
				t.Errorf("%s asks for message %q, which en.json does not have", name, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 100 {
		t.Errorf("only %d uses of a message found: the search is broken", found)
	}
}

// A line break written twice over ("\\n" in the file) shows as a backslash and
// an n instead of a new line. Found by using fipni show in M6.
func TestNoMessageHasAWrittenOutLineBreak(t *testing.T) {
	for lang, messages := range catalogs {
		for key, message := range messages {
			if strings.Contains(message, `\n`) {
				t.Errorf("%s %q has a written-out \\n", lang, key)
			}
		}
	}
}

// English that cannot be translated: errors made with errors.New or
// fmt.Errorf. Each one left is listed here with why; any other is a test
// failure, so a new error a person may see goes through the message files
// (Err) from the start. Found at M10: about 180 had been written in English.
var englishAllowed = map[string][]string{
	// Cannot happen unless the code itself is wrong.
	"internal/core/approvals.go": {`"request %d: unknown action %q"`},
	"internal/store/todos.go":    {`"unknown to-do state %q"`},
	"internal/backup/backup.go":  {`"unknown kind of backup %q"`},
	"internal/core/secrets.go":   {`"the unlock key saved is not the one made"`},
	// Inside the secrets lock, below anything a person does.
	"internal/secrets/secrets.go": {`"a value must be locked to at least one recipient"`, `"a recipient cannot be read: %w"`,
		`"an identity cannot be read"`, `"the unlocked value is larger than any Fipni keeps"`},
	// The request file between "fipni backup" and the running Fipni, and the
	// running Fipni's answer, which it wrote as text (in English).
	"internal/backup/schedule.go": {`"the request is not a small, ordinary file"`, `"the request could not be read: %w"`,
		`"this Fipni does not know requests of kind %q"`, `errors.New(answer.Error)`},
	// The agents' doors: codes and messages agents read, already translated
	// where a person may read them.
	"internal/mcp/mcp.go": {`"approval_needed: %s %s"`, `errors.New(code + ": "`, `"%s: %s (%v)"`},
	"internal/api/api.go": {`"there is extra text after the JSON"`},
}

var englishError = regexp.MustCompile(`(?:errors\.New|fmt\.Errorf)\(`)

// A finished English sentence given where a message key goes, such as
// invalid(fmt.Sprintf("...")): no message has that key, so it was shown as it
// is, in English. 35 were found by the cleanup review (2026-12-03); none may
// come back, so there is no list of exceptions.
var sentenceAsKey = regexp.MustCompile(`(?:invalid|i18n\.Err)\((?:fmt\.|"[^"]* )`)

func TestNoNewEnglishErrors(t *testing.T) {
	found := 0
	err := filepath.WalkDir("../..", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return err
		}
		source, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		file := strings.TrimPrefix(filepath.ToSlash(name), "../../")
		for number, line := range strings.Split(string(source), "\n") {
			if sentenceAsKey.MatchString(line) {
				t.Errorf("%s:%d: English text where a message key goes; add a message to both files and pass its key:\n%s",
					file, number+1, strings.TrimSpace(line))
			}
			if !englishError.MatchString(line) {
				continue
			}
			found++
			allowed := false
			for _, ok := range englishAllowed[file] {
				allowed = allowed || strings.Contains(line, ok)
			}
			if !allowed {
				t.Errorf("%s:%d: an error in English only; make it with i18n.Err and a message in both files:\n%s",
					file, number+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 15 {
		t.Errorf("only %d English errors found: the search is broken", found)
	}
}

// The Spanish word list (docs/es/glosario.md): one word for each idea. These
// variants were found side by side at M10's review; none may come back, in
// the messages or in the built-in rule packs and templates.
func TestSpanishWordList(t *testing.T) {
	banned := []string{"revisión", "propietario", "freno de emergencia", "tu persona", "modificó fuera",
		"modificado fuera", "elimin", "respaldo", "no se cambió nada", "no se guardó nada", "computadora", "llave",
		"asistente de ia", "reemplaz"}
	texts := map[string]string{}
	for key, message := range catalogs[Spanish] {
		texts["es.json "+key] = message
	}
	for _, folder := range []string{"../../presets/rules/es", "../../presets/templates/es"} {
		files, err := os.ReadDir(folder)
		if err != nil || len(files) < 3 {
			t.Fatalf("%s: %v (%d files)", folder, err, len(files))
		}
		for _, f := range files {
			data, err := os.ReadFile(filepath.Join(folder, f.Name()))
			if err != nil {
				t.Fatal(err)
			}
			texts[folder+"/"+f.Name()] = string(data)
		}
	}
	for where, text := range texts {
		for _, word := range banned {
			if strings.Contains(strings.ToLower(text), word) {
				t.Errorf("%s uses %q: see docs/es/glosario.md", where, word)
			}
		}
	}
}

// The labels at the top of "fipni show" make a column: each value must start
// at the same place, in each language. Spanish was one off until M10.
func TestShowLabelsLineUp(t *testing.T) {
	for _, lang := range []string{English, Spanish} {
		want := -1
		for _, key := range []string{"show_agent", "show_asks", "show_asks_new", "show_reason"} {
			message := catalogs[lang][key]
			at := utf8.RuneCountInString(message[:strings.Index(message, "%")]) // characters, as on screen
			if want == -1 {
				want = at
			}
			if at != want {
				t.Errorf("%s %s: the value starts at %d, the others at %d", lang, key, at, want)
			}
		}
	}
}

// A message in the words of one system stands for one that every system has, or has a name
// of its own in the code. What it says is about that system.
func TestTheWordsOfOneSystem(t *testing.T) {
	const words = "_windows"
	alone := []string{"err_path_windows", "service_agents_windows"} // the code names these whole
	found := 0
	for lang, messages := range catalogs {
		p := New(lang)
		for key, message := range messages {
			base, task := strings.CutSuffix(key, words+"_task")
			base, is := strings.CutSuffix(base, words)
			if !is && !task {
				continue
			}
			found++
			for _, other := range []string{"sudo", "systemctl", "/usr/", "launchd"} {
				if strings.Contains(message, other) {
					t.Errorf("%s: %q says %q", lang, key, other)
				}
			}
			if _, ok := messages[base]; ok == slices.Contains(alone, key) {
				t.Errorf("%s: a message %q is there: %v, and %q", lang, base, ok, key)
			}
			if got := p.Pick(base, words); got != key && !task {
				t.Errorf("%s: %q on Windows is %q", lang, base, got)
			}
			// A person's own Fipni there is a task, and has a few words of its own.
			want := key
			if _, ok := messages[base+words+"_task"]; ok {
				want = base + words + "_task"
			}
			if got := p.Pick(base, words+"_task"); got != want {
				t.Errorf("%s: %q for a task is %q", lang, base, got)
			}
			if got := p.Pick(base, ""); got != base {
				t.Errorf("%s: %q elsewhere is %q", lang, base, got)
			}
		}
		if got := p.Pick("service_up", words); got != "service_up" {
			t.Errorf("%s: a message without words of its own for Windows is %q", lang, got)
		}
	}
	if found < 10 {
		t.Errorf("only %d such messages were found", found)
	}
}
