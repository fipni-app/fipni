package test

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The icon is a program that starts with the person's login and that any agent of theirs could
// have in its hands. So there is nothing of Fipni's in it that knows a key, a page or an
// approval: only these parts, and only these libraries.
func TestNothingOfFipniIsInTheIcon(t *testing.T) {
	allowed := []string{
		"github.com/fipni-app/fipni/cmd/fipni-tray", "github.com/fipni-app/fipni/internal/tray",
		"github.com/fipni-app/fipni/internal/i18n", "github.com/fipni-app/fipni/logo",
		"github.com/fipni-app/fipni/internal/whocan", // it reads who may change a file, and nothing else
	}
	for _, target := range []string{"linux/amd64", "windows/amd64", "darwin/arm64"} {
		goos, goarch, _ := strings.Cut(target, "/")
		cmd := exec.Command("go", "list", "-deps", "-f", `{{if .Module}}{{.ImportPath}} {{.Module.Path}}{{end}}`, "../cmd/fipni-tray")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list for %s: %v", target, err)
		}
		ours := 0
		for line := range strings.Lines(string(out)) {
			name, module, _ := strings.Cut(strings.TrimSpace(line), " ")
			switch module {
			case "github.com/fipni-app/fipni":
				ours++
				if !slices.Contains(allowed, name) {
					t.Errorf("%s: %s is in the icon's program", target, name)
				}
			case "fyne.io/systray", "github.com/godbus/dbus/v5", "golang.org/x/sys":
			default:
				t.Errorf("%s: the library %s is in the icon's program", target, module)
			}
		}
		if ours != len(allowed) && goos != "darwin" {
			t.Errorf("%s: %d parts of Fipni found, want %d: the search is broken", target, ours, len(allowed))
		}
	}
}
