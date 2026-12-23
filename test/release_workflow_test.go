package test

import (
	"fmt"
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
