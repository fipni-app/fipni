package cli

import "runtime/debug"

// version is empty in everyday builds. A release build sets it with:
//
//	go build -ldflags "-X github.com/fipni-app/fipni/internal/cli.version=v1.0.0" ./cmd/fipni
var version string

// Version returns the release number if there is one, otherwise whatever Go
// recorded about the build, otherwise "dev".
func Version() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}
