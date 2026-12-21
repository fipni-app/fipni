#!/usr/bin/env bash
# Breaks the code on purpose, one way at a time, and checks that a test fails
# each time. A safety rule that can be removed without any test failing is not
# really tested. Used from M5 on; the lists from M6 on are in scripts/faults/.
#
# Usage: scripts/faults.sh scripts/faults/m6-*.txt
#
# Each line of a list is one fault, three parts separated by "|":
#
#   FILE|PERL SUBSTITUTION|WHAT IT BREAKS
#
# The substitution is applied once to FILE (perl -0, so it may span lines). A
# "|" inside it must be written \x7c. For each fault the script keeps a copy
# of FILE, applies the fault, runs every test (go test -count=1 ./...), puts
# FILE back, and prints:
#
#   caught          a test failed: good
#   MISSED          every test passed with the fault in: a test is missing
#   NOT APPLIED     the substitution matched nothing: the code has changed since
#                   the list was written, and the line needs updating
#   DOES NOT BUILD  the fault stops the code (or its tests) from compiling, so no
#                   test judged it: rewrite the fault so it builds
#
# It leaves the code as it found it. If it is interrupted, FILE.faultsave holds
# the original: move it back over FILE. Each fault runs the whole test suite,
# so a list takes minutes, and every list from M6 on took 2 h 43 min at M11.
set -uo pipefail
cd "$(dirname "$0")/.."

if [ $# -eq 0 ]; then
	echo "Usage: scripts/faults.sh LIST..." >&2
	exit 2
fi
if git status --porcelain --untracked-files=no | grep -q .; then
	echo "Commit or set aside your changes first: each fault is undone by restoring the file." >&2
	exit 2
fi

caught=0 missed=0 skipped=0 broken=0
for list in "$@"; do
	echo "== $list"
	while IFS='|' read -r file expr desc; do
		[ -z "$file" ] && continue
		cp "$file" "$file.faultsave"
		perl -0pi -e "$expr" "$file"
		if cmp -s "$file" "$file.faultsave"; then
			echo "NOT APPLIED: $desc"
			skipped=$((skipped + 1))
		elif ! go test -count=1 -run '^$' ./... >/dev/null 2>&1; then
			# This compiles the code and its tests, and runs no test.
			echo "DOES NOT BUILD: $desc"
			broken=$((broken + 1))
		elif go test -count=1 ./... >/dev/null 2>&1; then
			echo "MISSED: $desc"
			missed=$((missed + 1))
		else
			echo "caught: $desc"
			caught=$((caught + 1))
		fi
		mv "$file.faultsave" "$file"
	done <"$list"
done
echo "== $caught caught, $missed missed, $skipped not applied, $broken do not build"
if git status --porcelain --untracked-files=no | grep -q .; then
	echo "WARNING: the code is not as it was. Look at: git status" >&2
	exit 1
fi
[ "$missed" -eq 0 ] && [ "$skipped" -eq 0 ] && [ "$broken" -eq 0 ]
