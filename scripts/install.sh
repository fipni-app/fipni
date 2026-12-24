#!/bin/sh
# Gets a ready-made Fipni for Linux or a Mac: downloads it, checks it, and unpacks it into
# a new folder, fipni-VERSION, right where you are. It installs nothing, starts nothing and
# asks for no password. At the end it shows the command that installs Fipni, for you to type.
#
#   curl --proto '=https' -fsSL https://github.com/fipni-app/fipni/releases/latest/download/install.sh | sh
#
# Another version than the newest: put FIPNI_VERSION=v0.1.0 before "sh".
# In Spanish: put FIPNI_LANG=es there, if your system does not speak it already.
#
# The check: the release has a list of checksums (SHA-256), and the download must be the
# file that the list describes. That finds a download that is damaged or was exchanged. It
# does not help against someone who can change the release itself, list and all.
#
# When anything is wrong, it says so, stops, and leaves nothing behind.
# The guide: https://github.com/fipni-app/fipni/blob/main/docs/install.md
# On Windows it is another script, install.ps1.

# All of it is one function, which is called in the last line. So a script that arrived
# only in part does nothing.
main() {
	set -eu

	# The language, as Fipni itself finds it (internal/i18n/i18n.go).
	lang=${FIPNI_LANG:-${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}}
	case $lang in
	[eE][sS] | [eE][sS][._-]*) lang=es ;;
	*) lang=en ;;
	esac

	# Where the releases are. FIPNI_DOWNLOADS is for trying a release that is not published
	# yet, from this computer itself and from nowhere else. It is said loudly, as the checksums
	# come from the same place, so they say nothing about where that is.
	from=${FIPNI_DOWNLOADS:-https://github.com/fipni-app/fipni/releases}
	protocol='=https'
	if [ -n "${FIPNI_DOWNLOADS:-}" ]; then
		port=
		case $from in http://127.0.0.1:*) port=${from#http://127.0.0.1:} port=${port%%/*} ;; esac
		case $port in
		'' | *[!0-9]*)
			fail "FIPNI_DOWNLOADS is only for trying a release from this computer itself, like http://127.0.0.1:8000. To get Fipni from GitHub, take it away: unset FIPNI_DOWNLOADS" \
				"FIPNI_DOWNLOADS es solo para probar una versión desde este mismo ordenador, como http://127.0.0.1:8000. Para descargar Fipni de GitHub, quítalo: unset FIPNI_DOWNLOADS"
			;;
		esac
		protocol='=http'
	fi
	not_github

	version=${FIPNI_VERSION:-}
	case $version in
	'') list=$from/latest/download/SHA256SUMS ;;
	*[!0-9a-z.-]*) wrong_version ;;
	v[0-9]*) list=$from/download/$version/SHA256SUMS ;;
	*) wrong_version ;;
	esac

	# Which kind of computer this is.
	processor=$(uname -m)
	case $(uname -s) in
	Linux) system=linux ;;
	Darwin)
		system=macos
		# In a window that runs as on an Intel Mac, a Mac with Apple silicon says x86_64.
		if [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then processor=arm64; fi
		;;
	*)
		fail "This script is for Linux and Macs. For Windows there is another one; for other systems, build Fipni from its source: https://github.com/fipni-app/fipni/blob/main/docs/install.md" \
			"Este script es para Linux y Mac. Para Windows hay otro; para otros sistemas, compila Fipni desde su código fuente: https://github.com/fipni-app/fipni/blob/main/docs/es/install.md"
		;;
	esac
	case $processor in
	x86_64 | amd64) processor=amd64 ;;
	aarch64 | arm64) processor=arm64 ;;
	*)
		fail "There is no ready-made Fipni for this processor ($processor). It can be built from its source: https://github.com/fipni-app/fipni/blob/main/docs/install.md" \
			"No hay un Fipni ya hecho para este procesador ($processor). Se puede compilar desde su código fuente: https://github.com/fipni-app/fipni/blob/main/docs/es/install.md"
		;;
	esac

	for tool in curl tar gzip; do
		command -v "$tool" >/dev/null 2>&1 ||
			fail "This script needs $tool, which is not on this computer." "Este script necesita $tool, que no está en este ordenador."
	done
	if command -v sha256sum >/dev/null 2>&1; then
		checksum=sha256sum
	elif command -v shasum >/dev/null 2>&1; then
		checksum='shasum -a 256'
	else
		fail "This computer has no program to check the download with (sha256sum or shasum), so nothing was downloaded." \
			"Este ordenador no tiene ningún programa para comprobar la descarga (sha256sum o shasum), así que no se ha descargado nada."
	fi

	# A folder for the work, here, so that the last step only gives new names. It is deleted
	# however this ends.
	work=$(mktemp -d ./.fipni-download-XXXXXX 2>/dev/null) ||
		fail "Cannot make a folder here ($(pwd)). Go to a folder of your own first: cd" "No se puede crear una carpeta aquí ($(pwd)). Ve antes a una carpeta tuya: cd"
	trap 'rm -rf "$work"' EXIT
	trap 'exit 1' HUP INT TERM

	# The list says which version it is for, and which checksum the archive must have.
	get "$list" "$work/SHA256SUMS"
	line=$(grep -E "^[0-9a-f]{64}  fipni-v[0-9][0-9a-z.-]*-$system-$processor\.tar\.gz\$" "$work/SHA256SUMS" || true)
	if [ "$(printf '%s\n' "$line" | wc -l)" -ne 1 ] || [ -z "$line" ]; then
		fail "The list of checksums has no single line for this computer ($system-$processor), so nothing can be checked: $list" \
			"La lista de sumas de comprobación no tiene una única línea para este ordenador ($system-$processor), así que no se puede comprobar nada: $list"
	fi
	wanted=${line%% *}
	archive=${line##* }
	found=${archive#fipni-}
	found=${found%"-$system-$processor.tar.gz"}
	if [ -n "$version" ] && [ "$version" != "$found" ]; then
		fail "The list of checksums is for $found, not for $version: $list" "La lista de sumas de comprobación es de $found, no de $version: $list"
	fi
	version=$found
	folder=fipni-$version
	if [ -e "$folder" ] || [ -L "$folder" ]; then here_already; fi

	say "Downloading Fipni $version ($system-$processor)..." "Descargando Fipni $version ($system-$processor)..."
	get "$from/download/$version/$archive" "$work/archive"
	sum=$($checksum <"$work/archive")
	if [ "${sum%% *}" != "$wanted" ]; then
		fail "THE CHECKSUM IS WRONG. The download is damaged, or it is not the file that belongs there. It was deleted, and nothing was unpacked. Try again; if it stays so, tell us: https://github.com/fipni-app/fipni/issues" \
			"LA SUMA DE COMPROBACIÓN NO COINCIDE. La descarga está dañada, o no es el archivo que debería ser. Se ha borrado, y no se ha desempaquetado nada. Inténtalo otra vez; si sigue igual, avísanos: https://github.com/fipni-app/fipni/issues"
	fi

	tar -xzof "$work/archive" -C "$work"
	# It must start here, too. Fipni says its version and does nothing else.
	says=$("$work/$folder/fipni" version 2>&1) || says=
	case $says in
	*" $version") ;;
	*)
		fail "The download is right, but this Fipni does not start on this computer. Nothing was kept." \
			"La descarga es correcta, pero este Fipni no arranca en este ordenador. No se ha guardado nada."
		;;
	esac
	# Something may have the name by now. "mv" would put Fipni inside it, and "mkdir" refuses.
	(umask go-w && mkdir "$folder" 2>/dev/null) || here_already
	trap 'rm -rf "$work" "$folder"' EXIT
	mv "$work/$folder"/* "$folder/"
	trap 'rm -rf "$work"' EXIT

	icon='' icono=''
	if [ $system = linux ]; then
		icon="
There is an icon for your desktop too, fipni-tray, in the same folder. Its guide: $folder/docs/tray.md"
		icono="
También hay un icono para tu escritorio, fipni-tray, en la misma carpeta. Su guía: $folder/docs/es/tray.md"
	fi
	sudo='sudo '
	if [ "$(id -u)" = 0 ]; then sudo=; fi
	say "The checksum is right. Fipni $version is in $(pwd)/$folder. Nothing is installed yet.

To install it, or to upgrade the one that is installed (make a backup first), type:

  cd $folder
  $sudo./fipni service install

That gives Fipni a user of its own, so that agents cannot approve their own changes. The guide,
also for a simpler way without sudo: $folder/docs/own-user.md$icon" \
		"La suma de comprobación coincide. Fipni $version está en $(pwd)/$folder. Todavía no hay nada instalado.

Para instalarlo, o para actualizar el que ya está instalado (haz antes una copia de seguridad), escribe:

  cd $folder
  $sudo./fipni service install

Eso le da a Fipni un usuario propio, para que los agentes no puedan aprobar sus propios cambios. La guía,
también para una manera más sencilla, sin sudo: $folder/docs/es/own-user.md$icono"
	not_github
}

# say ENGLISH SPANISH; fail is the same, and ends the script.
say() {
	if [ "$lang" = es ]; then printf '%s\n' "$2"; else printf '%s\n' "$1"; fi
}
fail() {
	say "$1" "$2" >&2
	exit 1
}
# not_github warns when this is no release from GitHub, first and last.
not_github() {
	if [ -z "${FIPNI_DOWNLOADS:-}" ]; then return; fi
	say "
ATTENTION: this does NOT come from GitHub, but from $from
as FIPNI_DOWNLOADS is set. If that was not you, stop here and install nothing.
" "
ATENCIÓN: esto NO viene de GitHub, sino de $from
porque FIPNI_DOWNLOADS tiene un valor. Si no has sido tú, para aquí y no instales nada.
"
}
here_already() {
	fail "$folder is here already ($(pwd)). Delete it or give it another name, or go to another folder." \
		"$folder ya está aquí ($(pwd)). Bórralo o cámbiale el nombre, o ve a otra carpeta."
}
wrong_version() {
	fail "FIPNI_VERSION must be like v0.1.0." "FIPNI_VERSION debe ser como v0.1.0."
}
# get ADDRESS FILE. curl says itself what went wrong. It follows GitHub to where the files
# are, but never to an address without encryption.
get() {
	curl -fsSL --proto "$protocol" --connect-timeout 20 --retry 2 -o "$2" "$1" ||
		fail "The download did not work: $1" "La descarga no ha funcionado: $1"
}

main
