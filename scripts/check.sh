#!/usr/bin/env bash
# Every check that must pass before a commit. Run from anywhere.
set -euo pipefail
cd "$(dirname "$0")/.."

# Two outside checkers, pinned so that every run, every clone and every computer
# uses the same version. "go run TOOL@VERSION" fetches and builds one the first
# time, into Go's own cache (shared by every clone), and changes nothing in go.mod;
# neither goes into Fipni's program. To move to a newer version, change it here.
staticcheck=honnef.co/go/tools/cmd/staticcheck@v0.8.2
govulncheck=golang.org/x/vuln/cmd/govulncheck@v1.11.0

echo "== formatting (gofmt)"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "These files need 'gofmt -w':"
	echo "$unformatted"
	exit 1
fi

echo "== common mistakes (go vet)"
go vet ./...

echo "== more mistakes, and code that does nothing (staticcheck)"
# As it is on Linux and as it is on a Mac, wherever this runs: what only one of them uses
# is code that does nothing on the other, and a push should not be the first to say so.
# "-exec env" gives the system to staticcheck alone; "go run" would build it for that one.
for system in linux darwin; do
	echo "   $system"
	go run -exec "env GOOS=$system" "$staticcheck" ./...
done

echo "== tests"
# -count=1 runs the tests again instead of reusing an earlier result.
go test -count=1 ./...

echo "== the tests again, under the race detector"
# It stops a test when two parts of the program use the same data at once
# without taking turns (a "data race"), which ordinary runs only rarely show.
# It needs a C compiler on Linux (gcc or clang).
go test -race -count=1 ./...

echo "== builds without C code, for each system"
for target in linux/amd64 linux/arm64 darwin/arm64 darwin/amd64 windows/amd64; do
	echo "   $target"
	for program in fipni fipni-tray; do
		CGO_ENABLED=0 GOOS="${target%/*}" GOARCH="${target#*/}" go build -o /dev/null "./cmd/$program"
	done
done

echo "== known security holes that Fipni's code reaches (govulncheck; needs the internet)"
# It reads the Go vulnerability database (vuln.go.dev) each time, so it needs the
# internet, and a commit that passed yesterday can fail today when a new hole is
# published. It covers Go itself (the version on this computer) and the libraries
# in go.mod. It fails only when Fipni's code calls a function that has a hole;
# holes in parts of a library that Fipni never calls are counted but pass
# ("-show verbose" lists them). Last, so that every other check has run first.
go run "$govulncheck" ./...

echo "All checks passed."
