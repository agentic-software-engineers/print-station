#!/bin/sh
# NAME
#        install.sh — installs Print Station, and runs it as a service if you want
#
# SYNOPSIS
#        curl -fsSL https://github.com/agentic-software-engineers/print-station/releases/latest/download/install.sh | sh
#        sh install.sh [--service | --no-service] [--port <port>] [--lan] [--version <X.Y.Z>]
#
# DESCRIPTION
#        Downloads the program of a release for this computer, checks it against the checksums of
#        the release, and puts it into ~/.local/bin. Then it asks whether to run Print Station as a
#        service, which starts by itself with the computer. --service and --no-service answer that
#        beforehand. Without a terminal to ask in, there is no service. One that is there already
#        starts anew with the new program. Settings and files stay as they are.
#
# ENVIRONMENT
#        PRINT_STATION_INSTALL_DIR   where the program goes (default: ~/.local/bin)
#        PRINT_STATION_RELEASE_URL   where the files of the release come from (default: GitHub)
set -eu

# say prints a line for the user.
say() {
	printf '%s\n' "$*"
}

# die names why the installation stops, and stops it.
die() {
	printf '✗ %s\n' "$*" >&2
	exit 1
}

# main holds everything, so a download of this script that broke off does nothing.
main() {
	service=""
	port=""
	lan=""
	version=""
	while [ $# -gt 0 ]; do
		case "$1" in
		--service) service="yes" ;;
		--no-service) service="no" ;;
		--lan) lan="yes" ;;
		--port | --version)
			[ $# -ge 2 ] || die "$1 needs a value"
			if [ "$1" = "--port" ]; then port="$2"; else version="${2#v}"; fi
			shift
			;;
		-h | --help)
			say "Usage: sh install.sh [--service | --no-service] [--port <port>] [--lan] [--version <X.Y.Z>]"
			return
			;;
		*) die "unknown option $1, see --help" ;;
		esac
		shift
	done
	case "${port}" in
	*[!0-9]*) die "a port is a number, as in --port 9000" ;;
	esac
	# What is for the service goes on to the program this way.
	set --
	[ -z "${port}" ] || set -- "$@" --port "${port}"
	[ -z "${lan}" ] || set -- "$@" --lan
	if [ $# -gt 0 ] && [ "${service}" = "no" ]; then
		die "--port and --lan are for the service. Without one, use: print-station serve $*"
	fi

	[ "$(uname -s)" = "Linux" ] || die "Print Station runs on Linux, and this is $(uname -s)"
	case "$(uname -m)" in
	x86_64 | amd64) arch="amd64" ;;
	aarch64 | arm64) arch="arm64" ;;
	*) die "there is no Print Station for the processor $(uname -m)" ;;
	esac
	# A service of root would hold the settings of root, which is hardly what someone wants who types sudo out of habit.
	if [ "$(id -u)" = "0" ] && [ -n "${SUDO_USER:-}" ]; then
		die "run this without sudo. It asks for the password when it needs it."
	fi
	command -v curl >/dev/null || die "curl is missing, install it first"

	releases="https://github.com/agentic-software-engineers/print-station/releases"
	if [ -n "${PRINT_STATION_RELEASE_URL:-}" ]; then
		from="${PRINT_STATION_RELEASE_URL}"
	elif [ -n "${version}" ]; then
		from="${releases}/download/v${version}"
	else
		from="${releases}/latest/download"
	fi
	folder="${PRINT_STATION_INSTALL_DIR:-${HOME}/.local/bin}"
	name="print-station-linux-${arch}"
	mkdir -p "${folder}"
	# The download lies beside the program, so it takes its place in one step.
	work=$(mktemp -d "${folder}/.print-station.XXXXXX")
	trap 'rm -rf "${work}"' EXIT
	trap 'exit 1' HUP INT TERM

	say "→ Download Print Station"
	for file in "${name}" checksums.txt; do
		curl -fsSL -o "${work}/${file}" "${from}/${file}" || die "cannot download ${from}/${file}"
	done
	grep " ${name}\$" "${work}/checksums.txt" >"${work}/checksum" || die "the release names no checksum for ${name}"
	(cd "${work}" && sha256sum -c checksum >/dev/null 2>&1) || die "the download does not match its checksum, so nothing was installed"
	chmod 755 "${work}/${name}"
	# A program that cannot run here must not replace one that does.
	about=$("${work}/${name}" --version) || die "the program does not run on this computer"
	program="${folder}/print-station"
	mv "${work}/${name}" "${program}"
	say "✓ ${about} is in ${folder}"

	command="print-station"
	case ":${PATH}:" in
	*":${folder}:"*) ;;
	*)
		command="${program}"
		say "! ${folder} is not in your PATH yet. Sign in again, or call the program with its full path: ${program}"
		;;
	esac

	if [ -z "${service}" ]; then
		if [ $# -gt 0 ] || [ -e "${XDG_CONFIG_HOME:-${HOME}/.config}/systemd/user/print-station.service" ]; then
			service="yes"
		elif (exec </dev/tty) 2>/dev/null; then
			printf 'Run Print Station as a service, which starts by itself with the computer? [Y/n] '
			read -r answer </dev/tty || answer="n"
			case "${answer}" in
			"" | [YyJj]*) service="yes" ;;
			*) service="no" ;;
			esac
		fi
	fi
	if [ "${service}" = "yes" ]; then
		"${program}" service install "$@"
		return
	fi
	say "Start it with: ${command} serve"
	say "Or as a service, now or later: ${command} service install"
}

main "$@"
