package test

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/fipni-app/fipni/internal/config"
	"github.com/fipni-app/fipni/internal/i18n"
)

// Without FIPNI_DOWNLOADS the scripts go to Fipni's own releases, and only encrypted. The
// guides, the README and the scripts themselves all give the same line to type.
func TestTheOneLineToType(t *testing.T) {
	for _, file := range []string{"../README.md", "../docs/es/README.md", "../docs/install.md", "../docs/es/install.md"} {
		text := read(t, file)
		for _, line := range []string{oneLineSh, oneLinePs} {
			if !strings.Contains(text, "\n"+line+"\n") {
				t.Errorf("%s does not have the line: %s", file, line)
			}
		}
	}
	for file, line := range map[string]string{"../scripts/install.sh": oneLineSh, "../scripts/install.ps1": oneLinePs} {
		text := read(t, file)
		if !strings.Contains(text, "\n#   "+line+"\n") {
			t.Errorf("%s does not say how it is run: %s", file, line)
		}
		if !strings.Contains(text, releases+"}\n") && !strings.Contains(text, "$from = '"+releases+"'\n") {
			t.Errorf("%s does not go to %s", file, releases)
		}
	}
}

// The five steps of the guide say how a person sees that each one worked, in the words that
// Fipni and the script really print. What is to be typed is the same in both languages, for
// Windows too; only the text to give to an agent is translated.
func TestTheGuidesStepsSayWhatIsPrinted(t *testing.T) {
	step := regexp.MustCompile(`(?m)^## ([0-9])\. `)
	block := regexp.MustCompile("(?s)```([a-z]+)\n(.*?)```")
	typed := map[string][]string{}
	for lang, file := range map[string]string{"en": "../docs/install.md", "es": "../docs/es/install.md"} {
		text := read(t, file)
		var steps string
		for _, m := range step.FindAllStringSubmatch(text, -1) {
			steps += m[1]
		}
		if steps != "12345" {
			t.Errorf("%s has the steps %q, want 1 to 5", file, steps)
		}
		say, address := i18n.New(lang), config.Default().Listen
		invite, _, _ := strings.Cut(say.T("invite_made", "my-agent", ""), ".")
		checksum := map[string]string{"en": "The checksum is right.", "es": "La suma de comprobación coincide."}[lang]
		if !strings.Contains(read(t, "../scripts/install.sh"), `"`+checksum+" Fipni $version ") {
			t.Errorf("scripts/install.sh does not say %q", checksum)
		}
		for _, words := range []string{checksum, say.T("service_up", address), say.T("service_with_computer"), invite + ".",
			say.T("invite_here"), say.T("connect_works", "http://"+address)} {
			if !strings.Contains(text, "`"+strings.TrimSpace(words)+"`") {
				t.Errorf("%s does not say that this is printed: %s", file, words)
			}
		}
		for _, m := range block.FindAllStringSubmatch(text, -1) {
			if m[1] != "text" {
				typed[lang] = append(typed[lang], m[2])
			}
		}
	}
	if len(typed["en"]) < 15 || !slices.Equal(typed["en"], typed["es"]) {
		t.Errorf("not the same commands in both languages:\n  en %q\n  es %q", typed["en"], typed["es"])
	}
}

// The table of the guide names the files as scripts/release.sh calls them.
func TestTheGuideNamesTheFiles(t *testing.T) {
	for _, file := range []string{"../docs/install.md", "../docs/es/install.md"} {
		for _, name := range archives {
			if !strings.Contains(read(t, file), "`fipni-v0.1.0-"+name+"`") {
				t.Errorf("%s does not name the file fipni-v0.1.0-%s", file, name)
			}
		}
	}
}

// The guide's command for the checksum looks at the file that a person has, whichever it is.
func TestTheGuidesCommandForTheChecksum(t *testing.T) {
	commands := map[string]string{"linux": "sha256sum -c --ignore-missing SHA256SUMS", "darwin": "shasum -a 256 -c --ignore-missing SHA256SUMS"}
	for _, file := range []string{"../docs/install.md", "../docs/es/install.md"} {
		for system, command := range commands {
			if !strings.Contains(read(t, file), "\n"+command+"\n") {
				t.Errorf("%s does not have the command for %s: %s", file, system, command)
			}
		}
	}
	command, ok := commands[runtime.GOOS]
	if !ok {
		t.Skip("on Windows a person compares two numbers")
	}
	files, err := packedOnce()
	if err != nil {
		t.Fatal(err)
	}
	const from = "download/v0.0.9/"
	try := func(name string, data []byte) (string, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), files[from+"SHA256SUMS"], 0o600); err != nil {
			t.Fatal(err)
		}
		if name != "" {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for _, kind := range archives {
		name := "fipni-v0.0.9-" + kind
		data := files[from+name]
		if out, err := try(name, data); err != nil || out != name+": OK\n" {
			t.Errorf("%s: %v, %s", name, err, out)
		}
		if out, err := try(name, append(slices.Clone(data), 0)); err == nil {
			t.Errorf("%s with one byte more: %s", name, out)
		}
	}
	if out, err := try("", nil); err == nil {
		t.Errorf("without a file: %s", out)
	}
}

// Wherever the docs say that there is no release yet, the mark is there that stops a real
// release. Take the mark out together with the words.
func TestNoReleaseYetIsMarked(t *testing.T) {
	english, _ := filepath.Glob("../docs/*.md")
	spanish, _ := filepath.Glob("../docs/es/*.md")
	words := regexp.MustCompile(`(?i)from v0\.1\.0 on|first release|no releases yet|nothing is released yet|a partir de la v0\.1\.0|primera versión`)
	marked := 0
	for _, file := range append(append(english, spanish...), "../README.md", "../SECURITY.md", "../CHANGELOG.md", "../ROADMAP.md") {
		switch filepath.Base(file) {
		case "PLAN.md", "decisions.md", "cleanup-review.md":
			continue // local notes, not in the repository
		}
		text := read(t, file)
		mark := strings.Contains(text, "<!-- until the first release")
		if mark {
			marked++
		}
		if says := words.FindString(strings.ReplaceAll(text, "<!-- until the first release", "")); (says != "") != mark {
			t.Errorf("%s says %q, and has the mark: %v", file, says, mark)
		}
	}
	t.Logf("%d files say that there is no release yet", marked)
}

// The guides in an archive lead to files that are in it too, and so do their pictures.
func TestLinksInAReleaseLeadSomewhere(t *testing.T) {
	list := regexp.MustCompile(`(?m)^beside='([^']*)'$`).FindStringSubmatch(read(t, "../scripts/release.sh"))
	if list == nil {
		t.Fatal("scripts/release.sh has no list of files")
	}
	beside := strings.Fields(list[1])
	english, _ := filepath.Glob("../docs/*.md")
	spanish, _ := filepath.Glob("../docs/es/*.md")
	link := regexp.MustCompile(`\]\(([^)\s#]+)[^)\s]*\)|<(?:a|img|source)\s[^>]*(?:href|src|srcset)="([^"#]+)`)
	pictures := 0
	for _, file := range append(append(english, spanish...), "../README.md", "../CHANGELOG.md", "../SECURITY.md", "../CONTRIBUTING.md", "../ROADMAP.md") {
		switch filepath.Base(file) {
		case "PLAN.md", "decisions.md", "cleanup-review.md":
			continue
		}
		for _, m := range link.FindAllStringSubmatch(read(t, file), -1) {
			m[1] += m[2] // one of the two is empty
			if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "/") || m[1] == "..." {
				continue
			}
			to := path.Join(path.Dir(strings.TrimPrefix(filepath.ToSlash(file), "../")), m[1])
			if strings.HasPrefix(to, "logo/") {
				pictures++
			}
			if !slices.ContainsFunc(beside, func(in string) bool { return to == in || strings.HasPrefix(to, in+"/") }) {
				t.Errorf("%s leads to %s, which is not in a release", file, to)
			}
		}
	}
	if pictures != 4 { // a light and a dark one at the top of each README
		t.Errorf("%d pictures of the logo were looked at, want 4: the search is broken", pictures)
	}
}
