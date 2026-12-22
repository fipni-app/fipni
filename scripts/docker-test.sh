#!/usr/bin/env bash
# Builds the container image and uses it for real, started with docker-compose.yml:
# what must work, and what must be refused. GitHub runs it with Docker at every push.
#
# Usage: scripts/docker-test.sh docker      (or: podman, which needs podman-compose)
#
# It needs Linux, curl and the internet (for the Go image and the libraries). It
# makes an image, a container, a network and a volume, all named fipni-test-NUMBER,
# and removes them at the end. A real Fipni in a container is not touched: the
# copy of docker-compose.yml it uses has another name, another port and its own
# volume. PLATFORM=linux/arm64 tries the image for another kind of processor, if
# this computer can run its programs.
set -euo pipefail
cd "$(dirname "$0")/.."

engine=${1:-}
case $engine in
docker) compose=(docker compose) ;;
# Podman puts a /tmp in a read-only container by itself, and Docker does not. It is
# left out here, so that nothing works only because of it.
podman) compose=(podman-compose --podman-run-args=--read-only-tmpfs=false) ;;
*)
	echo "Usage: scripts/docker-test.sh docker|podman" >&2
	exit 2
	;;
esac
id=fipni-test-$$
image=localhost/$id
port=$((20000 + RANDOM % 20000))
work=$(mktemp -d)
platform=(${PLATFORM:+--platform "$PLATFORM"})
fails=0

ok() { echo "   ok: $1"; }
bad() {
	echo "   FAILED: $1"
	[ -z "${2:-}" ] || sed 's/^/      /' <<<"$2" | head -20
	fails=$((fails + 1))
}
# has TITLE TEXT PART: PART must be in TEXT. is TITLE GOT WANT: they must be equal.
has() { if [[ $2 == *"$3"* ]]; then ok "$1"; else bad "$1 (no \"$3\")" "$2"; fi; }
is() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1: got \"$2\", want \"$3\""; fi; }

in_project() { "${compose[@]}" -p "$id" -f "$work/docker-compose.yml" "$@"; }
# once runs one Fipni command in a container of its own, for when Fipni is stopped.
once() { in_project run --rm fipni "$@" 2>&1 </dev/null || true; }
fipni() { "$engine" exec "$id" fipni "$@" 2>&1; }
logs() { "$engine" logs "$id" 2>&1; }
# ask NAME PATH [curl options]: the answer, and its number in brackets. NAME is what
# another computer calls this one; the connection always goes to 127.0.0.1.
ask() {
	local name=$1 path=$2
	shift 2
	curl -sS -m 20 --cacert "$work/cert" --connect-to "$name:$port:127.0.0.1:$port" -w ' [%{http_code}]' "$@" "https://$name:$port$path" 2>&1 || true
}
start() {
	in_project up -d >"$work/up" 2>&1 || { cat "$work/up"; exit 1; }
	for _ in $(seq 100); do
		[[ $(logs) == *"Secrets: "* ]] && return
		sleep 0.2
	done
	echo "Fipni did not start:"
	logs
	exit 1
}
cleanup() {
	in_project down -v >/dev/null 2>&1 || true
	"$engine" rm -f -v "$id-files" "$id-other" >/dev/null 2>&1 || true
	"$engine" rmi -f "$image" "$image-source" "$image-other" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

# The copy: were one of the three left as it is, a real install could be in the way.
# The whole list of ports is replaced, whatever is in it: a line that you added for
# your other computers would open the test to them, or collide with your own Fipni.
awk -v port="$port" '
	/^    ports:/ { print "    ports: [\"127.0.0.1:" port ":8766\"]"; skip = 1; next }
	skip && /^(     |    -|    #|[ \t]*$)/ { next }
	{ skip = 0; print }' docker-compose.yml |
	sed -e "s|ghcr.io/fipni-app/fipni:latest|$image|" -e "s|container_name: fipni$|container_name: $id|" >"$work/docker-compose.yml"
for part in "image: $image" "container_name: $id" "ports: [\"127.0.0.1:$port:8766\"]"; do
	grep -qF "$part" "$work/docker-compose.yml" || { echo "docker-compose.yml has changed: cannot put in \"$part\""; exit 1; }
done

echo "== build"
# From a copy of the source with things in it that must never get into an image.
mkdir -p "$work/source/data"
git ls-files -co --exclude-standard -z | xargs -0 cp --parents -t "$work/source" 2>/dev/null || true
for planted in .env planted.key planted.txt data/planted.key; do echo planted >"$work/source/$planted"; done
"$engine" build "${platform[@]}" --build-arg VERSION=v0-test -t "$image" "$work/source" >"$work/build" 2>&1 || { tail -30 "$work/build"; exit 1; }
"$engine" build "${platform[@]}" --target build -t "$image-source" "$work/source" >"$work/build" 2>&1 || { tail -30 "$work/build"; exit 1; }
is "only the source is used for it" "$("$engine" run --rm "${platform[@]}" "$image-source" ls -A /src | xargs)" "LICENSE NOTICES cmd go.mod go.sum internal presets"
"$engine" create --name "$id-files" "${platform[@]}" "$image" >/dev/null
# What the engine itself puts in every container is left out: empty places for its own files.
is "nothing but Fipni and its licenses is in it" "$("$engine" export "$id-files" | tar -t | sed 's|^\./||' |
	grep -vE '/$|^(\.dockerenv|dev/.*|proc|sys|run/.*|etc/(hostname|hosts|mtab|resolv\.conf))$' | sort | xargs)" "LICENSE NOTICES usr/local/bin/fipni"
is "the version is in the program" "$("$engine" run --rm "${platform[@]}" "$image" version 2>&1)" "Fipni version v0-test"
# The image for the other kind of processor is built here too, while the rest goes on:
# that needs no such computer. The number is how a program file names its processor.
case $(uname -m) in
x86_64) other=arm64 machine=00b7 ;;
*) other=amd64 machine=003e ;;
esac
"$engine" build --platform "linux/$other" -t "$image-other" "$work/source" >"$work/other" 2>&1 &
building=$!

echo "== before the setup command, nobody can connect"
start
has "the log says so" "$(logs)" "Only this computer can connect."
is "no answer from outside the container" "$(curl -sSk -m 5 -o /dev/null -w '%{http_code}' "https://127.0.0.1:$port/" 2>/dev/null || true)" "000"
in_project down >/dev/null 2>&1

echo "== setup, and a first agent"
has "a public address is refused" "$(once setup apply --network-listen 0.0.0.0:8766 --network-names localhost,203.0.113.7)" "nor a private address"
has "setup apply saves the answers" "$(once setup apply --network-listen 0.0.0.0:8766 --network-names localhost,mypc,192.168.77.20)" "network_names: none -> localhost, mypc, 192.168.77.20"
start
"$engine" cp "$id:/data/fipni/tls/cert.pem" - | tar -xO >"$work/cert"
for name in localhost 127.0.0.1 mypc 192.168.77.20; do
	has "encrypted, and trusted as $name; without a key, 401" "$(ask $name /api/v1/pages)" "[401]"
done
has "the certificate is not good for an address nobody gave" "$(ask 192.168.77.21 /api/v1/pages)" "[000]"
is "without the certificate a program refuses to connect" "$(curl -sS -m 5 -o /dev/null -w '%{http_code}' "https://localhost:$port/" 2>/dev/null || true)" "000"
has "unencrypted is refused" "$(curl -sS -m 5 -w ' [%{http_code}]' "http://localhost:$port/api/v1/pages" 2>&1 || true)" "[400]"
fipni invite bot | grep -o 'fipni_invite_[0-9a-f]*' | head -1 | sed 's/.*/{"code":"&"}/' >"$work/code"
key=$(ask localhost /api/v1/join --data-binary "@$work/code" | sed -nE 's/.*"key": ?"([^"]+)".*/\1/p')
printf 'Authorization: Bearer %s\nContent-Type: application/json\nAccept: application/json, text/event-stream\n' "$key" >"$work/key"
with_key() { ask "$1" "$2" -H "@$work/key" "${@:3}"; }
# Six long pages, so that a rewrite of the database needs temporary files.
for n in 1 2 3 4 5 6; do
	{ printf '{"path":"big/%s","title":"Big %s","content":"line one\\n' $n $n; head -c 600000 /dev/urandom | base64 -w 76 | sed 's/$/\\n/' | tr -d '\n'; printf '"}'; } >"$work/page"
	saved=$(with_key localhost /api/v1/pages --data-binary "@$work/page" -o /dev/null)
	[[ $saved == *"[201]"* || $saved == *"[200]"* ]] || bad "saving page $n" "$saved"
done
has "a page can be read back" "$(with_key 192.168.77.20 /api/v1/pages/big/6 | tail -c 300)" "[200]"
has "MCP lists its tools" "$(with_key 192.168.77.20 /mcp -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}')" "create_page"
has "a web password can be set" "$(printf 'only-for-this-test\n' | "$engine" exec -i "$id" fipni web password --user admin 2>&1)" "admin"
has "the login page answers" "$(ask localhost /web/login)" "[200]"
has "a backup is made" "$(fipni backup)" "/data/fipni-backups/"
# An invite lasts a day, so it shows the clock. JST-9 is Tokyo for a computer without
# a list of time zones, as Fipni must not need one. A minute may pass in between.
now=$(TZ=JST-9 date -d '+24 hours' '+%F %H:%M') told=$("$engine" exec -e TZ=Asia/Tokyo "$id" fipni invite clock 2>&1)
[[ $told == *"$now"* ]] || now=$(TZ=JST-9 date -d '+24 hours' '+%F %H:%M')
has "TZ sets the clock that people see" "$told" "until $now"

echo "== what it may do"
process=$("$engine" inspect --format '{{.State.Pid}}' "$id")
status=$(cat "/proc/$process/status")
user=$(awk '/^Uid:/{print $2}' <<<"$status")
if [ "$user" != 0 ] && [ "$user" != "$(id -u)" ]; then ok "it runs as a user of its own ($user on this computer)"; else bad "it runs as user $user"; fi
is "it has none of the administrator's powers, and can get none" "$(awk '/^(CapPrm|CapEff|CapBnd|NoNewPrivs):/{print $2}' <<<"$status" | xargs)" "0000000000000000 0000000000000000 0000000000000000 1"
is "it is open only at 127.0.0.1, and only encrypted" "$("$engine" port "$id")" "8766/tcp -> 127.0.0.1:$port"
network=$("$engine" inspect --format '{{range $name, $_ := .NetworkSettings.Networks}}{{$name}}{{end}}' "$id")
address=$("$engine" inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$id")
beside() { "$engine" run --rm "${platform[@]}" --network "$network" "$image-source" wget -T 5 -O /dev/null --no-check-certificate "$1" 2>&1 || true; }
has "a container beside it reaches the encrypted address" "$(beside "https://$address:8766/api/v1/pages")" "401"
has "but not the unencrypted one" "$(beside "http://$address:8765/api/v1/pages")" "refused"
if [[ $(logs) == *"approvals are not protected"* ]]; then bad "Fipni could change its own program" "$(logs)"; else ok "Fipni cannot change its own program"; fi
has "as the administrator it does not start" "$("$engine" run --rm "${platform[@]}" --user 0:0 "$image" 2>&1 || true)" "Do not run fipni as the administrator"

echo "== a restart, and a new container on the same volume"
"$engine" restart "$id" >/dev/null 2>&1
for _ in $(seq 100); do [[ $(ask localhost /api/v1/pages) == *"[401]"* ]] && break; sleep 0.2; done
has "after a restart, the page and the key are there" "$(with_key localhost /api/v1/pages/big/1 | tail -c 300)" "[200]"
from=$SECONDS
"$engine" stop -t 75 "$id" >/dev/null 2>&1
is "a stop is a clean one" "$("$engine" inspect --format '{{.State.ExitCode}}' "$id") $((SECONDS - from < 20))" "0 1"
has "and says so" "$(logs)" "Fipni stopped."
in_project down >/dev/null 2>&1
if "$engine" container inspect "$id" >/dev/null 2>&1; then bad "the container is still there after down"; else ok "the container is gone"; fi
# Now that Fipni is stopped: commands that want that.
has "a redaction, which rewrites the database, has room for its temporary files" "$(once redact --revision 1 --line 1 --yes big/1)" "Done"
has "an export goes to the volume" "$(once export /data/copy)" "/data/copy"
has "and nowhere else" "$(once export /copy)" "read-only file system"
start
has "a new container has the page, and takes the same key and certificate" "$(with_key mypc /api/v1/pages/big/2 | tail -c 300)" "[200]"
has "and the backups" "$(fipni backups)" "-manual.zip"
has "its files and database agree" "$(logs)" "Check passed"

echo "== the other kind of processor"
if wait $building; then
	"$engine" create --name "$id-other" --platform "linux/$other" "$image-other" >/dev/null
	is "its image is built here, with a program for linux/$other" "$("$engine" cp "$id-other:/usr/local/bin/fipni" - | tar -xO | od -An -tx2 -j18 -N2 | xargs)" "$machine"
else
	bad "its image could not be built" "$(tail -20 "$work/other")"
fi

echo
if [ "$fails" -gt 0 ]; then
	echo "$fails failed."
	exit 1
fi
echo "All of it works as it should, with $engine${PLATFORM:+ for $PLATFORM}."
