package test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Fipni makes no network calls except the ones the person turned on (a rule
// of the project). Only these files may open a connection to another program:
// the AI helper, which sends only when ai_url is set (M11), and "fipni join" and
// "fipni connect", which a person runs to reach a Fipni server; and the icon, which asks this
// computer alone whether a Fipni answers. A new one fails
// this test until it is added here on purpose.
var mayCallOut = []string{"internal/ai/ai.go", "internal/cli/agents.go", "internal/cli/connect.go", "internal/tray/fipni.go"}

var callsOut = regexp.MustCompile(`http\.(Client|Get|Post|PostForm|Head|DefaultClient|DefaultTransport|Transport)\b|` +
	`\bnet\.Dial|\btls\.Dial|\.DialContext\(|\bnet\.Resolver\b|\bnet\.Lookup`)

func TestOnlyTheseFilesCallOut(t *testing.T) {
	found := 0
	codeLines(t, func(file string, number int, line string) {
		if callsOut.MatchString(line) {
			found++
			if !slices.Contains(mayCallOut, file) {
				t.Errorf("%s:%d calls out: %s", file, number, line)
			}
		}
	})
	if found < 3 {
		t.Fatalf("found only %d calls: the pattern no longer matches the code", found)
	}
}

// Allowing "fipni run" to hand a secret to programs is a person's step
// ("fipni secrets allow-run"), and only that command may ask for it. Neither
// door for agents, nor the web page, may reach it: only these files name the
// step or write what it saves. A new one fails this test until it is added
// here on purpose.
var mayAllowRun = []string{"internal/cli/secrets.go", "internal/core/runnames.go", "internal/store/secrets.go"}

var allowsRun = regexp.MustCompile(`\bAllowRun\(|\brun_allowed\s*=`)

func TestOnlyThePersonsCommandAllowsASecretForRun(t *testing.T) {
	found := 0
	codeLines(t, func(file string, number int, line string) {
		if allowsRun.MatchString(line) {
			found++
			if !slices.Contains(mayAllowRun, file) {
				t.Errorf("%s:%d allows a secret for fipni run: %s", file, number, line)
			}
		}
	})
	if found < 3 {
		t.Fatalf("found only %d places: the pattern no longer matches the code", found)
	}
}

// codeLines shows see every line of the program's own code that is neither a
// test nor a comment, with its file and its number in that file.
func codeLines(t *testing.T, see func(file string, number int, line string)) {
	t.Helper()
	for _, root := range []string{"../cmd", "../internal", "../presets"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			file := strings.TrimPrefix(filepath.ToSlash(path), "../")
			for i, line := range strings.Split(string(data), "\n") {
				if line = strings.TrimSpace(line); !strings.HasPrefix(line, "//") {
					see(file, i+1, line)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
