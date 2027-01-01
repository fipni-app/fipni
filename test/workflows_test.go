package test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Larger runners are paid for by the minute, also for a public repository.
// Standard GitHub-hosted runners are not. A job that needs ARM Linux or an
// Intel Mac uses those standard labels, which the three "-latest" names do
// not cover.
var standardRunners = []string{
	"ubuntu-latest",
	"ubuntu-24.04-arm",
	"windows-latest",
	"macos-latest",
	"macos-15-intel",
}

func TestTheWorkflowsUseStandardRunners(t *testing.T) {
	files, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(files) < 5 {
		t.Fatalf("%q, %v", files, err)
	}
	found := 0
	for _, file := range files {
		var workflow struct {
			Jobs map[string]struct {
				RunsOn   any `yaml:"runs-on"`
				Strategy struct {
					Matrix struct {
						Runner []string
					}
				}
			}
		}
		if err := yaml.Unmarshal([]byte(read(t, file)), &workflow); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for name, job := range workflow.Jobs {
			if job.RunsOn == nil {
				continue // a called workflow names its own runners
			}
			runners := job.Strategy.Matrix.Runner
			if len(runners) == 0 {
				label, ok := job.RunsOn.(string)
				if !ok {
					t.Errorf("%s %s: runs-on is %T", file, name, job.RunsOn)
					continue
				}
				runners = []string{label}
			} else if fmt.Sprint(job.RunsOn) != "${{ matrix.runner }}" {
				t.Errorf("%s %s: matrix runner, but runs-on is %v", file, name, job.RunsOn)
			}
			for _, runner := range runners {
				found++
				if !slices.Contains(standardRunners, runner) {
					t.Errorf("%s %s: %s is not a standard runner", file, name, runner)
				}
			}
		}
	}
	if found < 10 {
		t.Errorf("only %d runners were found: the search is broken", found)
	}
}

// A push that changes only the root Markdown files, the guides or the pictures
// in docs/images does not need the checks. Markdown under presets/ and the
// pictures under logo/ are built into the program, so those still start the
// checks. A newer push to the same branch stops a run that is still going.
// A tag is left to finish. Each workflow has a group of its own: when
// release.yml calls the others, github.workflow is the caller's name, and one
// shared group would stop the release. Forks do not start these workflows:
// there is no pull_request or pull_request_target trigger, so a fork cannot
// spend a runner.
func TestTheWorkflowsSkipDocsAndCancelOlderRuns(t *testing.T) {
	type push struct {
		Branches    []string
		Tags        []string
		PathsIgnore []string `yaml:"paths-ignore"`
	}
	type workflow struct {
		On struct {
			Push              *push
			PullRequest       any `yaml:"pull_request"`
			PullRequestTarget any `yaml:"pull_request_target"`
			WorkflowDispatch  any `yaml:"workflow_dispatch"`
			WorkflowCall      any `yaml:"workflow_call"`
			Schedule          []struct {
				Cron string
			}
		}
		Concurrency struct {
			Group            string
			CancelInProgress any `yaml:"cancel-in-progress"`
		}
	}
	load := func(name string) workflow {
		t.Helper()
		var w workflow
		if err := yaml.Unmarshal([]byte(read(t, "../.github/workflows/"+name)), &w); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return w
	}
	needIgnore := []string{"*.md", "docs/**", "docs/images/**"}
	mustRun := []string{"**/*.md", "logo/**", "**/*.png", "**/*.ico", "**/*.svg"}
	startsForAPullRequest := func(name string, w workflow) bool {
		text := read(t, "../.github/workflows/"+name)
		return w.On.PullRequest != nil || w.On.PullRequestTarget != nil ||
			strings.Contains(text, "\n  pull_request:") || strings.Contains(text, "\n  pull_request_target:")
	}
	const noCancelOnTags = "${{ !startsWith(github.ref, 'refs/tags/') }}"
	groups := map[string]string{
		"linux.yml":   "linux-${{ github.ref }}",
		"windows.yml": "windows-${{ github.ref }}",
		"docker.yml":  "docker-${{ github.ref }}",
		"release.yml": "release-${{ github.ref }}",
		"macos.yml":   "macos-${{ github.ref }}",
	}
	for _, name := range []string{"linux.yml", "windows.yml", "docker.yml", "release.yml"} {
		w := load(name)
		if startsForAPullRequest(name, w) {
			t.Errorf("%s starts for a pull request", name)
		}
		if w.On.Push == nil || !slices.Contains(w.On.Push.Branches, "main") {
			t.Errorf("%s does not start on a push to main", name)
		}
		if w.On.Push != nil {
			for _, path := range needIgnore {
				if !slices.Contains(w.On.Push.PathsIgnore, path) {
					t.Errorf("%s still starts when only %s changes", name, path)
				}
			}
			for _, path := range mustRun {
				if slices.Contains(w.On.Push.PathsIgnore, path) {
					t.Errorf("%s skips %s, which is built into the program or is not only a guide", name, path)
				}
			}
		}
		if w.Concurrency.Group != groups[name] {
			t.Errorf("%s concurrency group is %q", name, w.Concurrency.Group)
		}
		if fmt.Sprint(w.Concurrency.CancelInProgress) != noCancelOnTags {
			t.Errorf("%s cancel-in-progress is %v", name, w.Concurrency.CancelInProgress)
		}
	}
	release := load("release.yml")
	if !slices.Contains(release.On.Push.Tags, "v*") {
		t.Error("release.yml does not start for a version's tag")
	}

	macos := load("macos.yml")
	macosText := read(t, "../.github/workflows/macos.yml")
	if startsForAPullRequest("macos.yml", macos) {
		t.Error("macos.yml starts for a pull request")
	}
	if macos.On.Push != nil {
		t.Error("macos.yml still starts on every push to main")
	}
	if !strings.Contains(macosText, "\n  workflow_dispatch:\n") || !strings.Contains(macosText, "\n  workflow_call:\n") {
		t.Error("macos.yml cannot be started by hand or by a release")
	}
	if len(macos.On.Schedule) == 0 || macos.On.Schedule[0].Cron == "" {
		t.Error("macos.yml has no weekly run")
	}
	if macos.Concurrency.Group != groups["macos.yml"] {
		t.Errorf("macos.yml concurrency group is %q", macos.Concurrency.Group)
	}
	if fmt.Sprint(macos.Concurrency.CancelInProgress) != noCancelOnTags {
		t.Errorf("macos.yml cancel-in-progress is %v", macos.Concurrency.CancelInProgress)
	}
	if !strings.Contains(macosText, "runs-on: macos-latest\n") {
		t.Error("macos.yml does not use the standard Mac")
	}
}
