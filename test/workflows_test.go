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

// A push that changes only the guides, Markdown or pictures does not need the
// checks. A newer push to the same branch stops a run that is still going.
// Forks do not start these workflows: there is no pull_request trigger, so a
// fork cannot spend a runner.
func TestTheWorkflowsSkipDocsAndCancelOlderRuns(t *testing.T) {
	type push struct {
		Branches    []string
		Tags        []string
		PathsIgnore []string `yaml:"paths-ignore"`
	}
	type workflow struct {
		On struct {
			Push             *push
			PullRequest      any `yaml:"pull_request"`
			WorkflowDispatch any `yaml:"workflow_dispatch"`
			WorkflowCall     any `yaml:"workflow_call"`
			Schedule         []struct {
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
	needIgnore := []string{"**/*.md", "docs/**", "logo/**"}
	for _, name := range []string{"linux.yml", "windows.yml", "docker.yml", "release.yml"} {
		w := load(name)
		if w.On.PullRequest != nil || strings.Contains(read(t, "../.github/workflows/"+name), "\n  pull_request:") {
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
		}
		if w.Concurrency.Group == "" {
			t.Errorf("%s has no concurrency group", name)
		}
	}
	linux, windows, docker, release := load("linux.yml"), load("windows.yml"), load("docker.yml"), load("release.yml")
	for _, w := range []workflow{linux, windows, docker} {
		if fmt.Sprint(w.Concurrency.CancelInProgress) != "true" {
			t.Errorf("cancel-in-progress is %v", w.Concurrency.CancelInProgress)
		}
	}
	if !slices.Contains(release.On.Push.Tags, "v*") {
		t.Error("release.yml does not start for a version's tag")
	}
	if fmt.Sprint(release.Concurrency.CancelInProgress) != "${{ !startsWith(github.ref, 'refs/tags/') }}" {
		t.Errorf("release.yml cancel-in-progress is %v", release.Concurrency.CancelInProgress)
	}

	macos := load("macos.yml")
	macosText := read(t, "../.github/workflows/macos.yml")
	if macos.On.PullRequest != nil || strings.Contains(macosText, "\n  pull_request:") {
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
	if fmt.Sprint(macos.Concurrency.CancelInProgress) != "true" {
		t.Errorf("macos.yml cancel-in-progress is %v", macos.Concurrency.CancelInProgress)
	}
	if !strings.Contains(read(t, "../.github/workflows/macos.yml"), "runs-on: macos-latest\n") {
		t.Error("macos.yml does not use the standard Mac")
	}
}
