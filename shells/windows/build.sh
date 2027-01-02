#!/usr/bin/env bash
# Requires web/dist and web/node_modules (for third-party license texts).
set -euo pipefail
cd "$(dirname "$0")/../.."
arch=${1:-amd64}
case "$arch" in
    amd64|arm64) ;;
    *) echo 'Usage: bash shells/windows/build.sh [amd64|arm64]' >&2; exit 1 ;;
esac
[[ -f web/dist/index.html ]] || { echo 'Build web/dist first.' >&2; exit 1; }
name="edgepick-windows-$arch-gui.zip"
artifact_dir=${EDGEPICK_DIST:-dist}
mkdir -p build dist
out=$(mktemp -d "$PWD/build/windows.XXXXXXXX")
trap 'rm -rf -- "${out:?}"' EXIT
# Reuse the standard core build, checks and complete dependency notices.
go run ./scripts/package -target "windows-$arch" -output "$out"
(
    cd shells/windows
    export GOOS=windows GOARCH=$arch CGO_ENABLED=0
    # Resolve notices even if the embedded loader does not import go-winloader.
    go mod download github.com/wailsapp/go-webview2 github.com/jchv/go-winloader
    go build -trimpath -ldflags '-s -w -H=windowsgui' -o "$out/EdgePick.exe" .
    cp "$(go list -m -f '{{.Dir}}' github.com/wailsapp/go-webview2)/LICENSE" "$out/go-webview2-LICENSE"
    cp "$(go list -m -f '{{.Dir}}' github.com/jchv/go-winloader)/LICENSE.md" "$out/go-winloader-LICENSE.md"
)
mkdir -p "$artifact_dir"
python3 - "$out" "$artifact_dir/$name" "$arch" <<'PY'
import sys, zipfile
from pathlib import Path
out = Path(sys.argv[1])
with zipfile.ZipFile(out / f'edgepick-windows-{sys.argv[3]}.zip') as core, \
     zipfile.ZipFile(sys.argv[2], 'w', compression=zipfile.ZIP_DEFLATED) as archive:
    archive.write(out / 'EdgePick.exe', 'EdgePick.exe')
    archive.writestr('edgepick-core.exe', core.read('bin/edgepick.exe'))
    for item in core.namelist():
        if item.startswith('licenses/') or item in ('LICENSE', 'THIRD_PARTY_NOTICES.md', 'VERSION', 'BUILD-METADATA.json'):
            archive.writestr(item, core.read(item))
    for item in ('go-webview2-LICENSE', 'go-winloader-LICENSE.md'):
        archive.write(out / item, 'licenses/' + item)
PY
(cd "$artifact_dir" && sha256sum "$name" > "$name.sha256")
echo "$artifact_dir/$name"
