package test

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// Every library compiled into Fipni or its icon, on any system we build for, must be listed
// in NOTICES with its exact version.
func TestNoticesListEveryCompiledLibrary(t *testing.T) {
	notices, err := os.ReadFile("../NOTICES")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(notices), "\n")

	for _, target := range []string{"linux/amd64", "linux/arm64", "darwin/arm64", "darwin/amd64", "windows/amd64"} {
		goos, goarch, _ := strings.Cut(target, "/")
		cmd := exec.Command("go", "list", "-deps", "-f",
			`{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}`, "../cmd/fipni", "../cmd/fipni-tray")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list for %s: %v", target, err)
		}
		// go list names a library once for each of its packages; check it once.
		modules := strings.Split(strings.TrimSpace(string(out)), "\n")
		slices.Sort(modules)
		for _, module := range slices.Compact(modules) {
			if module != "" && !slices.Contains(lines, "== "+module) {
				t.Errorf("%s: NOTICES has no line %q", target, "== "+module)
			}
		}
	}
}
