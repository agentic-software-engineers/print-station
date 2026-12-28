#!/bin/sh
# NAME
#        install.sh — installs Print Station from this code, uses its service and removes it again
#
# SYNOPSIS
#        sh test/install.sh
#
# DESCRIPTION
#        Builds the program, serves it like a release, and runs the installer against it. Needs
#        systemd and sudo without a password, and changes the computer it runs on: it is made for
#        the computers of GitHub that live for one run.
set -eu

[ -n "${CI:-}" ] || {
	echo "this changes the computer it runs on, so it only runs with CI=1" >&2
	exit 1
}

work=$(mktemp -d)
arch=$(go env GOARCH)
export PRINT_STATION_RELEASE_URL="file://${work}"
program="${HOME}/.local/bin/print-station"

# want fails unless a text has a part in it.
want() {
	case "$1" in
	*"$2"*) ;;
	*)
		printf 'want "%s" in:\n%s\n' "$2" "$1" >&2
		journalctl --user -u print-station --no-pager >&2 || true
		exit 1
		;;
	esac
}

CGO_ENABLED=0 go build -ldflags "-X main.version=1.2.3" -o "${work}/print-station-linux-${arch}" ./cmd/print-station
(cd "${work}" && sha256sum "print-station-linux-${arch}" >checksums.txt)

echo "== only the program"
said=$(sh install.sh --no-service)
want "${said}" "print-station 1.2.3 is in"
if systemctl --user cat print-station >/dev/null 2>&1; then exit 1; fi

echo "== the service"
said=$(sh install.sh --service --port 9123)
want "${said}" "starts by itself with the computer"
want "${said}" ":9123"
want "${said}" "https://localhost:9123"
want "${said}" "The setup code is "
want "$(loginctl show-user "$(id -un)" --property=Linger)" "Linger=yes"
curl -fsSk https://127.0.0.1:9123/api/state

echo "== the setup and a new version, which keeps the port and the password"
code=$(printf '%s' "${said}" | sed -n 's/.*The setup code is //p')
curl -fsSk -d "{\"code\":\"${code}\",\"password\":\"only for this test\"}" https://127.0.0.1:9123/api/setup
said=$(sh install.sh </dev/null)
want "${said}" ":9123"
case "${said}" in *"setup code"*)
	echo "the setup is asked for again" >&2
	exit 1
	;;
esac
want "$(curl -fsSk https://127.0.0.1:9123/api/state)" '"ready":true'

echo "== the whole network, which a new version keeps"
want "$(sh install.sh --lan)" "Print Station runs at https://"
curl -fsSk "https://$(hostname -I | cut -d' ' -f1):9123/api/state"
case "$(sh install.sh </dev/null)" in *"Only this computer"*)
	echo "a new version closes the page to the network" >&2
	exit 1
	;;
esac
want "$("${program}" service install --lan=false)" "https://localhost:9123"
if curl -fsSk "https://$(hostname -I | cut -d' ' -f1):9123/api/state"; then
	echo "the page is still open to the network" >&2
	exit 1
fi

echo "== a crash"
# The starts above came quickly, and systemd refuses a sixth one within ten seconds.
systemctl --user reset-failed print-station
systemctl --user kill --signal=KILL print-station
sleep 8
want "$("${program}" service status)" ":9123"

echo "== a taken port leaves the service as it was"
if "${program}" service install --port 22; then exit 1; fi
want "$("${program}" service status)" ":9123"

echo "== a broken download changes nothing"
echo x >>"${work}/print-station-linux-${arch}"
if sh install.sh --no-service; then exit 1; fi
want "$("${program}" --version)" "1.2.3"

echo "== the end"
want "$("${program}" uninstall)" "still in"
[ ! -e "${program}" ]
if systemctl --user is-active --quiet print-station; then exit 1; fi
[ -s "${HOME}/.config/print-station/config.json" ]
echo "✓ all of it works"
