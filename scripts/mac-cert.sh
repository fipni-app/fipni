#!/usr/bin/env bash
# Asks the Mac's own python3 and openssl whether they trust Fipni's certificate.
# They are built on LibreSSL, and refused every certificate that Fipni made
# before 2026-12-22 (internal/tlscert says why). Run on a Mac by
# .github/workflows/macos.yml; it needs no internet.
#
# Usage: scripts/mac-cert.sh NEW OLD
#
#   NEW  the fipni program to check: its certificate must be trusted
#   OLD  a fipni program from before 2026-12-22: its certificate must be REFUSED.
#        If it is trusted, this computer does not have the problem, and that NEW
#        is trusted shows nothing.
#
# The Mac's own curl never minded the old certificate. It is asked too: that it
# trusts both shows that both servers work, so a refusal is about the certificate.
set -euo pipefail

if [ $# -ne 2 ]; then
	echo "Usage: scripts/mac-cert.sh NEW OLD" >&2
	exit 2
fi

# The computer's own programs, by their full path: a newer one from Homebrew
# would not have the problem.
python=/usr/bin/python3 openssl=/usr/bin/openssl curl=/usr/bin/curl

echo "== the programs"
if [ -x /usr/bin/sw_vers ]; then /usr/bin/sw_vers; fi
echo "python3: $("$python" -c 'import ssl, sys; print(sys.version.split()[0], "with", ssl.OPENSSL_VERSION)')"
echo "openssl: $("$openssl" version)"
echo "curl:    $("$curl" --version | sed -n 1p)"

work=$(mktemp -d)
server=""
cleanup() {
	if [ -n "$server" ]; then kill "$server" 2>/dev/null || true; fi
	rm -rf "$work"
}
trap cleanup EXIT

wrong=0
# expect PROGRAM WANTED SAID: SAID starts with "trusted" or "refused", or it is
# an answer of another kind, which is never what was wanted.
expect() {
	case "$3" in
	"$2"*) echo "   ok     $1: $3" ;;
	*)
		echo "   WRONG  $1: $3 (wanted: $2)"
		wrong=$((wrong + 1))
		;;
	esac
}

# ask PROGRAM ADDRESS CERT: whether that program trusts the server at ADDRESS,
# given CERT. Without a key, Fipni answers 401, so 401 means "connected".
ask() {
	case "$1" in
	python3)
		"$python" -I - "$2" "$3" <<'PYTHON' 2>&1 || true
import http.client, ssl, sys
context = ssl.create_default_context(cafile=sys.argv[2])
connection = http.client.HTTPSConnection(sys.argv[1], context=context, timeout=20)
try:
    connection.request("GET", "/api/v1/pages")
    status = connection.getresponse().status
    print("trusted, and Fipni answered 401" if status == 401 else "answered %d" % status)
except ssl.SSLCertVerificationError as e:
    print("refused:", e.verify_code, e.verify_message)
PYTHON
		;;
	openssl)
		# It goes on after a refusal and says what it found: 0 means trusted.
		"$openssl" s_client -connect "$2" -CAfile "$3" </dev/null 2>&1 | awk '
			/Verify return code: / && !found {
				found = 1
				sub(/^.*Verify return code: /, "")
				print ($1 == "0" ? "trusted: " : "refused: ") $0
			}
			END { if (!found) print "no answer about the certificate" }' || true
		;;
	curl)
		local status code=0
		status=$("$curl" -q -s --noproxy '*' --max-time 20 --cacert "$3" -o /dev/null -w '%{http_code}' "https://$2/api/v1/pages") || code=$?
		if [ "$status" = 401 ]; then
			echo "trusted, and Fipni answered 401"
		elif [ "$code" = 60 ]; then # curl's number for "the certificate is not trusted"
			echo "refused: curl error 60"
		else
			echo "error $code, answer $status"
		fi
		;;
	esac
}

# try NAME FIPNI WANTED: starts a throwaway Fipni with an encrypted address that
# only this computer reaches, and asks each program.
try() {
	local data="$work/$1" address=""
	echo "== the $1 certificate"
	mkdir -m 700 "$data"
	echo '{"listen":"127.0.0.1:0","network_listen":"127.0.0.1:0"}' >"$data/config.json"
	FIPNI_LANG=en "$2" serve --data "$data" >"$work/$1.log" 2>&1 &
	server=$!
	for _ in $(seq 100); do
		address=$(sed -n 's|.*https://\(127\.0\.0\.1:[0-9]*\).*|\1|p' "$work/$1.log" | sed -n 1p)
		if [ -n "$address" ]; then break; fi
		sleep 0.2
	done
	if [ -z "$address" ]; then
		echo "Fipni did not start:" >&2
		cat "$work/$1.log" >&2
		exit 1
	fi
	local cert="$data/tls/cert.pem"
	"$openssl" x509 -in "$cert" -noout -text | grep -A1 -E 'X509v3 (Key Usage|Extended Key Usage|Basic Constraints)' | grep -v '^--' || true
	expect curl trusted "$(ask curl "$address" "$cert")"
	expect python3 "$3" "$(ask python3 "$address" "$cert")"
	expect openssl "$3" "$(ask openssl "$address" "$cert")"
	kill "$server" || true
	wait "$server" || true
	server=""
}

try new "$1" trusted
try old "$2" refused

if [ "$wrong" -ne 0 ]; then
	echo "Not as wanted: $wrong of the answers above." >&2
	echo "If that is only the old certificate being trusted, look at the versions: these programs may no" >&2
	echo "longer have the problem, and then this check shows nothing about Fipni's certificate." >&2
	exit 1
fi
echo "The Mac's own programs trust the new certificate, and refuse the old one."
