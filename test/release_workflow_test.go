package test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The workflow publishes only for a tag, and only when every check has passed.
func TestTheReleaseWorkflowPublishesOnlyATag(t *testing.T) {
	type job struct {
		If          string
		Needs       any
		Uses        string
		Permissions map[string]string
		Steps       []struct{ Run, Uses string }
	}
	var workflow struct {
		On          map[string]any
		Permissions map[string]string
		Jobs        map[string]job
	}
	if err := yaml.Unmarshal([]byte(read(t, "../.github/workflows/release.yml")), &workflow); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(workflow.Permissions) != "map[contents:read]" {
		t.Errorf("every job may do: %v", workflow.Permissions)
	}
	const tag = "github.event_name == 'push' && startsWith(github.ref, 'refs/tags/')"
	checks := []string{"files", "install", "linux", "macos", "windows", "docker"}
	needs := func(j job) (names []string) {
		if one, ok := j.Needs.(string); ok {
			return []string{one}
		}
		list, _ := j.Needs.([]any)
		for _, name := range list {
			names = append(names, fmt.Sprint(name))
		}
		return names
	}
	may := map[string]string{}
	for name, j := range workflow.Jobs {
		var text strings.Builder
		for _, s := range j.Steps {
			text.WriteString(s.Run + "\n" + s.Uses + "\n")
		}
		publishes := strings.Contains(text.String(), "gh release") || strings.Contains(text.String(), "--push") || strings.Contains(text.String(), "login-action")
		for what, how := range j.Permissions {
			if how != "read" {
				publishes = true
				may[name] += what + " "
			}
		}
		if publishes {
			if j.If != tag {
				t.Errorf("%s publishes, and runs if %q", name, j.If)
			}
			for _, check := range checks {
				if !slices.Contains(needs(j), check) {
					t.Errorf("%s publishes without waiting for %s", name, check)
				}
			}
		}
	}
	if fmt.Sprint(may) != "map[image:packages  publish:contents ]" {
		t.Errorf("who may change something: %v", may)
	}
	if !slices.Contains(needs(workflow.Jobs["publish"]), "image") {
		t.Error("a release could come out without its image")
	}
	for _, name := range []string{"linux", "macos", "windows", "docker"} {
		if j := workflow.Jobs[name]; j.Uses != "./.github/workflows/"+name+".yml" || j.If != tag {
			t.Errorf("%s: %+v", name, j)
		}
		if !strings.Contains(read(t, "../.github/workflows/"+name+".yml"), "\n  workflow_call:\n") {
			t.Errorf("%s.yml cannot be called by release.yml", name)
		}
	}
	// A rehearsal is not what the one-line command or "latest" gives to people.
	text := read(t, "../.github/workflows/release.yml")
	for _, line := range []string{"          *-*) ;; # a rehearsal", "          *-*) kind=(--prerelease --latest=false) ;;", "          version=v0.0.0-trial\n", "git merge-base --is-ancestor \"$GITHUB_SHA\" origin/main"} {
		if !strings.Contains(text, line) {
			t.Errorf("release.yml has no line %q", line)
		}
	}
	// Each archive is tried on the kind of computer that it is for.
	if want := "runner: [ubuntu-latest, ubuntu-24.04-arm, macos-latest-xlarge, macos-15-intel, windows-latest]"; !strings.Contains(text, want) || strings.Count(want, ",")+1 != len(archives) {
		t.Errorf("release.yml does not try %d kinds of computer: %s", len(archives), want)
	}
}

// A tag gets the name "latest", and the one-line command leads to it. So an older version is not
// published after a newer one. The step is run here as it stands, in a repository of its own.
func TestTheReleaseWorkflowRefusesAnOlderTag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("this step runs on Linux")
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct{ ID, Run string }
		}
	}
	if err := yaml.Unmarshal([]byte(read(t, "../.github/workflows/release.yml")), &workflow); err != nil {
		t.Fatal(err)
	}
	script := ""
	for _, s := range workflow.Jobs["files"].Steps {
		if s.ID == "version" {
			script = s.Run
		}
	}
	if script == "" {
		t.Fatal("release.yml has no step that finds the version")
	}
	dir := t.TempDir()
	run := func(env []string, name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")...)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := run(nil, "git", args...)
		if err != nil {
			t.Fatalf("git %q: %v, %s", args, err, out)
		}
		return out
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "one")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	commit := git("rev-parse", "HEAD")
	for _, c := range []struct {
		there string // the tags that are there already
		tag   string
		ok    bool
	}{
		{"", "v0.1.0", true},
		{"", "v0.1.0-rc.1", true}, // a rehearsal before there is any version
		{"v0.1.0-rc.1", "v0.1.0", true},
		{"v0.1.0", "v0.1.1", true},
		{"v0.9.0", "v0.10.0", true},
		{"v0.1.0 v0.2.0-rc.1", "v0.1.1", true}, // a rehearsal is no version that people have
		{"v0.2.0", "v0.1.1", false},
		{"v0.10.0", "v0.9.1", false},
		{"v1.0.0 v0.1.0", "v0.1.1", false},
		{"v0.2.0", "v0.1.1-rc.1", true}, // and one of an older version leads nobody there
		{"v0.1.0 vacation v2", "v0.1.1", true},
	} {
		for _, old := range strings.Fields(git("tag")) {
			git("tag", "-d", old)
		}
		for _, tag := range append(strings.Fields(c.there), c.tag) {
			git("tag", tag)
		}
		// GitHub runs a step with the first when it names no shell, and with the second when it
		// says "shell: bash". The step must do the same in both.
		for _, options := range []string{"-e", "--noprofile --norc -eo pipefail"} {
			output := filepath.Join(t.TempDir(), "output")
			out, err := run([]string{"GITHUB_REF=refs/tags/" + c.tag, "GITHUB_REF_NAME=" + c.tag, "GITHUB_SHA=" + commit, "GITHUB_OUTPUT=" + output},
				"bash", append(strings.Fields(options), "-c", script)...)
			got, _ := os.ReadFile(output)
			if (err == nil) != c.ok || c.ok && string(got) != "version="+c.tag+"\n" || !c.ok && (len(got) > 0 || !strings.Contains(out, "is older than")) {
				t.Errorf("bash %s: %s after %q: %v, %q\n%s", options, c.tag, c.there, err, got, out)
			}
		}
	}
	// A push to main is only a trial.
	output := filepath.Join(t.TempDir(), "output")
	if out, err := run([]string{"GITHUB_REF=refs/heads/main", "GITHUB_REF_NAME=main", "GITHUB_SHA=" + commit, "GITHUB_OUTPUT=" + output}, "bash", "-e", "-c", script); err != nil {
		t.Errorf("a push to main: %v, %s", err, out)
	}
	if got, _ := os.ReadFile(output); string(got) != "version=v0.0.0-trial\n" {
		t.Errorf("a push to main: %q", got)
	}
}

// The guide's own line leads to the newest finished version, never to a rehearsal. So the page of a
// rehearsal says what it is, in both languages, and gives the line for that very version. The step
// that writes the page is run here as it stands, with a program in the place of GitHub's.
func TestTheReleasePageOfARehearsal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("this step runs on Linux")
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct{ Run string }
		}
	}
	if err := yaml.Unmarshal([]byte(read(t, "../.github/workflows/release.yml")), &workflow); err != nil {
		t.Fatal(err)
	}
	script := ""
	for _, s := range workflow.Jobs["publish"].Steps {
		if strings.Contains(s.Run, "gh release create") {
			script = s.Run
		}
	}
	if script == "" {
		t.Fatal("release.yml has no step that publishes")
	}
	page := func(version string) string {
		t.Helper()
		dir := t.TempDir()
		for name, text := range map[string]string{
			"release/install.sh": "x",
			"release/SHA256SUMS": "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881  install.sh\n",
			"bin/gh":             "#!/bin/sh\nwhile [ \"$1\" != --notes-file ]; do shift; done\nexec cp \"$2\" page\n",
		} {
			file := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(text), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"), "VERSION="+version, "GITHUB_REPOSITORY=fipni-app/fipni")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", version, err, out)
		}
		return read(t, filepath.Join(dir, "page"))
	}
	const version = "v0.1.0-rc.1"
	guides := []string{"(https://github.com/fipni-app/fipni/blob/VERSION/docs/install.md)", "(https://github.com/fipni-app/fipni/blob/VERSION/docs/es/install.md)"}
	only := []string{"This is a rehearsal", "Esto es un ensayo", "FIPNI_VERSION"}

	// What is typed is the guide's line, but for the version.
	its := func(line string) string {
		return strings.Replace(line, "/latest/download/", "/download/"+version+"/", 1)
	}
	text := page(version)
	for _, block := range []string{
		"```bash\n" + strings.Replace(its(oneLineSh), "| sh", "| FIPNI_VERSION="+version+" sh", 1) + "\n```\n",
		"```powershell\n$env:FIPNI_VERSION = '" + version + "'; " + its(oneLinePs) + "\n```\n",
	} {
		if !strings.Contains(text, "\n\n"+block) {
			t.Errorf("the page of %s does not have\n%s\nbut is\n%s", version, block, text)
		}
	}
	for _, words := range append(slices.Clone(only), guides...) {
		if words = strings.Replace(words, "/VERSION/", "/"+version+"/", 1); !strings.Contains(text, words) {
			t.Errorf("the page of %s does not say %q:\n%s", version, words, text)
		}
	}
	// It sends people to step 1 of the guide, so the line has to be there.
	for _, file := range []string{"../docs/install.md", "../docs/es/install.md"} {
		_, step, _ := strings.Cut(read(t, file), "\n## 1. ")
		step, _, _ = strings.Cut(step, "\n## 2. ")
		if !strings.Contains(step, "\n"+oneLineSh+"\n") || !strings.Contains(step, "\n"+oneLinePs+"\n") {
			t.Errorf("%s does not have the lines in its step 1", file)
		}
	}

	// A real version has the guide's own line, and says nothing of that.
	text = page("v0.1.0")
	for _, words := range only {
		if strings.Contains(text, words) {
			t.Errorf("the page of v0.1.0 says %q:\n%s", words, text)
		}
	}
	for _, guide := range guides {
		if !strings.Contains(text, strings.Replace(guide, "/VERSION/", "/v0.1.0/", 1)) {
			t.Errorf("the page of v0.1.0 does not lead to %s:\n%s", guide, text)
		}
	}
}

// What others wrote runs in the workflows, one of them with the right to publish. The name of a
// version can be given to other code later; a commit cannot. The version is next to it, for people.
func TestTheWorkflowsNameACommitOfWhatOthersWrote(t *testing.T) {
	files, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(files) < 5 {
		t.Fatalf("%q, %v", files, err)
	}
	uses := regexp.MustCompile(`(?m)^\s*(?:- )?uses:\s*(.*)$`)
	pinned := regexp.MustCompile(`^([\w.-]+/[\w./-]+)@([0-9a-f]{40}) # v\d+\.\d+\.\d+$`)
	seen := map[string]string{}
	found := 0
	for _, file := range files {
		for _, m := range uses.FindAllStringSubmatch(read(t, file), -1) {
			if strings.HasPrefix(m[1], "./") {
				continue // our own
			}
			found++
			part := pinned.FindStringSubmatch(m[1])
			if part == nil {
				t.Errorf("%s: %s names no commit with its version", file, m[1])
				continue
			}
			if was := seen[part[1]]; was != "" && was != m[1] {
				t.Errorf("%s: %s, and elsewhere %s", file, m[1], was)
			}
			seen[part[1]] = m[1]
		}
	}
	if found < 20 {
		t.Errorf("only %d were found: the search is broken", found)
	}
}
