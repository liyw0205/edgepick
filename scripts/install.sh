#!/bin/sh
set -eu
umask 077

repo=liyw0205/edgepick
install_dir=
data_dir=${EDGEPICK_DATA_DIR:-}
version=
start=0
systemd=1

usage() {
	printf '%s\n' 'Usage: install.sh [--install-dir PATH] [--data-dir PATH] [--version TAG] [--start] [--no-systemd]'
}

while [ "$#" -gt 0 ]; do
	case "$1" in
		--install-dir|--data-dir|--version)
			[ "$#" -ge 2 ] && [ -n "$2" ] || { usage >&2; exit 2; }
			case "$1" in
				--install-dir) install_dir=$2 ;;
				--data-dir) data_dir=$2 ;;
				--version) version=$2 ;;
			esac
			shift 2
			;;
		--start) start=1; shift ;;
		--no-systemd) systemd=0; shift ;;
		-h|--help) usage; exit 0 ;;
		*) printf 'Unknown option: %s\n' "$1" >&2; usage >&2; exit 2 ;;
	esac
done

validate_tag() {
	case "$1" in v[0-9]*.[0-9]*.[0-9]*) ;; *) return 1 ;; esac
	case "$1" in *[!v0-9A-Za-z.+-]*) return 1 ;; esac
	body=${1#v}
	major=${body%%.*}
	rest=${body#*.}
	minor=${rest%%.*}
	patch=${rest#*.}
	patch=${patch%%[-+]*}
	for part in "$major" "$minor" "$patch"; do case "$part" in ''|*[!0-9]*) return 1 ;; esac; done
	[ "${#1}" -le 64 ]
}

machine=$(uname -m)
system=$(uname -s)
os_flavor=$(uname -o 2>/dev/null || true)
android=0
if [ -n "${PREFIX:-}" ] && case "$PREFIX" in *com.termux*|*/termux/*) true ;; *) false ;; esac; then
	android=1
elif [ "$os_flavor" = Android ] || { [ -x /system/bin/getprop ] && [ "$os_flavor" != Linux ]; }; then
	android=1
fi

case "$machine" in
	x86_64|amd64) arch=amd64 ;;
	aarch64|arm64) arch=arm64 ;;
	armv7l|armv7) arch=armv7 ;;
	*) printf 'Unsupported machine architecture: %s\n' "$machine" >&2; exit 1 ;;
esac

if [ "$android" -eq 1 ]; then
	[ "$arch" = arm64 ] || { printf '%s\n' 'Only Android arm64/Termux is supported.' >&2; exit 1; }
	target=android-arm64-termux
	binary=edgepick
else
	case "$system" in
		Linux)
			case "$arch" in amd64) target=linux-amd64 ;; arm64) target=linux-arm64 ;; armv7) target=linux-armv7 ;; *) exit 1 ;; esac
			binary=edgepick
			;;
		Darwin)
			case "$arch" in amd64|arm64) target="darwin-$arch" ;; *) exit 1 ;; esac
			binary=edgepick
			;;
		*) printf 'Unsupported operating system: %s\n' "$system" >&2; exit 1 ;;
	esac
fi

if [ -z "$install_dir" ]; then
	if [ "$android" -eq 1 ]; then
		install_dir=${PREFIX:?Termux PREFIX is not set}
	elif [ "$(id -u)" -eq 0 ]; then
		install_dir=/usr/local
	else
		: "${HOME:?HOME is not set}"
		install_dir=$HOME/.local
	fi
fi

if [ -z "$data_dir" ]; then
	if [ "$android" -eq 0 ] && [ "$system" = Linux ]; then
		if [ "$(id -u)" -eq 0 ]; then
			data_dir=/var/lib/edgepick
		else
			case "${XDG_DATA_HOME:-}" in /*) data_dir=$XDG_DATA_HOME/edgepick ;; *) data_dir=${HOME:?HOME is not set}/.local/share/edgepick ;; esac
		fi
		if [ ! -f "$data_dir/config.json" ]; then
			for legacy in "$PWD/.cfip" "$install_dir/bin/.cfip" "$install_dir/.cfip"; do
				if [ -f "$legacy/config.json" ]; then
					printf 'Legacy data found: %s. Install with --data-dir "%s" --no-systemd, stop the old service, then use edgepick data migrate --from "%s".\n' "$legacy" "$legacy" "$legacy" >&2
					exit 1
				fi
			done
		fi
	else
		data_dir=$PWD/.cfip
	fi
fi

if [ -z "$version" ]; then
	api=https://api.github.com/repos/$repo/releases/latest
else
	validate_tag "$version" || { printf '%s\n' 'Invalid release tag.' >&2; exit 2; }
	api="https://api.github.com/repos/$repo/releases/tags/$version"
fi

mkdir -p "$install_dir/bin"
install_dir=$(cd "$install_dir" && pwd -P)
case "$data_dir" in /*) ;; *) data_dir=$PWD/$data_dir ;; esac
destination=$install_dir/bin/$binary
if [ -L "$install_dir/bin" ] || [ -L "$destination" ]; then
	printf '%s\n' 'Refusing to replace a symbolic-link installation.' >&2
	exit 1
fi
if [ -f "$destination" ] && "$destination" --data-dir "$data_dir" status >/dev/null 2>&1; then
	printf '%s\n' 'Service is running. Use edgepick update install, or stop it before reinstalling.' >&2
	exit 1
fi
tmp=$(mktemp -d "$install_dir/.edgepick-install.XXXXXX")
cleanup() { rm -rf "$tmp"; }
trap cleanup EXIT HUP INT TERM

download() {
	url=$1
	dest=$2
	if command -v curl >/dev/null 2>&1; then
		curl -fLsS --proto '=https' --proto-redir '=https' --max-filesize 134217728 --connect-timeout 15 --max-time 180 -H 'Accept: application/vnd.github+json' -H 'User-Agent: EdgePick-installer' "$url" -o "$dest"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -T 180 --header='Accept: application/vnd.github+json' --header='User-Agent: EdgePick-installer' -O "$dest" "$url"
	else
		printf '%s\n' 'curl or wget is required.' >&2
		return 1
	fi
}

download "$api" "$tmp/release.json" || { printf '%s\n' 'Could not read the GitHub Release.' >&2; exit 1; }
tag=$(sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' "$tmp/release.json" | sed -n '1p')
validate_tag "$tag" || { printf '%s\n' 'Release response has no valid tag_name.' >&2; exit 1; }
if [ -n "$version" ] && [ "$tag" != "$version" ]; then
	printf 'Requested %s, received %s.\n' "$version" "$tag" >&2
	exit 1
fi
asset=edgepick-$target.zip
base=https://github.com/$repo/releases/download/$tag
download "$base/SHA256SUMS" "$tmp/SHA256SUMS" || { printf '%s\n' 'Release SHA256SUMS is missing.' >&2; exit 1; }
download "$base/$asset" "$tmp/$asset" || { printf 'Release asset missing: %s\n' "$asset" >&2; exit 1; }
expected=$(awk -v file="$asset" '$2==file || $2=="*" file {print $1}' "$tmp/SHA256SUMS")
case "$expected" in
	*[!0-9a-fA-F]*|"") printf '%s\n' 'No valid checksum entry for this platform.' >&2; exit 1 ;;
esac
[ "${#expected}" -eq 64 ] || { printf '%s\n' 'Invalid SHA-256 checksum length.' >&2; exit 1; }
if command -v sha256sum >/dev/null 2>&1; then
	actual=$(sha256sum "$tmp/$asset" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
	actual=$(shasum -a 256 "$tmp/$asset" | awk '{print $1}')
elif command -v busybox >/dev/null 2>&1 && busybox sha256sum "$tmp/$asset" >/dev/null 2>&1; then
	actual=$(busybox sha256sum "$tmp/$asset" | awk '{print $1}')
else
	printf '%s\n' 'A SHA-256 utility is required.' >&2
	exit 1
fi
[ "$(printf '%s' "$actual" | tr 'A-F' 'a-f')" = "$(printf '%s' "$expected" | tr 'A-F' 'a-f')" ] || { printf '%s\n' 'Release checksum mismatch.' >&2; exit 1; }

command -v unzip >/dev/null 2>&1 || { printf '%s\n' 'unzip is required.' >&2; exit 1; }
if ! unzip -Z1 "$tmp/$asset" > "$tmp/entries" 2>/dev/null; then
	unzip -l "$tmp/$asset" | awk '$1 ~ /^[0-9]+$/ && $3 ~ /:/ {if(NF!=4) exit 1; print $4}' > "$tmp/entries"
fi
[ -s "$tmp/entries" ] || { printf '%s\n' 'Could not inspect release package.' >&2; exit 1; }
while IFS= read -r entry; do
	case "$entry" in
		*../*|../*|/*|*\\*|*:*|*/.cfip/*|doc|doc/*|docs|docs/*) printf 'Unsafe package entry: %s\n' "$entry" >&2; exit 1 ;;
	esac
	case "$entry" in
		bin/|scripts/|licenses/|bin/edgepick|VERSION|README.md|LICENSE|THIRD_PARTY_NOTICES.md|config.example.json|scripts/install.sh|scripts/update.sh|scripts/uninstall.sh|scripts/start.sh|scripts/stop.sh|scripts/restart.sh|licenses/*) ;;
		*) printf 'Unexpected package entry: %s\n' "$entry" >&2; exit 1 ;;
	esac
done < "$tmp/entries"
duplicates=$(sort "$tmp/entries" | uniq -d)
[ -z "$duplicates" ] || { printf '%s\n' 'Duplicate release package entries.' >&2; exit 1; }
mkdir -p "$tmp/stage" "$install_dir/bin"
unzip -p "$tmp/$asset" "bin/$binary" > "$tmp/stage/$binary"
unzip -p "$tmp/$asset" VERSION > "$tmp/stage/VERSION"
[ "$(tr -d '\r\n' < "$tmp/stage/VERSION")" = "$tag" ] || { printf '%s\n' 'Package VERSION does not match the release.' >&2; exit 1; }
chmod 755 "$tmp/stage/$binary"
reported=$("$tmp/stage/$binary" version --json)
reported_version=$(printf '%s' "$reported" | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')
reported_target=$(printf '%s' "$reported" | sed -n 's/.*"target":"\([^"]*\)".*/\1/p')
[ "$reported_version" = "$tag" ] && [ "$reported_target" = "$target" ] || { printf '%s\n' 'Binary target/version verification failed.' >&2; exit 1; }

backup=$tmp/previous
if [ -f "$destination" ]; then mv "$destination" "$backup"; fi
if ! mv "$tmp/stage/$binary" "$destination"; then
	if [ -f "$backup" ]; then mv "$backup" "$destination"; fi
	exit 1
fi
chmod 755 "$destination"
if ! "$destination" version --json >/dev/null 2>&1; then
	if [ -f "$backup" ]; then mv "$backup" "$destination"; else rm -f "$destination"; fi
	printf '%s\n' 'Installed binary failed its local startup check; previous version restored.' >&2
	exit 1
fi

unit_created=0
if [ "$systemd" -eq 1 ] && [ "$android" -eq 0 ] && [ "$system" = Linux ]; then
	if "$destination" --data-dir "$data_dir" service available >/dev/null 2>&1; then
		service_state=$("$destination" --data-dir "$data_dir" service status)
		case "$service_state" in
			*'"installed":true'*) ;;
			*)
				if ! "$destination" --data-dir "$data_dir" service install; then
					"$destination" --data-dir "$data_dir" service remove >/dev/null 2>&1 || true
					if [ -f "$backup" ]; then mv "$backup" "$destination"; else rm -f "$destination"; fi
					printf '%s\n' 'systemd setup failed; previous binary restored.' >&2
					exit 1
				fi
				unit_created=1
				;;
		esac
	else
		printf '%s\n' 'systemd is unavailable or the existing service cannot be managed; automatic setup skipped.' >&2
	fi
fi

if [ "$start" -eq 1 ]; then
	if ! "$destination" --data-dir "$data_dir" start; then
		if [ "$unit_created" -eq 1 ]; then "$destination" --data-dir "$data_dir" service remove >/dev/null 2>&1 || true; fi
		if [ -f "$backup" ]; then mv "$backup" "$destination"; else rm -f "$destination"; fi
		printf '%s\n' 'Service startup failed; previous binary restored. Data was left untouched.' >&2
		exit 1
	fi
fi

printf 'Installed EdgePick %s (%s) at %s\n' "$tag" "$target" "$destination"
printf 'Data directory: %s\n' "$data_dir"
printf 'Run: "%s" --data-dir "%s" start\n' "$destination" "$data_dir"
case ":${PATH}:" in
	*":$install_dir/bin:"*) ;;
	*) printf 'Add this directory to PATH to run edgepick directly: %s\n' "$install_dir/bin" ;;
esac
