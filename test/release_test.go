package test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/pe"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// smallProject is a folder like this repository, only small: what scripts/release.sh takes
// from it, and next to that, files which must never get into a release.
func smallProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":                  "module github.com/fipni-app/fipni\n\ngo 1.26.0\n",
		"cmd/fipni/main.go":       "package main\n\nimport \"github.com/fipni-app/fipni/internal/cli\"\n\nfunc main() { cli.Say() }\n",
		"cmd/fipni-tray/main.go":  "package main\n\nfunc main() { println(\"the icon\") }\n",
		"internal/cli/version.go": "package cli\n\nvar version string\n\nfunc Say() { println(\"Fipni version\", version) }\n",
		"LICENSE":                 "the license\n", "NOTICES": "the notices\n", "README.md": "# Fipni\n", "CHANGELOG.md": "# Changes\n",
		"ROADMAP.md": "# Plan\n", "CONTRIBUTING.md": "# Help\n", "SECURITY.md": "# Holes\n", "docker-compose.yml": "name: fipni\n",
		"docs/own-user.md": "# A guide\n", "docs/es/own-user.md": "# Una guía\n",
		"logo/wordmark-light.svg": "<svg/>\n", "logo/wordmark-dark.svg": "<svg/>\n", "logo/logo.svg": "<svg/>\n",
		"internal/service/fipni.service": "[Unit]\n", "internal/service/fipni.plist": "<plist/>\n",
		".gitignore": "/data/\n",
	} {
		write(t, filepath.Join(dir, name), text)
	}
	for _, name := range []string{"release.sh", "install.sh", "install.ps1"} {
		write(t, filepath.Join(dir, "scripts", name), read(t, "../scripts/"+name))
	}
	commit(t, dir, "init", "-q")
	commit(t, dir, "add", "-A")
	commit(t, dir, "commit", "-q", "-m", "all")
	// Not committed: a journal, a data folder with a key, and a change to a guide.
	write(t, filepath.Join(dir, "docs/PLAN.md"), "private\n")
	write(t, filepath.Join(dir, "docs/decisions/m1.md"), "private\n")
	write(t, filepath.Join(dir, "data/me.key"), "private\n")
	write(t, filepath.Join(dir, "docs/own-user.md"), "# Not finished: private\n")
	return dir
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.test", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2026-01-02T03:04:05Z")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func release(dir, version, out string) (string, error) {
	cmd := exec.Command("bash", filepath.Join(dir, "scripts", "release.sh"), version, out)
	text, err := cmd.CombinedOutput()
	return string(text), err
}

// packed is a file in an archive.
type packed struct {
	mode os.FileMode
	data []byte
}

func unpack(t *testing.T, name string) map[string]packed {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]packed{}
	if strings.HasSuffix(name, ".zip") {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			text, _ := io.ReadAll(r)
			files[f.Name] = packed{f.Mode().Perm(), text}
		}
		return files
	}
	g, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for r := tar.NewReader(g); ; {
		h, err := r.Next()
		if err == io.EOF {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			t.Errorf("%s: %s belongs to %d:%d %q, the account that built it", name, h.Name, h.Uid, h.Gid, h.Uname)
		}
		if h.Typeflag == tar.TypeReg {
			text, _ := io.ReadAll(r)
			files[h.Name] = packed{os.FileMode(h.Mode).Perm(), text}
		}
	}
}

// What a release is made of: an archive for each kind of computer, with the right program,
// the licenses and the guides, and nothing that Git does not know.
func TestReleaseFiles(t *testing.T) {
	needsLinux(t)
	const version = "v0.0.0-test"
	project, out := smallProject(t), filepath.Join(t.TempDir(), "out")
	if text, err := release(project, version, out); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	want := []string{"SHA256SUMS", "install.ps1", "install.sh"}
	for _, name := range archives {
		want = append(want, "fipni-"+version+"-"+name)
	}
	slices.Sort(want)
	if got := names(t, out); !slices.Equal(got, want) {
		t.Fatalf("the files are %q, want %q", got, want)
	}

	// The list has every other file, in the form that the install scripts read.
	sums := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(read(t, filepath.Join(out, "SHA256SUMS"))), "\n") {
		sum, name, _ := strings.Cut(line, "  ")
		sums[name] = sum
	}
	for _, name := range want {
		if name != "SHA256SUMS" && sums[name] != fmt.Sprintf("%x", sha256.Sum256([]byte(read(t, filepath.Join(out, name))))) {
			t.Errorf("the list has %q for %s", sums[name], name)
		}
	}
	if len(sums) != len(want)-1 {
		t.Errorf("the list has %d lines, want %d", len(sums), len(want)-1)
	}

	for _, name := range archives {
		system, _, _ := strings.Cut(name, ".")
		goos, goarch, _ := strings.Cut(strings.Replace(system, "macos", "darwin", 1), "-")
		program, icon := map[bool]string{true: "fipni.exe", false: "fipni"}[goos == "windows"], map[string]string{"linux": "fipni-tray", "windows": "fipni-tray.exe"}[goos]
		files := unpack(t, filepath.Join(out, "fipni-"+version+"-"+name))
		var got []string
		for file, f := range files {
			inside, ok := strings.CutPrefix(file, "fipni-"+version+"/")
			if !ok {
				t.Errorf("%s: %s is not in the folder fipni-%s", name, file, version)
			}
			got = append(got, inside)
			if want := map[bool]os.FileMode{true: 0o755, false: 0o644}[inside == program || inside == icon]; f.mode != want && goos != "windows" {
				t.Errorf("%s: %s has the rights %o, want %o", name, inside, f.mode, want)
			}
			if bytes.Contains(f.data, []byte("private")) {
				t.Errorf("%s: %s has something in it that was not committed", name, inside)
			}
		}
		slices.Sort(got)
		inside := []string{"CHANGELOG.md", "CONTRIBUTING.md", "LICENSE", "NOTICES", "README.md", "ROADMAP.md", "SECURITY.md", "docker-compose.yml", "docs/es/own-user.md", "docs/own-user.md",
			"internal/service/fipni.plist", "internal/service/fipni.service", "logo/wordmark-dark.svg", "logo/wordmark-light.svg", program}
		if icon != "" {
			inside = append(inside, icon)
		}
		slices.Sort(inside)
		if !slices.Equal(got, inside) {
			t.Errorf("%s has %q, want %q", name, got, inside)
		}
		if goos == "windows" {
			// A program for the desktop has no black window. One for a terminal needs it.
			for name, want := range map[string]uint16{program: pe.IMAGE_SUBSYSTEM_WINDOWS_CUI, icon: pe.IMAGE_SUBSYSTEM_WINDOWS_GUI} {
				f, err := pe.NewFile(bytes.NewReader(files["fipni-"+version+"/"+name].data))
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if got := f.OptionalHeader.(*pe.OptionalHeader64).Subsystem; got != want {
					t.Errorf("%s is a program of the kind %d, want %d", name, got, want)
				}
			}
		}
		binary := files["fipni-"+version+"/"+program].data
		info, err := buildinfo.Read(bytes.NewReader(binary))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		settings := map[string]string{}
		for _, s := range info.Settings {
			settings[s.Key] = s.Value
		}
		if settings["GOOS"] != goos || settings["GOARCH"] != goarch || settings["CGO_ENABLED"] != "0" || settings["-trimpath"] != "true" {
			t.Errorf("%s: its program is built with %v", name, settings)
		}
		if !bytes.Contains(binary, []byte(version)) || bytes.Contains(binary, []byte(project)) {
			t.Errorf("%s: its program has no version, or names a folder of this computer", name)
		}
	}

	// The same commit gives the same bytes, whenever and wherever it is built.
	again := filepath.Join(t.TempDir(), "again")
	if text, err := release(project, version, again); err != nil {
		t.Fatalf("again: %v\n%s", err, text)
	}
	if a, b := read(t, filepath.Join(out, "SHA256SUMS")), read(t, filepath.Join(again, "SHA256SUMS")); a != b {
		t.Errorf("built twice, the files differ:\n%s\n%s", a, b)
	}
}

func needsLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("releases are built on Linux")
	}
	for _, tool := range []string{"git", "zip"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("this test needs %s: %v", tool, err)
		}
	}
}

// A real release must not say that there is none yet. A rehearsal may, and a trial.
func TestReleaseRefuses(t *testing.T) {
	needsLinux(t)
	project, dir := smallProject(t), t.TempDir()
	for _, version := range []string{"", "0.1.0", "v0.1", "v0.1.0/x", "v0.1.0 -X", "v0.1.0-", "latest", "v1.2.3-RC1", "v0.1.0-rc.1/x", "v0.1.0-rc.1 x"} {
		if text, err := release(project, version, filepath.Join(dir, "a")); err == nil || !strings.Contains(text, "Usage: scripts/release.sh") {
			t.Errorf("version %q: %v\n%s", version, err, text)
		}
	}
	write(t, filepath.Join(dir, "there", "mine"), "mine")
	if text, err := release(project, "v0.1.0", filepath.Join(dir, "there")); err == nil {
		t.Errorf("into a folder that is there: %s", text)
	}
	write(t, filepath.Join(project, "docs/own-user.md"), "# A guide\n\nNothing is released yet. <!-- until the first release -->\n")
	commit(t, project, "commit", "-q", "-a", "-m", "not yet")
	if text, err := release(project, "v0.1.0", filepath.Join(dir, "a")); err == nil || !strings.Contains(text, "./docs/own-user.md") || strings.Contains(text, "es/own-user.md") {
		t.Errorf("a guide says that there is no release yet: %v\n%s", err, text)
	}
	if got := names(t, dir); !slices.Equal(got, []string{"there"}) {
		t.Errorf("left behind: %q", got)
	}
	if text, err := release(project, "v0.1.0-rc.1", filepath.Join(dir, "rehearsal")); err != nil {
		t.Errorf("a rehearsal: %v\n%s", err, text)
	}
}

// Every list of the systems that Fipni is built for has the same ones, so that each program
// that is given to people was checked, and its libraries are in NOTICES.
func TestTheSystemsAreTheSameEverywhere(t *testing.T) {
	system := regexp.MustCompile(`\b(?:linux|darwin|windows)/(?:amd64|arm64|arm|386)\b`)
	want := []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64"}
	for _, file := range []string{"../scripts/release.sh", "../scripts/check.sh", "../scripts/notices.sh", "notices_test.go"} {
		got := system.FindAllString(read(t, file), -1)
		slices.Sort(got)
		if got = slices.Compact(got); !slices.Equal(got, want) {
			t.Errorf("%s has %q, want %q", file, got, want)
		}
	}
}
