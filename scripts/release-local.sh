#!/usr/bin/env bash
# Build and collect the current stable release set locally; never overwrite artifacts.
set -euo pipefail
cd "$(dirname "$0")/.."

version=$(<VERSION)
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Expected a stable VERSION, got $version" >&2; exit 1; }
[[ -z $(git status --porcelain --untracked-files=normal) ]] || { echo 'Build from a clean, committed source snapshot.' >&2; exit 1; }
commit=$(git rev-parse HEAD)
[[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo 'Could not resolve a full Git commit.' >&2; exit 1; }
if [[ -n ${GITHUB_SHA:-} && $GITHUB_SHA != "$commit" ]]; then
    echo 'GITHUB_SHA does not match checked-out commit.' >&2; exit 1
fi
export GITHUB_SHA=$commit
: "${SIGNED_APK:?Set SIGNED_APK to the locally signed Android APK for VERSION}"
[[ -f $SIGNED_APK ]] || { echo 'SIGNED_APK is not a regular file.' >&2; exit 1; }

dest=${1:-"release-$version-$commit"}
[[ ! -e $dest ]] || { echo "Refusing to overwrite output: $dest" >&2; exit 1; }
artifactDir=${DIST_DIR:-dist}
export EDGEPICK_DIST="$artifactDir"
mkdir -p "$artifactDir"
expected=(
    edgepick-linux-amd64.zip edgepick-linux-arm64.zip edgepick-linux-armv7.zip
    edgepick-android-arm64-termux.zip edgepick-windows-amd64.zip edgepick-windows-arm64.zip
    edgepick-darwin-amd64.zip edgepick-darwin-arm64.zip
    edgepick-windows-amd64-gui.zip edgepick-windows-arm64-gui.zip
    edgepick-android-arm64-signed.apk
)
for f in "${expected[@]}"; do
    [[ ! -e "$artifactDir/$f" && ! -e "$artifactDir/$f.sha256" ]] || {
        echo "Refusing to overwrite existing artifact: $artifactDir/$f" >&2; exit 1;
    }
done

mkdir -p "$dest"
for target in linux-amd64 linux-arm64 linux-armv7 android-arm64-termux windows-amd64 windows-arm64 darwin-amd64 darwin-arm64; do
    go run ./scripts/package -target "$target" -output "$artifactDir"
done
bash shells/windows/build.sh amd64
bash shells/windows/build.sh arm64

cp -- "$SIGNED_APK" "$artifactDir/edgepick-android-arm64-signed.apk"

for f in "${expected[@]}"; do
    [[ -s "$artifactDir/$f" ]] || { echo "Missing artifact: $artifactDir/$f" >&2; exit 1; }
done
for f in "${expected[@]}"; do
    cp -- "$artifactDir/$f" "$dest/$f"
done
(
    cd "$dest"
    sha256sum "${expected[@]}" > SHA256SUMS
    python3 - "$version" "$commit" <<'PY'
import hashlib, json, pathlib, sys
version, commit = sys.argv[1:]
root = pathlib.Path('.')
names = [line.split(maxsplit=1)[1].strip() for line in (root/'SHA256SUMS').read_text().splitlines()]
manifest = {"version": version, "commit": commit,
            "artifacts": {name: hashlib.sha256((root/name).read_bytes()).hexdigest() for name in names}}
(root/'manifest.json').write_text(json.dumps(manifest, indent=2, sort_keys=True) + '\n')
PY
)
go run ./scripts/release-check -dir "$dest" -version "$version" -commit "$commit"
echo "Release artifacts: $dest"
