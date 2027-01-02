#!/usr/bin/env bash
# Build a zipaligned, unsigned APK from the existing web/dist bundle.
set -euo pipefail
cd "$(dirname "$0")/../.."
src=shells/android
sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:?Set ANDROID_HOME}}
tools="$sdk/build-tools/35.0.0"
platform="$sdk/platforms/android-35/android.jar"
ndk=${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-$sdk/ndk/28.0.13004108}}
tc="$ndk/toolchains/llvm/prebuilt/linux-x86_64"
version=$(<VERSION)
if [[ -z ${VERSION_CODE:-} ]]; then
    # Reserve build 999 for stable releases, 1..998 for their release candidates.
    [[ $version =~ ^v?([0-9]+)\.([0-9]+)\.([0-9]+)(-rc\.([0-9]+))?$ ]] || {
        echo "Set VERSION_CODE for version $version" >&2; exit 1;
    }
    VERSION_CODE=$(( 10#${BASH_REMATCH[1]} * 10000000 + 10#${BASH_REMATCH[2]} * 100000 + 10#${BASH_REMATCH[3]} * 1000 + 10#${BASH_REMATCH[5]:-999} ))
fi
[[ -f web/dist/index.html ]] || { echo 'Build web/dist first.' >&2; exit 1; }
mkdir -p build dist
out=$(mktemp -d "$PWD/build/android.XXXXXXXX")
trap 'rm -rf -- "${out:?}"' EXIT
mkdir -p "$out"/{assets,classes,dex}
cp shells/console.html "$out/assets/console.html"
python3 - "$out/assets/BUILD-METADATA.json" "$version" "${GITHUB_SHA:-unknown}" <<'PY'
import json, sys
from pathlib import Path
Path(sys.argv[1]).write_text(json.dumps({"version": sys.argv[2], "target": "android-arm64", "commit": sys.argv[3]}, sort_keys=True) + "\n")
PY

# Android system DNS is provided by bionic (cgo), not /etc/resolv.conf.
android_cgo=${ANDROID_CGO_ENABLED:-1}
android_cc=${ANDROID_CC:-}
if [[ "$android_cgo" == 1 && -z $android_cc && $(uname -m) == aarch64 ]]; then
    # The Linux NDK ships x86-64 compiler executables; reuse its sysroot and
    # compiler runtime with the native clang/binutils on ARM64 build hosts.
    resource=("$tc"/lib/clang/*)
    android_cc="clang --target=aarch64-linux-android26 --sysroot=$tc/sysroot -resource-dir=${resource[0]} -fuse-ld=bfd --rtlib=compiler-rt -Wno-unused-command-line-argument"
fi
if [[ "$android_cgo" == 1 ]]; then
    android_cc=${android_cc:-$tc/bin/aarch64-linux-android26-clang}
    # Apply CC only to the Android build. Exporting it would also leak into the
    # host `go run ./scripts/package` license collector below.
    CC="$android_cc" GOOS=android GOARCH=arm64 CGO_ENABLED=1 go build -trimpath -buildmode=pie \
        -ldflags "-s -w -extldflags=-Wl,-z,max-page-size=16384 -X main.version=$version -X main.target=android-arm64 -X main.commit=${GITHUB_SHA:-unknown} -X main.buildTime=$(date -u +%FT%TZ)" \
        -o "$out/libedgepick.so" ./cmd/edgepick
else
    GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -buildmode=pie \
        -ldflags "-s -w -extldflags=-Wl,-z,max-page-size=16384 -X main.version=$version -X main.target=android-arm64 -X main.commit=${GITHUB_SHA:-unknown} -X main.buildTime=$(date -u +%FT%TZ)" \
        -o "$out/libedgepick.so" ./cmd/edgepick
fi

aapt=${AAPT2_QEMU:-$tools/aapt2}
"$aapt" compile --dir "$src/res" -o "$out/resources.zip"
"$aapt" link -I "$platform" --manifest "$src/AndroidManifest.xml" -A "$out/assets" \
    --version-code "$VERSION_CODE" --version-name "$version" --min-sdk-version 26 --target-sdk-version 35 \
    --java "$out/gen" -o "$out/base.apk" "$out/resources.zip"
javac -encoding UTF-8 --release 8 -cp "$platform" -d "$out/classes" \
    "$src"/*.java "$out/gen/com/edgepick/app/R.java"
"$tools/d8" --release --min-api 26 --lib "$platform" --output "$out/dex" "$out"/classes/com/edgepick/app/*.class
python3 - "$out" <<'PY'
import sys, zipfile
from pathlib import Path
out = Path(sys.argv[1])
with zipfile.ZipFile(out/'base.apk', 'a', compression=zipfile.ZIP_DEFLATED) as apk:
    apk.write(out/'dex/classes.dex', 'classes.dex')
    # extractNativeLibs installs this executable under the package's read-only
    # nativeLibraryDir, unlike filesDir where Android 10+ disallows execution.
    apk.write(out/'libedgepick.so', 'lib/arm64-v8a/libedgepick.so')
PY
# Reuse the release package's license collector so the standalone APK contains
# the same project and dependency license texts as the desktop archives.
go run ./scripts/package -target android-arm64-termux -output "$out/license-package"
python3 - "$out" <<'PY'
import sys, zipfile
from pathlib import Path
out = Path(sys.argv[1])
with zipfile.ZipFile(out/'base.apk', 'a', compression=zipfile.ZIP_DEFLATED) as apk, \
     zipfile.ZipFile(out/'license-package/edgepick-android-arm64-termux.zip') as package:
    for item in package.namelist():
        if item == 'LICENSE' or item == 'THIRD_PARTY_NOTICES.md' or item.startswith('licenses/'):
            target = item if item.startswith('licenses/') else 'licenses/' + item
            apk.writestr('assets/' + target, package.read(item))
PY
align() {
    if [[ -n ${AAPT2_QEMU:-} ]]; then
        AAPT2_REAL="$tools/zipalign" "$AAPT2_QEMU" "$@"
    else
        "$tools/zipalign" "$@"
    fi
}
artifact_dir=${EDGEPICK_DIST:-dist}
mkdir -p "$artifact_dir"
apk="$artifact_dir/edgepick-android-arm64-unsigned.apk"
align -f 4 "$out/base.apk" "$out/aligned.apk"
align -c 4 "$out/aligned.apk"
cp "$out/aligned.apk" "$apk"
echo "$apk"
