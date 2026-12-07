#!/bin/sh
set -eu
client_target="$(go env GOOS)-$(go env GOARCH)"
client_mihomo=
client_singbox=
client_traffic=false
while [ "$#" -gt 0 ]; do
  case "$1" in
    --mihomo|--singbox|--platform)
      [ "$#" -ge 2 ] || { printf '%s\n' "missing value for $1" >&2; exit 2; }
      case "$1" in --mihomo) client_mihomo=$2;; --singbox) client_singbox=$2;; --platform) client_target=$2;; esac
      shift 2;;
    --traffic) client_traffic=true; shift;;
    --help) printf '%s\n' 'Usage: scripts/check-clients.sh [--platform linux-amd64|linux-arm64|android-arm64] [--mihomo PATH] [--singbox PATH] [--traffic]'; exit 0;;
    *) printf '%s\n' "unknown argument: $1" >&2; exit 2;;
  esac
done
case "$client_target" in
  linux-amd64)
    client_mihomo_asset=mihomo-linux-amd64-compatible-v1.19.34.gz
    client_mihomo_sha=2763f5b414527f7baf6dc57e3f82f3ab561eedf34bfd7c2f2cde1f7e592efe06
    client_singbox_sha=f75e976ec0159c7d4734708d66247303a3f5c923614aa37c5764bfd82e57b97a;;
  linux-arm64)
    client_mihomo_asset=mihomo-linux-arm64-v1.19.34.gz
    client_mihomo_sha=daaf78a6240a282cdfd75bcbf98fe321f6bd52765cc29e79f344191198f0b50f
    client_singbox_sha=281d1ac13395622b14c79db146403fdae6d16b1eb7ac421dfbc29e55a6e0d54a;;
  android-arm64)
    client_mihomo_asset=mihomo-android-arm64-v8-v1.19.34.gz
    client_mihomo_sha=48a71fc6a68e2909587176e0ab7185d8f2fac298fa96ccdacf30ea86ab2359b5
    client_singbox_sha=e0d981727db9714441caab2e4d08e70a00a98184bd7b75701270a0b85b34b2e3;;
  *) [ -n "$client_mihomo" ] && [ -n "$client_singbox" ] || { printf '%s\n' 'Unsupported download target; provide both existing binaries.' >&2; exit 2; };;
esac
client_dir="build/client-check/$client_target"
mkdir -p "$client_dir"
if [ -z "$client_mihomo" ]; then
  curl -fsSL --connect-timeout 15 --max-time 180 "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.34/$client_mihomo_asset" -o "$client_dir/mihomo.gz"
  printf '%s  %s\n' "$client_mihomo_sha" "$client_dir/mihomo.gz" | sha256sum -c -
  gzip -df "$client_dir/mihomo.gz"
  client_mihomo="$client_dir/mihomo"
  chmod 700 "$client_mihomo"
fi
if [ -z "$client_singbox" ]; then
  curl -fsSL --connect-timeout 15 --max-time 180 "https://github.com/SagerNet/sing-box/releases/download/v1.14.7/sing-box-1.14.7-$client_target.tar.gz" -o "$client_dir/sing-box.tar.gz"
  printf '%s  %s\n' "$client_singbox_sha" "$client_dir/sing-box.tar.gz" | sha256sum -c -
  tar -xzf "$client_dir/sing-box.tar.gz" -C "$client_dir"
  client_singbox="$client_dir/sing-box-1.14.7-$client_target/sing-box"
  chmod 700 "$client_singbox"
fi
go run ./scripts/client-check --mihomo "$client_mihomo" --singbox "$client_singbox" --traffic="$client_traffic"
