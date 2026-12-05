#!/bin/sh
set -eu
edgepick_root=$(CDPATH= cd "$(dirname "$0")/.." && pwd -P)
exec "$edgepick_root/bin/edgepick" restart "$@"
