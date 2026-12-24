#!/usr/bin/env bash
# Rebuilds NOTICES from the license files of Go and of every library compiled
# into Fipni. Run it after adding or upgrading a library, then read the diff.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/.."

goroot="$(go env GOROOT)"
golicense=""
for f in "$goroot/LICENSE" /usr/share/licenses/golang/LICENSE; do
	if [ -f "$f" ]; then golicense="$f"; break; fi
done
[ -n "$golicense" ] || { echo "Cannot find Go's license file" >&2; exit 1; }

modules=$(for target in linux/amd64 linux/arm64 darwin/arm64 darwin/amd64 windows/amd64; do
	CGO_ENABLED=0 GOOS="${target%/*}" GOARCH="${target#*/}" go list -deps \
		-f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}' ./cmd/fipni ./cmd/fipni-tray
done | sed '/^$/d' | sort -u)

out=$(mktemp)
trap 'rm -f "$out"' EXIT
{
	cat <<'HEAD'
NOTICES

Fipni is licensed under the GNU Affero General Public License, version 3 or (at
your option) any later version: AGPL-3.0-or-later (see LICENSE). A built Fipni
program, and its icon fipni-tray, also contain code by others. Their notices are below. Every release
must ship this file.

Made by scripts/notices.sh; do not edit by hand. It copies the license, notice
and patent files at the top of each library. It does not search subfolders: see
docs/licenses.md.

================================================================================
== Go standard library and runtime (https://go.dev)
================================================================================

HEAD
	cat "$golicense"
	if [ -f "$(dirname "$golicense")/PATENTS" ]; then
		printf '\n--- PATENTS ---\n\n'
		cat "$(dirname "$golicense")/PATENTS"
	fi

	while read -r path version; do
		dir=$(go list -m -f '{{.Dir}}' "$path@$version")
		[ -n "$dir" ] || dir=$(go mod download -json "$path@$version" | sed -n 's/.*"Dir": "\(.*\)",*/\1/p')
		printf '\n================================================================================\n'
		printf '== %s %s\n' "$path" "$version"
		printf '================================================================================\n'
		found=0
		for file in "$dir"/*; do
			name=$(basename "$file")
			case "${name^^}" in
			LICENSE-LOGO*) continue ;;
			LICENSE* | LICENCE* | COPYING* | NOTICE* | PATENTS*)
				printf '\n--- %s ---\n\n' "$name"
				cat "$file"
				found=1
				;;
			esac
		done
		[ "$found" = 1 ] || { echo "No license file found for $path $version" >&2; exit 1; }
	done <<<"$modules"
} >"$out"
cp "$out" NOTICES
echo "NOTICES written."
