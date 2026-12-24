package test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/service"
)

// scripts/install.sh and scripts/install.ps1, run by the real one-line command of the
// guide. A small server of this test plays GitHub's releases: the same addresses, with
// archives that hold a small program in Fipni's place. Whoever changes one of the two
// scripts changes the other: the same cases go through both.

const (
	oneLineSh = "curl --proto '=https' -fsSL https://github.com/fipni-app/fipni/releases/latest/download/install.sh | sh"
	oneLinePs = "irm https://github.com/fipni-app/fipni/releases/latest/download/install.ps1 | iex"
	releases  = "https://github.com/fipni-app/fipni/releases"
)

// The systems of a release, as the archives are called.
var archives = []string{"linux-amd64.tar.gz", "linux-arm64.tar.gz", "macos-arm64.tar.gz", "macos-amd64.tar.gz", "windows-amd64.zip"}

// standIn is a program that says which version it is, by the folder it is in. STAND_IN has it
// say another one, or "nothing" at all, or the right one and then end with an error ("fails").
var standIn = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "fipni-stand-in-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	source := `package main
import ("fmt"; "os"; "path/filepath"; "strings")
func main() {
	file, _ := os.Executable()
	version := strings.TrimPrefix(filepath.Base(filepath.Dir(file)), "fipni-")
	other := os.Getenv("STAND_IN")
	if other == "nothing" { os.Exit(1) }
	if other != "" && other != "fails" { version = other }
	fmt.Println("Fipni version", version)
	if other == "fails" { os.Exit(3) }
}`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0o600); err != nil {
		return nil, err
	}
	name := filepath.Join(dir, "fipni.exe")
	if out, err := exec.Command("go", "build", "-o", name, filepath.Join(dir, "main.go")).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%v: %s", err, out)
	}
	return os.ReadFile(name)
})

// downloads is what the server has, by the path of the address: "download/v0.0.9/SHA256SUMS".
type downloads struct {
	mu    sync.Mutex
	files map[string][]byte
	leads map[string]string // the paths that lead to another address, and to which
	asked []string
	url   string
	wait  chan struct{} // when it is there, an archive never comes to an end
}

// packedOnce are the files of two versions, of which v0.0.9 is the newest. They are packed once,
// as that takes the longest by far. Whoever changes one works on a copy.
var packedOnce = sync.OnceValues(func() (map[string][]byte, error) {
	program, err := standIn()
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, version := range []string{"v0.0.8", "v0.0.9"} {
		var sums strings.Builder
		for _, name := range archives {
			archive := "fipni-" + version + "-" + name
			data, err := pack("fipni-"+version, name, program)
			if err != nil {
				return nil, err
			}
			files["download/"+version+"/"+archive] = data
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), archive)
		}
		for _, name := range []string{"install.sh", "install.ps1"} {
			script, err := os.ReadFile("../scripts/" + name)
			if err != nil {
				return nil, err
			}
			files["download/"+version+"/"+name] = script
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(script), name)
		}
		files["download/"+version+"/SHA256SUMS"] = []byte(sums.String())
	}
	for _, name := range []string{"install.sh", "install.ps1", "SHA256SUMS"} {
		files["latest/download/"+name] = files["download/v0.0.9/"+name]
	}
	return files, nil
})

// published is a server with those files, for one test alone.
func published(t *testing.T) *downloads {
	t.Helper()
	files, err := packedOnce()
	if err != nil {
		t.Fatal(err)
	}
	d := &downloads{files: maps.Clone(files)}
	server := httptest.NewServer(d)
	t.Cleanup(server.Close)
	d.url = server.URL
	return d
}

func (d *downloads) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	d.mu.Lock()
	data, ok := d.files[path]
	to := d.leads[path]
	d.asked = append(d.asked, path)
	wait := d.wait
	d.mu.Unlock()
	if to != "" {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream") // as GitHub says of every file
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	if wait != nil && strings.Contains(path, "/fipni-") {
		w.Write(data[:len(data)/2])
		w.(http.Flusher).Flush()
		select {
		case wait <- struct{}{}:
		case <-r.Context().Done():
		}
		<-r.Context().Done()
		return
	}
	w.Write(data)
}

// fetched is what was asked for, besides the script itself.
func (d *downloads) fetched() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(d.asked), func(p string) bool { return strings.Contains(p, "/install.") })
}

func pack(folder, name string, program []byte) ([]byte, error) {
	var out bytes.Buffer
	files := []struct {
		name string
		mode os.FileMode
		data []byte
	}{{"fipni", 0o755, program}, {"docs/own-user.md", 0o644, []byte("# A guide\n")}}
	if strings.HasSuffix(name, ".zip") {
		z := zip.NewWriter(&out)
		files[0].name = "fipni.exe"
		for _, f := range files {
			h := &zip.FileHeader{Name: folder + "/" + f.name, Method: zip.Deflate}
			h.SetMode(f.mode)
			w, err := z.CreateHeader(h)
			if err != nil {
				return nil, err
			}
			w.Write(f.data)
		}
		if err := z.Close(); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	g := gzip.NewWriter(&out)
	z := tar.NewWriter(g)
	for _, f := range files {
		if err := z.WriteHeader(&tar.Header{Name: folder + "/" + f.name, Mode: int64(f.mode), Size: int64(len(f.data))}); err != nil {
			return nil, err
		}
		z.Write(f.data)
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	if err := g.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// installer is one shell that runs one of the two scripts.
type installer struct {
	shell   string
	archive string // the kind of archive that it should take here
	script  string
	command func(line string) *exec.Cmd
}

// installers are the shells of this computer. On Windows both PowerShells must be there,
// and elsewhere sh, so that this never tests nothing without a word.
func installers(t *testing.T) []installer {
	t.Helper()
	var found []installer
	if runtime.GOOS != "windows" {
		for _, tool := range []string{"sh", "curl"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Fatalf("this test needs %s: %v", tool, err)
			}
		}
		system := map[string]string{"linux": "linux", "darwin": "macos"}[runtime.GOOS]
		found = append(found, installer{"sh", system + "-" + runtime.GOARCH + ".tar.gz", "install.sh",
			func(line string) *exec.Cmd { return exec.Command("sh", "-c", line) }})
	}
	for _, shell := range []string{"powershell", "pwsh"} {
		if _, err := exec.LookPath(shell); err != nil || wine() {
			if runtime.GOOS == "windows" && !wine() {
				t.Fatalf("this test needs %s: %v", shell, err)
			}
			continue
		}
		found = append(found, installer{shell, "windows-amd64.zip", "install.ps1",
			func(line string) *exec.Cmd {
				return exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", line)
			}})
	}
	return found
}

// line is what the guide says to type, with this test's server in GitHub's place.
func (i installer) line(d *downloads) string {
	line := oneLineSh
	if i.script == "install.ps1" {
		line = oneLinePs
	}
	// The server here is this computer itself, without encryption.
	return strings.Replace(strings.Replace(line, releases, d.url, 1), "'=https'", "'=http'", 1)
}

// run types a line in a folder, with some variables, and gives what came out.
func (i installer) run(t *testing.T, d *downloads, dir, line string, env ...string) (string, error) {
	t.Helper()
	cmd := i.command(line)
	cmd.Dir = dir
	cmd.Env = append(clean(), "FIPNI_DOWNLOADS="+d.url, "FIPNI_LANG=en")
	if i.script == "install.ps1" && runtime.GOOS != "windows" { // PowerShell on Linux plays Windows
		cmd.Env = append(cmd.Env, "OS=Windows_NT", "PROCESSOR_ARCHITECTURE=AMD64")
	}
	// PowerShells that start side by side damage a file that they share, and one of the next then
	// dies at its start, often without a word (github.com/dotnet/runtime/issues/121977). With this,
	// none of them reads or writes that file.
	cmd.Env = append(cmd.Env, "DOTNET_MultiCoreJitMinNumCpus=65535")
	cmd.Env = append(cmd.Env, env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(time.Minute, func() { cmd.Process.Kill() })
	defer timer.Stop()
	err := cmd.Wait()
	return out.String(), err
}

// clean is this computer's environment without what would change the answers. A PowerShell 7
// that started these tests has a path to modules of its own, which 5.1 cannot use; without it,
// each finds its own, as in a person's window.
func clean() []string {
	return slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(strings.ToUpper(v), "=")
		return strings.HasPrefix(name, "FIPNI_") || strings.HasPrefix(name, "LC_") || name == "LANG" || name == "PSMODULEPATH" || strings.HasSuffix(name, "_PROXY")
	})
}

// flat takes out all white space, and the colours: PowerShell breaks an error into lines, puts
// a bar in front of each, and 5.1 does it in the middle of a word.
func flat(text string) string {
	for {
		start := strings.Index(text, "\x1b[")
		if start < 0 {
			break
		}
		end := strings.IndexByte(text[start:], 'm')
		if end < 0 {
			break
		}
		text = text[:start] + text[start+end+1:]
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(text, " | ", " ")), "")
}

// says is whether a text is there, however its lines are broken.
func says(out, want string) bool { return strings.Contains(flat(out), flat(want)) }

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, e := range entries {
		found = append(found, e.Name())
	}
	return found
}

func TestInstallScripts(t *testing.T) {
	d := published(t)
	for _, i := range installers(t) {
		for _, c := range []struct {
			name, folder string
			env, says    []string
			version      string
		}{
			{"the newest", "plain", nil, []string{"The checksum is right. Fipni v0.0.9 is in ", "Nothing is installed yet."}, "v0.0.9"},
			{"another version", "plain", []string{"FIPNI_VERSION=v0.0.8"}, []string{"The checksum is right. Fipni v0.0.8 is in "}, "v0.0.8"},
			{"in Spanish", "plain", []string{"FIPNI_LANG=es"}, []string{"La suma de comprobación coincide. Fipni v0.0.9 está en ", "docs/es/own-user.md"}, "v0.0.9"},
			{"a system in Spanish", "plain", []string{"FIPNI_LANG=", "LANG=es_ES.UTF-8"}, []string{"La suma de comprobación coincide."}, "v0.0.9"},
			{"a folder with an odd name", "it's a [folder] $x", nil, []string{"The checksum is right."}, "v0.0.9"},
			// PowerShell takes each of these four for an apostrophe as well.
			{"a folder with curly apostrophes", "Sam\u2019s \u2018new\u201b \u201adownloads; x", nil, []string{"The checksum is right."}, "v0.0.9"},
		} {
			t.Run(i.shell+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				dir := filepath.Join(t.TempDir(), c.folder)
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				line := i.line(d)
				if i.script == "install.ps1" {
					// As a person goes there. A 5.1 that is started in a folder with [ ] in its name
					// takes that for a pattern, finds nothing, and opens in its own folder, which
					// is one of Windows'. PowerShell 7 does not.
					line = "cd -LiteralPath " + service.PowerShell(dir) + "; " + line
					if strings.Contains(c.folder, "\u2019") { // the console's old alphabet lacks these
						line = "[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false; " + line
					}
				}
				out, err := i.run(t, d, dir, line, c.env...)
				if err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
				folder := "fipni-" + c.version
				wanted := append(slices.Clone(c.says), folder)
				if i.shell == "sh" {
					sudo := "sudo "
					if os.Geteuid() == 0 { // the administrator may have no sudo, and needs none
						sudo = ""
					}
					wanted = append(wanted, "cd "+folder+" "+sudo+"./fipni service install")
				} else {
					wanted = append(wanted, `cd -LiteralPath '`, `.\fipni.exe service install`)
				}
				text := strings.NewReplacer(`docs\`, "docs/", `es\`, "es/").Replace(out)
				if runtime.GOOS == "windows" && c.name != "the newest" { // the console's old alphabet: not the script's doing
					wanted = slices.DeleteFunc(wanted, func(s string) bool { return strings.ContainsAny(s, "óá") })
				}
				// At the beginning, and again as the last thing.
				loud := "ATTENTION: this does NOT come from GitHub, but from " + d.url
				if strings.Contains(c.name, "Spanish") {
					loud = "NO viene de GitHub, sino de " + d.url
				}
				if n := strings.Count(flat(text), flat(loud)); n != 2 {
					t.Errorf("it says %d times that this is not from GitHub:\n%s", n, out)
				}
				for _, want := range wanted {
					if !says(text, want) {
						t.Errorf("it does not say %q:\n%s", want, out)
					}
				}
				if got := names(t, dir); !slices.Equal(got, []string{folder}) {
					t.Errorf("in the folder: %q, want only %s", got, folder)
				}
				if _, err := os.Stat(filepath.Join(dir, folder, "docs", "own-user.md")); err != nil {
					t.Error(err)
				}
				// The printed command, up to the word "service": the program is where it says.
				if i.shell == "sh" {
					out, err = i.run(t, d, dir, "cd "+folder+" && ./fipni")
				} else {
					_, rest, _ := strings.Cut(out, "  cd -LiteralPath '")
					line, _, _ := strings.Cut(rest, "\n")
					out, err = i.run(t, d, t.TempDir(), "cd -LiteralPath '"+strings.TrimSpace(line)+"; ./fipni.exe")
				}
				if err != nil || !strings.Contains(out, "Fipni version "+c.version) {
					t.Errorf("the printed command: %v\n%s", err, out)
				}
			})
		}
	}
}

// Whatever is wrong, the scripts say so, end with an error, and leave the folder as it was.
func TestInstallScriptsRefuse(t *testing.T) {
	const list, archive = "latest/download/SHA256SUMS", "download/v0.0.9/fipni-v0.0.9-"
	type refusal struct {
		name    string
		change  func(d *downloads, own string) // what is wrong on the server; own is the archive's kind
		env     []string
		before  func(t *testing.T, dir string)
		says    string
		fetches int // how many files it may ask for before it stops
	}
	line := func(d *downloads, own string) string {
		for _, line := range strings.SplitAfter(string(d.files[list]), "\n") {
			if strings.HasSuffix(line, own+"\n") {
				return line
			}
		}
		panic("no line for " + own)
	}
	replace := func(with func(line string) string) func(d *downloads, own string) {
		return func(d *downloads, own string) {
			old := line(d, own)
			d.files[list] = []byte(strings.Replace(string(d.files[list]), old, with(old), 1))
		}
	}
	const noLine = "The list of checksums has no single line for this computer"
	const onlyHere = "FIPNI_DOWNLOADS is only for trying a release from this computer itself, like http://127.0.0.1:8000."
	cases := []refusal{
		{name: "one byte was changed", says: "THE CHECKSUM IS WRONG.", fetches: 2, change: func(d *downloads, own string) {
			data := slices.Clone(d.files[archive+own])
			data[len(data)/2] ^= 1
			d.files[archive+own] = data
		}},
		{name: "only half of it", says: "THE CHECKSUM IS WRONG.", fetches: 2, change: func(d *downloads, own string) {
			d.files[archive+own] = d.files[archive+own][:len(d.files[archive+own])/2]
		}},
		{name: "the older version under the newer name", says: "THE CHECKSUM IS WRONG.", fetches: 2, change: func(d *downloads, own string) {
			d.files[archive+own] = d.files["download/v0.0.8/fipni-v0.0.8-"+own]
		}},
		{name: "in Spanish", says: "LA SUMA DE COMPROBACI", env: []string{"FIPNI_LANG=es"}, fetches: 2, change: func(d *downloads, own string) {
			d.files[archive+own] = []byte("something else")
		}},
		{name: "no line for this computer", says: noLine, fetches: 1, change: replace(func(string) string { return "" })},
		{name: "two lines for it", says: noLine, fetches: 1, change: replace(func(l string) string { return l + strings.Repeat("0", 64) + l[64:] })},
		{name: "a checksum that is too short", says: noLine, fetches: 1, change: replace(func(l string) string { return l[1:] })},
		{name: "a name with a folder in it", says: noLine, fetches: 1, change: replace(func(l string) string { return strings.Replace(l, "v0.0.9", "v0.0.9/../x", 1) })},
		{name: "a web page in place of the list", says: noLine, fetches: 1, change: func(d *downloads, _ string) { d.files[list] = []byte("<html>Sign in</html>\n") }},
		{name: "an empty list", says: noLine, fetches: 1, change: func(d *downloads, _ string) { d.files[list] = nil }},
		{name: "no list", says: "The download did not work:", fetches: 1, change: func(d *downloads, _ string) { delete(d.files, list) }},
		{name: "no archive", says: "The download did not work:", fetches: 2, change: func(d *downloads, own string) { delete(d.files, archive+own) }},
		{name: "a version that is not there", says: "The download did not work:", fetches: 1, env: []string{"FIPNI_VERSION=v9.9.9"}},
		{name: "the list of another version", says: "The list of checksums is for v0.0.9, not for v0.0.8", fetches: 1, env: []string{"FIPNI_VERSION=v0.0.8"},
			change: func(d *downloads, _ string) { d.files["download/v0.0.8/SHA256SUMS"] = d.files[list] }},
		{name: "a version without v", says: "FIPNI_VERSION must be like v0.1.0.", env: []string{"FIPNI_VERSION=0.0.9"}},
		{name: "a version that leads elsewhere", says: "FIPNI_VERSION must be like v0.1.0.", env: []string{"FIPNI_VERSION=v0/../../x"}},
		{name: "a version with a space", says: "FIPNI_VERSION must be like v0.1.0.", env: []string{"FIPNI_VERSION=v0.0.9 x"}},
		{name: "another computer", says: onlyHere, env: []string{"FIPNI_DOWNLOADS=https://localhost:1/x"}},
		{name: "another name for this one", says: onlyHere, env: []string{"FIPNI_DOWNLOADS=http://localhost:1/x"}},
		{name: "a name that only looks like this computer", says: onlyHere, env: []string{"FIPNI_DOWNLOADS=http://127.0.0.1.example.test/x"}},
		{name: "this computer as somebody's name", says: onlyHere, env: []string{"FIPNI_DOWNLOADS=http://127.0.0.1:1@localhost:1/x"}},
		{name: "this computer without a number", says: onlyHere, env: []string{"FIPNI_DOWNLOADS=http://127.0.0.1:/x"}},
		{name: "only a number", says: onlyHere, env: []string{"FIPNI_DOWNLOADS=80"}},
		{name: "a file of this computer", says: onlyHere, env: []string{"FIPNI_DOWNLOADS=file:///tmp"}},
		{name: "a program that does not start", says: "this Fipni does not start on this computer. Nothing was kept.", env: []string{"STAND_IN=nothing"}, fetches: 2},
		{name: "a program that ends with an error", says: "this Fipni does not start on this computer. Nothing was kept.", env: []string{"STAND_IN=fails"}, fetches: 2},
		{name: "a program that says another version", says: "this Fipni does not start on this computer. Nothing was kept.", env: []string{"STAND_IN=v0.0.99"}, fetches: 2},
		{name: "the folder is there", says: "fipni-v0.0.9 is here already", fetches: 1, before: func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, "fipni-v0.0.9"), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a file has its name", says: "fipni-v0.0.9 is here already", fetches: 1, before: func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "fipni-v0.0.9"), []byte("mine"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, i := range installers(t) {
		own := cases
		if i.shell == "sh" {
			own = append(slices.Clone(own), refusal{name: "a link that leads nowhere has its name", says: "fipni-v0.0.9 is here already", fetches: 1, before: func(t *testing.T, dir string) {
				if err := os.Symlink("nowhere", filepath.Join(dir, "fipni-v0.0.9")); err != nil {
					t.Fatal(err)
				}
			}})
		}
		for _, c := range own {
			t.Run(i.shell+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				d, dir := published(t), t.TempDir()
				if c.change != nil {
					d.mu.Lock() // the server runs already
					c.change(d, i.archive)
					d.mu.Unlock()
				}
				if c.before != nil {
					c.before(t, dir)
				}
				before := names(t, dir)
				out, err := i.run(t, d, dir, i.line(d), c.env...)
				if err == nil {
					t.Errorf("it ended without an error:\n%s", out)
				}
				if !says(out, c.says) {
					t.Errorf("it does not say %q (%v):\n%s", c.says, err, out)
				}
				if got := names(t, dir); !slices.Equal(got, before) {
					t.Errorf("in the folder: %q, and before: %q", got, before)
				}
				if got := d.fetched(); len(got) != c.fetches {
					t.Errorf("it asked for %q, want %d files", got, c.fetches)
				}
			})
		}
	}
}

// GitHub leads from one address to another. The scripts follow that, but never from one with
// encryption to one without. Here it is the other way round, as this test's server has none:
// what counts is that the kind of address stays the same.
func TestInstallScriptsAreLedOn(t *testing.T) {
	const list, archive = "download/v0.0.9/SHA256SUMS", "download/v0.0.9/fipni-v0.0.9-"
	for _, i := range installers(t) {
		for _, c := range []struct {
			name  string
			leads func(d *downloads) map[string]string
			asks  []string
			ok    bool
			why   map[string]string // what each script says of it: the first is curl's own words
		}{
			{"to another path and to a whole address", func(d *downloads) map[string]string {
				return map[string]string{"latest/download/SHA256SUMS": "/" + list, archive + i.archive: d.url + "/elsewhere"}
			}, []string{"latest/download/SHA256SUMS", list, archive + i.archive, "elsewhere"}, true, nil},
			{"to another kind of address", func(d *downloads) map[string]string {
				return map[string]string{archive + i.archive: strings.Replace(d.url, "http:", "https:", 1) + "/elsewhere"}
			}, []string{"latest/download/SHA256SUMS", archive + i.archive}, false, map[string]string{"install.sh": "https", "install.ps1": "it leads to another kind of address: https://127.0.0.1:"}},
			{"to a file of this computer", func(d *downloads) map[string]string {
				return map[string]string{archive + i.archive: "file:///etc/hostname"}
			}, []string{"latest/download/SHA256SUMS", archive + i.archive}, false, map[string]string{"install.sh": "file", "install.ps1": "it leads to another kind of address: file:///etc/hostname"}},
			{"in a circle", func(d *downloads) map[string]string {
				return map[string]string{"latest/download/SHA256SUMS": "/latest/download/SHA256SUMS"}
			}, nil, false, map[string]string{"install.sh": "redirects", "install.ps1": "it leads on and on"}},
		} {
			t.Run(i.shell+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				d, dir := published(t), t.TempDir()
				d.mu.Lock() // the server runs already
				d.leads, d.files["elsewhere"] = c.leads(d), d.files[archive+i.archive]
				d.mu.Unlock()
				out, err := i.run(t, d, dir, i.line(d))
				if (err == nil) != c.ok || says(out, "The checksum is right.") != c.ok || says(out, "The download did not work:") == c.ok {
					t.Errorf("%v\n%s", err, out)
				}
				if !says(out, c.why[i.script]) {
					t.Errorf("it does not say %q:\n%s", c.why[i.script], out)
				}
				if made := names(t, dir); (len(made) == 1) != c.ok {
					t.Errorf("in the folder: %q", made)
				}
				if got := d.fetched(); c.asks != nil && !slices.Equal(got, c.asks) || len(got) > 60 {
					t.Errorf("it asked for %q, want %q", got, c.asks)
				}
			})
		}
	}
}

// A script that arrived only in part does nothing at all: not a file, not a request.
func TestInstallScriptsCutShort(t *testing.T) {
	for _, i := range installers(t) {
		t.Run(i.shell, func(t *testing.T) {
			t.Parallel()
			d, dir, parts := published(t), t.TempDir(), t.TempDir()
			script := strings.TrimSpace(read(t, "../scripts/"+i.script))
			n := 0
			for end := range len(script) {
				if end == 0 || script[end] == '\n' || end%97 == 0 || end > len(script)-4 {
					n++
					if err := os.WriteFile(filepath.Join(parts, fmt.Sprintf("%04d", n)), []byte(script[:end]), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			line := `for f in "$PARTS"/*; do sh <"$f" >/dev/null 2>&1; done`
			if i.script == "install.ps1" {
				line = `Get-ChildItem $env:PARTS | ForEach-Object { try { [IO.File]::ReadAllText($_.FullName) | iex } catch { } }`
			}
			if out, err := i.run(t, d, dir, line+"; echo 'went through'", "PARTS="+parts); err != nil || !strings.Contains(out, "went through") {
				t.Fatalf("%v\n%s", err, out)
			}
			if got, made := d.fetched(), names(t, dir); n < 150 || len(got) > 0 || len(made) > 0 {
				t.Errorf("of %d parts, some asked for %q or made %q", n, got, made)
			}
			// And the whole of it, given in the same way, works: so the parts were really run.
			whole := `sh <"$PARTS/whole"`
			if i.script == "install.ps1" {
				whole = `[IO.File]::ReadAllText("$env:PARTS/whole") | iex`
			}
			if err := os.WriteFile(filepath.Join(parts, "whole"), []byte(script), 0o600); err != nil {
				t.Fatal(err)
			}
			if out, err := i.run(t, d, dir, whole, "PARTS="+parts); err != nil || !slices.Equal(names(t, dir), []string{"fipni-v0.0.9"}) {
				t.Errorf("the whole script: %v\n%s", err, out)
			}
		})
	}
}

// What only sh is asked: other computers, played by programs of their names that come first.
func TestInstallScriptOnOtherComputers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is for Linux and Macs")
	}
	i := installers(t)[0]
	fake := func(t *testing.T, programs map[string]string) string {
		dir := t.TempDir()
		for name, body := range programs {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	uname := func(system, processor string) string {
		return `if [ "$1" = -s ]; then echo ` + system + `; else echo ` + processor + `; fi`
	}
	for _, c := range []struct {
		name     string
		programs map[string]string
		takes    string // the archive, or nothing when it refuses
		says     string
	}{
		{"Intel", map[string]string{"uname": uname("Linux", "x86_64")}, "linux-amd64.tar.gz", "(linux-amd64)"},
		{"ARM", map[string]string{"uname": uname("Linux", "aarch64")}, "linux-arm64.tar.gz", "(linux-arm64)"},
		{"Mac with Apple silicon", map[string]string{"uname": uname("Darwin", "arm64"), "sysctl": "echo 1"}, "macos-arm64.tar.gz", "(macos-arm64)"},
		{"the same, in a window for Intel programs", map[string]string{"uname": uname("Darwin", "x86_64"), "sysctl": "echo 1"}, "macos-arm64.tar.gz", "(macos-arm64)"},
		{"Mac with Intel", map[string]string{"uname": uname("Darwin", "x86_64"), "sysctl": "echo 'unknown oid' >&2; exit 1"}, "macos-amd64.tar.gz", "(macos-amd64)"},
		{"32-bit ARM", map[string]string{"uname": uname("Linux", "armv7l")}, "", "no ready-made Fipni for this processor (armv7l)"},
		{"Windows with a Unix shell", map[string]string{"uname": uname("MINGW64_NT-10.0", "x86_64")}, "", "This script is for Linux and Macs."},
		{"FreeBSD", map[string]string{"uname": uname("FreeBSD", "amd64")}, "", "This script is for Linux and Macs."},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d, dir := published(t), t.TempDir()
			out, err := i.run(t, d, dir, i.line(d), "PATH="+fake(t, c.programs)+":"+os.Getenv("PATH"))
			if (err == nil) != (c.takes != "") || !strings.Contains(out, c.says) {
				t.Errorf("%v; want %q in\n%s", err, c.says, out)
			}
			var want []string
			if c.takes != "" {
				want = []string{"latest/download/SHA256SUMS", "download/v0.0.9/fipni-v0.0.9-" + c.takes}
			}
			if got := d.fetched(); !slices.Equal(got, want) {
				t.Errorf("it asked for %q, want %q", got, want)
			}
		})
	}

	t.Run("without a program for checksums", func(t *testing.T) {
		t.Parallel()
		tools := t.TempDir()
		for _, tool := range []string{"sh", "curl", "tar", "gzip", "uname", "id", "mktemp", "rm", "mv", "grep", "wc", "tr", "env", "cat"} {
			if path, err := exec.LookPath(tool); err == nil {
				if err := os.Symlink(path, filepath.Join(tools, tool)); err != nil {
					t.Fatal(err)
				}
			}
		}
		d, dir := published(t), t.TempDir()
		out, err := i.run(t, d, dir, i.line(d), "PATH="+tools)
		if err == nil || !strings.Contains(out, "no program to check the download with") || len(d.fetched()) > 0 || len(names(t, dir)) > 0 {
			t.Errorf("%v, asked for %q, made %q\n%s", err, d.fetched(), names(t, dir), out)
		}
	})

	t.Run("as the administrator, without sudo in the command", func(t *testing.T) {
		t.Parallel()
		d, dir := published(t), t.TempDir()
		out, err := i.run(t, d, dir, i.line(d), "PATH="+fake(t, map[string]string{"id": "echo 0"})+":"+os.Getenv("PATH"))
		if err != nil || !strings.Contains(out, "\n  ./fipni service install\n") {
			t.Errorf("%v\n%s", err, out)
		}
	})

	t.Run("to GitHub, and only encrypted", func(t *testing.T) {
		t.Parallel()
		d, dir := published(t), t.TempDir()
		said := filepath.Join(t.TempDir(), "said")
		// The script comes from a file here: this curl only writes down what it was asked.
		path := "PATH=" + fake(t, map[string]string{"curl": `printf '%s\n' "$*" >>"$SAID"; exit 22`}) + ":" + os.Getenv("PATH")
		script, err := filepath.Abs("../scripts/install.sh")
		if err != nil {
			t.Fatal(err)
		}
		for env, want := range map[string]string{
			"FIPNI_VERSION=":       releases + "/latest/download/SHA256SUMS",
			"FIPNI_VERSION=v0.1.0": releases + "/download/v0.1.0/SHA256SUMS",
		} {
			os.Remove(said)
			if out, err := i.run(t, d, dir, `sh <"$SCRIPT"`, path, "FIPNI_DOWNLOADS=", "SAID="+said, "SCRIPT="+script, env); err == nil || strings.Contains(out, "ATTENTION") {
				t.Errorf("it went on without a list, or warns of GitHub: %v\n%s", err, out)
			}
			asked := read(t, said)
			if !strings.HasSuffix(asked, " "+want+"\n") || !strings.Contains(" "+asked, " --proto =https ") || strings.Count(asked, "\n") != 1 {
				t.Errorf("%s: curl %swant %s, and --proto =https", env, asked, want)
			}
		}
	})
}

// What only PowerShell is asked.
func TestInstallScriptInOtherWindows(t *testing.T) {
	tried := false
	for _, i := range installers(t) {
		if i.script != "install.ps1" {
			continue
		}
		tried = true
		t.Run(i.shell, func(t *testing.T) {
			for _, c := range []struct {
				name string
				env  []string
				says string
				ok   bool
			}{
				{"a 32-bit window", []string{"PROCESSOR_ARCHITECTURE=x86", "PROCESSOR_ARCHITEW6432=AMD64"}, "The checksum is right.", true},
				{"32-bit Windows", []string{"PROCESSOR_ARCHITECTURE=x86", "PROCESSOR_ARCHITEW6432="}, "no ready-made Fipni for this processor (x86)", false},
				{"ARM", []string{"PROCESSOR_ARCHITECTURE=ARM64", "PROCESSOR_ARCHITEW6432="}, "no ready-made Fipni for this processor (ARM64)", false},
				{"not Windows", []string{"OS=Linux"}, "This script is for Windows.", false},
			} {
				t.Run(c.name, func(t *testing.T) {
					t.Parallel()
					// Windows sets these for each program anew: so they are set in the window itself.
					d, dir, set := published(t), t.TempDir(), ""
					for _, v := range c.env {
						name, value, _ := strings.Cut(v, "=")
						set += fmt.Sprintf("$env:%s = '%s'; ", name, value)
					}
					out, err := i.run(t, d, dir, set+i.line(d))
					if (err == nil) != c.ok || !says(out, c.says) {
						t.Errorf("%v; want %q in\n%s", err, c.says, out)
					}
					if made := names(t, dir); (len(made) == 1) != c.ok {
						t.Errorf("in the folder: %q", made)
					}
				})
			}
			t.Run("a folder of Windows itself", func(t *testing.T) {
				if runtime.GOOS != "windows" {
					t.Skip("only Windows has paths of this kind")
				}
				t.Parallel()
				d := published(t)
				// Written out: the folder for temporary files can have a short name (RUNNER~1), and
				// PowerShell says the long one of where it is. Windows' own folder has only one.
				windows, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				dir := filepath.Join(windows, "system32")
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				// The script comes first: without the real folder, Windows cannot go online.
				line := strings.Replace(i.line(d), " | iex", "", 1)
				out, err := i.run(t, d, dir, "$script = "+line+"; $env:SystemRoot = '"+windows+"'; $script | iex")
				if err == nil || !says(out, "This is a folder of Windows itself") || len(names(t, dir)) > 0 || len(d.fetched()) > 0 {
					t.Errorf("%v, made %q\n%s", err, names(t, dir), out)
				}
			})
			t.Run("the window stays open, and as it was", func(t *testing.T) {
				t.Parallel()
				d, dir := published(t), t.TempDir()
				after := `; "still here: $ErrorActionPreference $ProgressPreference $(Test-Path function:Fail) $([bool](Get-Variable from -ErrorAction SilentlyContinue))"`
				out, err := i.run(t, d, dir, i.line(d)+after)
				if err != nil || !strings.Contains(out, "still here: Continue Continue False False") {
					t.Errorf("after an install: %v\n%s", err, out)
				}
				if out, err = i.run(t, d, dir, "try { "+i.line(d)+" } catch { }"+after); !strings.Contains(out, "still here: Continue Continue False False") {
					t.Errorf("after a refusal: %v\n%s", err, out)
				}
			})
		})
	}
	if !tried {
		t.Skip("no PowerShell on this computer; GitHub's Windows has both")
	}
}

// Two things that would go wrong only in a person's own window.
func TestInstallScriptForPowerShellIsPlain(t *testing.T) {
	// Windows PowerShell 5.1 would show any other letter as two wrong ones.
	for n, c := range []byte(read(t, "../scripts/install.ps1")) {
		if c > 126 {
			t.Fatalf("scripts/install.ps1 has a letter that is not ASCII, at byte %d", n)
		}
	}
	// "exit" in a script that is run with iex closes the person's window.
	for _, line := range strings.Split(read(t, "../scripts/install.ps1"), "\n") {
		if words := strings.Fields(line); len(words) > 0 && !strings.HasPrefix(words[0], "#") && slices.Contains(words, "exit") {
			t.Errorf("scripts/install.ps1 would close the window: %s", line)
		}
	}
}
