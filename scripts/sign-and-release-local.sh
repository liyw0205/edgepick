#!/usr/bin/env bash
# Build, sign, verify, and package the complete current stable release set locally.
set -euo pipefail
cd "$(dirname "$0")/.."

version=$(<VERSION)
[[ $version =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || { echo "Expected a stable VERSION, got $version" >&2; exit 1; }
expected_version_code=$(( 10#${BASH_REMATCH[1]} * 10000000 + 10#${BASH_REMATCH[2]} * 100000 + 10#${BASH_REMATCH[3]} * 1000 + 999 ))
[[ -z $(git status --porcelain --untracked-files=normal) ]] || { echo 'Build from a clean, committed source snapshot.' >&2; exit 1; }
commit=$(git rev-parse HEAD)
[[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo 'Could not resolve the full source commit.' >&2; exit 1; }
export GITHUB_SHA=$commit
dest=${1:-"/sdcard/Download/DSH-Go/edgepick-$version"}
artifact_dir=${DIST_DIR:-"$PWD/build/release-dist"}
export DIST_DIR="$artifact_dir" EDGEPICK_DIST="$artifact_dir"
mkdir -p "$artifact_dir"
[[ ! -e $dest ]] || { echo "Refusing to overwrite output: $dest" >&2; exit 1; }

: "${EDGE_ANDROID_KEYSTORE:?Set EDGE_ANDROID_KEYSTORE to the existing signing keystore}"
: "${EDGE_ANDROID_STORE_PASS_FILE:?Set EDGE_ANDROID_STORE_PASS_FILE to the existing store-password file}"
: "${EDGE_ANDROID_KEY_PASS_FILE:?Set EDGE_ANDROID_KEY_PASS_FILE to the existing key-password file}"
: "${EDGE_ANDROID_CERT_DER:?Set EDGE_ANDROID_CERT_DER to the expected signing certificate DER file}"
for file in "$EDGE_ANDROID_KEYSTORE" "$EDGE_ANDROID_STORE_PASS_FILE" "$EDGE_ANDROID_KEY_PASS_FILE" "$EDGE_ANDROID_CERT_DER"; do
    [[ -f $file ]] || { echo 'A configured signing input is not a regular file.' >&2; exit 1; }
done

sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:?Set ANDROID_HOME}}
tools="$sdk/build-tools/35.0.0"
apksigner=${APKSIGNER:-$tools/apksigner}
aapt=${AAPT2_QEMU:-$tools/aapt2}
[[ -x $apksigner && -x $tools/zipalign && -x $aapt ]] || { echo 'Android build-tools 35.0.0 are required.' >&2; exit 1; }

npm --prefix web run build
[[ ! -e "$artifact_dir/edgepick-android-arm64-unsigned.apk" ]] || { echo 'Refusing to overwrite an existing unsigned Android APK.' >&2; exit 1; }
ANDROID_CGO_ENABLED=${ANDROID_CGO_ENABLED:-1} bash shells/android/build.sh
unsigned="$artifact_dir/edgepick-android-arm64-unsigned.apk"
[[ -s $unsigned ]] || { echo 'Android unsigned APK was not produced.' >&2; exit 1; }
mkdir -p build
signed=$(mktemp "$PWD/build/edgepick-signed.XXXXXXXX.apk")
trap 'rm -f -- "${signed:?}" "$unsigned"' EXIT
sign_args=(sign --ks "$EDGE_ANDROID_KEYSTORE" --ks-pass "file:$EDGE_ANDROID_STORE_PASS_FILE" --key-pass "file:$EDGE_ANDROID_KEY_PASS_FILE")
if [[ -n ${EDGE_ANDROID_KEY_ALIAS:-} ]]; then sign_args+=(--ks-key-alias "$EDGE_ANDROID_KEY_ALIAS"); fi
"$apksigner" "${sign_args[@]}" --out "$signed" "$unsigned"
"$apksigner" verify --min-sdk-version 26 --max-sdk-version 35 "$signed"
if [[ -n ${AAPT2_QEMU:-} ]]; then
    AAPT2_REAL="$tools/zipalign" "$AAPT2_QEMU" -c 4 "$signed"
else
    "$tools/zipalign" -c 4 "$signed"
fi

badging=$("$aapt" dump badging "$signed")
[[ $badging == *"versionName='$version'"* ]] || { echo 'Signed APK versionName does not match VERSION.' >&2; exit 1; }
[[ $badging == *"versionCode='$expected_version_code'"* ]] || { echo "Signed APK versionCode does not match $version." >&2; exit 1; }
expected_cert=$(sha256sum -- "$EDGE_ANDROID_CERT_DER" | awk '{print tolower($1)}')
actual_cert=$("$apksigner" verify --print-certs "$signed" | awk -F': ' '/Signer #1 certificate SHA-256 digest:/ {print tolower($2); exit}')
[[ -n $actual_cert && $actual_cert == "$expected_cert" ]] || { echo 'APK signing certificate does not match the configured release certificate.' >&2; exit 1; }

SIGNED_APK=$signed DIST_DIR="$artifact_dir" bash scripts/release-local.sh "$dest"
go run ./scripts/release-check -dir "$dest" -version "$version" -commit "$(git rev-parse HEAD)"
echo "Verified signed local release: $dest"
