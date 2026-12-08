#!/bin/sh
set -eu

data_dir=${EDGEPICK_DATA_DIR:-}
install_dir=
purge_data=0
assume_yes=0
script_dir=$(CDPATH= cd "$(dirname "$0")" && pwd -P)

usage() {
	printf '%s\n' 'Usage: uninstall.sh [--install-dir PREFIX] [--data-dir DIR] [--purge-data] [--yes]'
}

while [ "$#" -gt 0 ]; do
	case "$1" in
		--install-dir|--data-dir)
			[ "$#" -ge 2 ] && [ -n "$2" ] || { usage >&2; exit 2; }
			if [ "$1" = --install-dir ]; then install_dir=$2; else data_dir=$2; fi
			shift 2
			;;
		--purge-data|--purge) purge_data=1; shift ;;
		--yes|-y) assume_yes=1; shift ;;
		-h|--help) usage; exit 0 ;;
		*) printf 'Unknown option: %s\n' "$1" >&2; usage >&2; exit 2 ;;
	esac
done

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
[ ! -L "$binary" ] || { printf 'Refusing to remove a symbolic-link installation: %s\n' "$binary" >&2; exit 1; }
binary_dir=$(CDPATH= cd "$(dirname "$binary")" && pwd -P)
binary=$binary_dir/$(basename "$binary")
if [ -z "$data_dir" ]; then
	if data_dir=$("$binary" data path 2>/dev/null); then
		[ -n "$data_dir" ] || { printf '%s\n' 'Empty default data path.' >&2; exit 1; }
		"$binary" data check
	else
		data_dir=$PWD/.cfip
	fi
fi
case "$data_dir" in /*) ;; *) data_dir=$PWD/$data_dir ;; esac

if [ "$purge_data" -eq 1 ]; then
	while [ "$data_dir" != / ] && [ "${data_dir%/}" != "$data_dir" ]; do data_dir=${data_dir%/}; done
	data_component=$data_dir
	while [ "$data_component" != / ]; do
		[ ! -L "$data_component" ] || { printf 'Refusing to purge a symbolic-link data path: %s\n' "$data_component" >&2; exit 1; }
		data_parent=$(dirname "$data_component")
		[ "$data_parent" != "$data_component" ] || break
		data_component=$data_parent
	done
	[ -d "$data_dir" ] || { printf 'Data directory does not exist: %s\n' "$data_dir" >&2; exit 1; }
	data_real=$(CDPATH= cd "$data_dir" && pwd -P)
	[ -f "$data_real/config.json" ] && [ ! -L "$data_real/config.json" ] || { printf 'Refusing to purge a directory without a regular config.json: %s\n' "$data_real" >&2; exit 1; }
	[ "$data_real" != / ] || { printf '%s\n' 'Refusing to purge the filesystem root.' >&2; exit 1; }
	home_real=
	if [ -n "${HOME:-}" ] && [ -d "$HOME" ]; then home_real=$(CDPATH= cd "$HOME" && pwd -P); fi
	if [ -n "$home_real" ] && [ "$data_real" = "$home_real" ]; then
		printf '%s\n' 'Refusing to purge the home directory.' >&2
		exit 1
	fi
	case "$binary_dir/" in "$data_real/"*) printf '%s\n' 'Refusing to purge a directory containing the installed program.' >&2; exit 1 ;; esac
	case "$data_real/" in "$binary_dir/"*) printf '%s\n' 'Refusing to purge data inside the program bin directory.' >&2; exit 1 ;; esac
	if [ "$assume_yes" -ne 1 ]; then
		if [ ! -t 0 ]; then printf '%s\n' 'Purging data requires a terminal or --yes.' >&2; exit 1; fi
		printf 'Permanently delete EdgePick data at %s? [y/N] ' "$data_real" >&2
		IFS= read -r answer || answer=
		case "$answer" in y|Y|yes|YES|Yes) ;; *) printf '%s\n' 'Data purge cancelled.'; exit 1 ;; esac
	fi
fi

if "$binary" --data-dir "$data_dir" status >/dev/null 2>&1; then
	"$binary" --data-dir "$data_dir" stop
elif [ -e "$data_dir/instance.json" ]; then
	printf '%s\n' 'An instance record exists but the service is unreachable; refusing to remove the binary.' >&2
	exit 1
fi

if service_state=$("$binary" --data-dir "$data_dir" service status 2>/dev/null); then
	case "$service_state" in
		*'"scope":"system"'*|*'"scope":"user"'*) "$binary" --data-dir "$data_dir" service remove ;;
	esac
fi

rm -f "$binary"
printf 'Removed EdgePick binary: %s\n' "$binary"
if [ "$purge_data" -eq 1 ]; then
	rm -rf "$data_real"
	printf 'Removed EdgePick data: %s\n' "$data_real"
else
	printf 'Kept EdgePick data: %s\n' "$data_dir"
fi
