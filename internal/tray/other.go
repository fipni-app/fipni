//go:build !linux && !windows

package tray

import (
	"context"
	"fmt"
	"io"

	"github.com/fipni-app/fipni/internal/i18n"
)

const words = ""

func typed(p program, _ bool, args string) string { return p.path + " " + args }

// Main says that there is no icon here yet.
func Main(_ context.Context, _ []string, getenv func(string) string, stderr io.Writer) int {
	fmt.Fprintln(stderr, i18n.New(i18n.Detect(getenv)).T("tray_not_here"))
	return 1
}
