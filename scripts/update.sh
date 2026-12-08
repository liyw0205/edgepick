#!/bin/sh
set -eu

data_dir=${EDGEPICK_DATA_DIR:-}
install_dir=
version=
source=

usage() {
	printf '%s\n' 'Usage: update.sh [--install-dir PREFIX] [--data-dir DIR] [--version TAG] [--source ID]'
}

while [ "$#" -gt 0 ]; do
	case "$1" in
		--install-dir|--data-dir|--version|--source)
			[ "$#" -ge 2 ] && [ -n "$2" ] || { usage >&2; exit 2; }
			case "$1" in
				--install-dir) install_dir=$2 ;;
				--data-dir) data_dir=$2 ;;
				--version) version=$2 ;;
				--source) source=$2 ;;
			esac
			shift 2
			;;
		-h|--help) usage; exit 0 ;;
		*) printf 'Unknown option: %s\n' "$1" >&2; usage >&2; exit 2 ;;
	esac
done

script_dir=$(CDPATH= cd "$(dirname "$0")" && pwd -P)
if [ -n "$install_dir" ]; then
	binary=$install_dir/bin/edgepick
elif [ -n "${EDGEPICK_BIN:-}" ]; then
	binary=$EDGEPICK_BIN
elif [ -x "$script_dir/../bin/edgepick" ]; then
	binary=$script_dir/../bin/edgepick
elif [ -x "$script_dir/bin/edgepick" ]; then
	binary=$script_dir/bin/edgepick
elif [ -f "$script_dir/edgepick" ] && [ -x "$script_dir/edgepick" ]; then
	binary=$script_dir/edgepick
elif [ -x "$PWD/bin/edgepick" ]; then
	binary=$PWD/bin/edgepick
elif [ -f "$PWD/edgepick" ] && [ -x "$PWD/edgepick" ]; then
	binary=$PWD/edgepick
elif command -v edgepick >/dev/null 2>&1; then
	binary=$(command -v edgepick)
elif [ -n "${PREFIX:-}" ] && [ -x "$PREFIX/bin/edgepick" ]; then
	binary=$PREFIX/bin/edgepick
elif [ -n "${HOME:-}" ] && [ -x "$HOME/.local/bin/edgepick" ]; then
	binary=$HOME/.local/bin/edgepick
elif [ -n "${HOME:-}" ] && [ -x "$HOME/bin/edgepick" ]; then
	binary=$HOME/bin/edgepick
elif [ -x /usr/local/bin/edgepick ]; then
	binary=/usr/local/bin/edgepick
else
	printf '%s\n' 'Could not find edgepick. Add it to PATH or pass --install-dir PREFIX.' >&2
	exit 1
fi

[ -f "$binary" ] && [ -x "$binary" ] || { printf 'EdgePick binary is not executable: %s\n' "$binary" >&2; exit 1; }
binary_dir=$(CDPATH= cd "$(dirname "$binary")" && pwd -P)
binary=$binary_dir/$(basename "$binary")
if [ -z "$data_dir" ]; then
	if data_dir=$("$binary" data path 2>/dev/null); then
		[ -n "$data_dir" ] || { printf '%s\n' 'Empty default data path.' >&2; exit 1; }
		"$binary" data check
	else
		# Older binaries do not have data path and retain their original default.
		data_dir=$PWD/.cfip
	fi
fi
set --
[ -z "$version" ] || set -- "$@" --version "$version"
[ -z "$source" ] || set -- "$@" --source "$source"
exec "$binary" --data-dir "$data_dir" update install "$@"
