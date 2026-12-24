#!/usr/bin/env bash
# Builds the files of a release: one archive for each kind of computer, the two install
# scripts, and SHA256SUMS, the list of their checksums. It publishes nothing. GitHub
# runs it at every push as a trial, and for real when a version is tagged
# (.github/workflows/release.yml).
#
# Usage: scripts/release.sh VERSION FOLDER
#
# VERSION is like v0.1.0, or v0.1.0-rc.1 for a rehearsal. FOLDER is made, and must not
# be there yet.
#
# Everything comes from the last commit, never from the folder as it lies here: a data
# folder with keys, or a file that Git does not know, cannot get in. The same commit
# and the same Go give the same bytes again. It needs Linux, for GNU tar, and zip.
set -euo pipefail

# The kinds of computer: as Go calls them, and as the archive's name does.
systems='linux/amd64 linux-amd64
linux/arm64 linux-arm64
darwin/arm64 macos-arm64
darwin/amd64 macos-amd64
windows/amd64 windows-amd64'

# What is in an archive next to the program. NOTICES has the licenses of other people's
# code in it, and must go along. Fipni's own messages name the guides. The last four are what
# the README shows at its top, and what a guide leads to.
beside='LICENSE NOTICES README.md CHANGELOG.md ROADMAP.md CONTRIBUTING.md SECURITY.md docker-compose.yml docs logo/wordmark-light.svg logo/wordmark-dark.svg internal/service/fipni.service internal/service/fipni.plist'

version=${1:-} out=${2:-}
if [ $# -ne 2 ] || ! [[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9a-z]+(\.[0-9]+)?)?$ ]]; then
	sed -n '2,/^set /p' "$0" | sed '$d; s/^# \{0,1\}//' >&2
	exit 2
fi
mkdir "$out"
out=$(cd "$out" && pwd)
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/source"
git archive --format=tar HEAD | tar -xf - -C "$work/source"

# The guides say in some places that there is no release yet. A release without "-" is
# a real one, and must not carry those words. Each such place has this mark next to it.
if [[ $version != *-* ]] && marked=$(cd "$work/source" && grep -rln --include='*.md' '<!-- until the first release' .); then
	echo "These files still say that there is no release yet. Put them right, take the mark" >&2
	echo "\"<!-- until the first release\" out, and commit:" >&2
	echo "$marked" >&2
	rmdir "$out"
	exit 1
fi

# One moment for every file, the commit's own, so that the archives do not depend on
# when they are made.
moment=$(git log -1 --format=%ct)
export TZ=UTC
while read -r system name; do
	folder=fipni-$version archive=fipni-$version-$name program=fipni
	[[ $system == windows/* ]] && program=fipni.exe
	mkdir -p "$work/$name/$folder"
	(cd "$work/source" && CGO_ENABLED=0 GOOS="${system%/*}" GOARCH="${system#*/}" go build -trimpath -buildvcs=false \
		-ldflags "-s -w -X github.com/fipni-app/fipni/internal/cli.version=$version" -o "$work/$name/$folder/$program" ./cmd/fipni)
	# The icon, for the systems that have it. On Windows it must not be a program for a
	# terminal: a black window would stay open next to it.
	if [[ $system != darwin/* ]]; then
		(cd "$work/source" && CGO_ENABLED=0 GOOS="${system%/*}" GOARCH="${system#*/}" go build -trimpath -buildvcs=false \
			-ldflags "-s -w$([[ $system == windows/* ]] && echo ' -H=windowsgui')" -o "$work/$name/$folder/${program/fipni/fipni-tray}" ./cmd/fipni-tray)
	fi
	# shellcheck disable=SC2086 # a list of names without spaces
	(cd "$work/source" && cp -r --parents $beside "$work/$name/$folder/")
	cd "$work/$name"
	chmod -R u=rwX,go=rX "$folder"
	find "$folder" -exec touch -d "@$moment" {} +
	if [ "$program" = fipni.exe ]; then
		find "$folder" -type f | LC_ALL=C sort | zip -q -X -D "$out/$archive.zip" -@
	else
		tar --format=ustar --sort=name --owner=0 --group=0 --numeric-owner -cf - "$folder" | gzip -9n >"$out/$archive.tar.gz"
	fi
	cd - >/dev/null
	echo "   $archive"
done <<<"$systems"

cp "$work/source/scripts/install.sh" "$work/source/scripts/install.ps1" "$out/"
cd "$out"
# shellcheck disable=SC2035 # no name here begins with "-"
LC_ALL=C sha256sum * >"$work/sums"
mv "$work/sums" SHA256SUMS
echo "The files of $version are in $out."
