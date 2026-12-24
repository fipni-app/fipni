#!/usr/bin/env bash
# Installs a trial release for real on Linux or a Mac, as the guide says (docs/install.md):
# the one-line command, then the commands that it prints, then an invite, the key for it and
# a first page. No agent's program is tried: the page is saved over REST. The files come from
# this computer itself, under the same addresses as on GitHub. GitHub runs it at every push,
# on computers that are thrown away afterwards.
#
# ONLY FOR A COMPUTER THAT IS THROWN AWAY AFTERWARDS: it installs Fipni as a service, with a
# user of its own, and leaves that user and the data there. So it starts only when
# FIPNI_THROWAWAY=yes is set and no Fipni is installed.
#
# Never print what "invite" says, nor the key: GitHub's logs are public.
#
# Usage: FIPNI_THROWAWAY=yes scripts/install-test.sh FOLDER VERSION
#
# FOLDER is what scripts/release.sh made for VERSION. It needs curl, python3, and a user (not
# root) who may use sudo without a password. It is written for the Mac's own bash, an old one.
set -uo pipefail

files=${1:-/nothing} version=${2:-}
if [ "${FIPNI_THROWAWAY:-}" != yes ] || [ ! -f "$files/SHA256SUMS" ] || [ -z "$version" ] || [ "$(id -u)" = 0 ]; then
	sed -n '2,/^set /p' "$0" | sed '$d; s/^# \{0,1\}//' >&2
	exit 2
fi
program=/usr/local/bin/fipni
[ "$(uname)" = Darwin ] && program=/Library/Fipni/fipni
if id fipni >/dev/null 2>&1 || [ -e $program ]; then
	echo "Fipni, or a part of it, is on this computer already. Nothing was done." >&2
	exit 2
fi
work=$(mktemp -d)
port=$((20000 + RANDOM % 20000))
unset FIPNI_DATA FIPNI_VERSION
export FIPNI_LANG=en
fails=0
ok() { echo "   ok: $1"; }
bad() {
	echo "   FAILED: $1"
	[ -z "${2:-}" ] || echo "$2" | sed 's/^/      /' | head -30
	fails=$((fails + 1))
}
has() { if [[ $2 == *"$3"* ]]; then ok "$1"; else bad "$1 (no \"$3\")" "$2"; fi; }
is() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1: got \"$2\", want \"$3\""; fi; }

# Two sites like GitHub's: one with the release as it is, and one where a byte of each
# archive was changed on the way.
for site in good bad; do
	mkdir -p "$work/$site/latest" "$work/$site/download"
	cp -R "$files" "$work/$site/latest/download"
	cp -R "$files" "$work/$site/download/$version"
done
python3 - "$work/bad/download/$version" <<'P'
import glob, sys
found = glob.glob(sys.argv[1] + "/fipni-*")
assert found, "no archives"
for name in found:
    with open(name, "r+b") as f:
        f.seek(4000000)
        byte = f.read(1)[0]
        f.seek(4000000)
        f.write(bytes([byte ^ 1]))
P
python3 -m http.server "$port" --bind 127.0.0.1 --directory "$work" >"$work/log" 2>&1 &
server=$!
trap 'kill $server 2>/dev/null; rm -rf "$work"' EXIT
for _ in $(seq 50); do
	curl -s -o /dev/null "http://127.0.0.1:$port/" && break
	sleep 0.2
done
# one_line SITE: the line of the guide, with this computer in GitHub's place.
one_line() {
	export FIPNI_DOWNLOADS=http://127.0.0.1:$port/$1
	out=$(curl --proto '=http' -fsSL "$FIPNI_DOWNLOADS/latest/download/install.sh" 2>&1 | sh 2>&1)
	code=$?
}

echo "== a download that was changed on the way"
mkdir "$work/here" && cd "$work/here" || exit 1
one_line bad
is "it fails" "$code" 1
has "it says why" "$out" "THE CHECKSUM IS WRONG"
is "nothing is left" "$(ls -A)" ""

echo "== the one line"
one_line good
is "it works" "$code" 0
echo "$out" | sed 's/^/      /'
is "one new folder" "$(ls -A)" "fipni-$version"
is "the program and its version" "$("./fipni-$version/fipni" version 2>&1)" "Fipni version $version"
if [ "$(uname)" = Linux ]; then
	# Nobody sees a desktop here. That it says so, in its own words, shows that it starts.
	# GitHub's computers have the line between programs of a login (D-Bus), and no screen.
	said=$(env -u DISPLAY -u WAYLAND_DISPLAY "./fipni-$version/fipni-tray" 2>&1 </dev/null)
	is "the icon, without a desktop: fails" "$?" 1
	has "it says why" "$said" "no desktop here"
else
	is "no icon on a Mac yet" "$(ls "fipni-$version" | grep -c tray)" 0
fi
for file in LICENSE NOTICES README.md docs/tray.md docs/own-user.md docs/es/own-user.md; do
	if [ -s "fipni-$version/$file" ]; then ok "it has $file"; else bad "it has no $file"; fi
done

echo "== the commands that it printed"
# The two lines that are set in, typed as they stand.
commands=$(echo "$out" | grep '^  ')
is "there are two" "$(echo "$commands" | wc -l | tr -d ' ')" 2
has "the second installs it" "$commands" "sudo ./fipni service install"
echo "$commands" >"$work/typed"
if out=$(sh -e "$work/typed" 2>&1 </dev/null); then ok "they work"; else bad "they do not work" "$out"; fi
has "Fipni runs" "$out" "Fipni is running."
is "the installed program" "$($program version 2>&1)" "Fipni version $version"
is "it answers, and asks for a key" "$(curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:8765/api/v1/pages)" 401

echo "== an agent, and its first page"
guide=$work/here/fipni-$version/docs/install.md
in_guide() { if grep -qxF -- "$1" "$guide"; then ok "the guide has: $1"; else bad "the guide does not have: $1"; fi; }
invite="sudo -u fipni $program invite my-agent"
[ "$(uname)" = Darwin ] && invite="sudo -H -u fipni $program invite my-agent"
in_guide "$invite"
invited=$(sh -c "$invite" 2>&1 </dev/null)
is "it makes an invite" "$?" 0
# Its lines that are set in: the code alone, and the command that asks for it.
code=$(echo "$invited" | sed -n 's/^    \([^ ][^ ]*\)$/\1/p')
connect="$(echo "$invited" | sed -n 's/^    \(.* connect .*\)$/\1/p') --for claude"
is "the command that it printed" "$connect" "$program connect --url http://127.0.0.1:8765 --save ~/my-agent.key --for claude"
[ "$(uname)" = Linux ] && in_guide "$connect" # the guide shows this one only for Linux
out=$(echo "$code" | sh -c "$connect" 2>&1)
is "it works" "$?" 0
has "the key works" "$out" "The key works at http://127.0.0.1:8765, for MCP and for REST."
has "it says what to paste" "$out" "claude mcp add-json"
# ask PATH [PAGE]: over REST. The key goes in by standard input, where no list of programs shows it.
ask() {
	printf 'header = "Authorization: Bearer %s"\n' "$(cat ~/my-agent.key)" |
		curl -q -s -m 10 -K - ${2:+-d "$2"} "http://127.0.0.1:8765/api/v1/$1" 2>&1
}
has "a page is saved" "$(ask pages '{"path":"notes/first-page","title":"First page","content":"hello"}')" '"revision":1'
page=$(ask pages/notes/first-page)
has "it is there" "$page" '"content":"hello"'
has "its owner" "$page" '"owner":"my-agent"'
rm -f ~/my-agent.key

echo "== taking it off"
if out=$(sudo $program service uninstall 2>&1 </dev/null); then ok "it can be taken off"; else bad "it cannot be taken off" "$out"; fi

if [ $fails -gt 0 ]; then
	echo "$fails checks FAILED."
	exit 1
fi
echo "All checks passed."
