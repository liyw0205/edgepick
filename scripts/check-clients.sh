#!/bin/sh
set -eu
mkdir -p build/client-check
curl -fsSL --connect-timeout 15 --max-time 180 https://github.com/MetaCubeX/mihomo/releases/download/v1.19.34/mihomo-linux-amd64-compatible-v1.19.34.gz -o build/client-check/mihomo.gz
curl -fsSL --connect-timeout 15 --max-time 180 https://github.com/SagerNet/sing-box/releases/download/v1.14.7/sing-box-1.14.7-linux-amd64.tar.gz -o build/client-check/sing-box.tar.gz
printf '%s\n' '2763f5b414527f7baf6dc57e3f82f3ab561eedf34bfd7c2f2cde1f7e592efe06  build/client-check/mihomo.gz' 'f75e976ec0159c7d4734708d66247303a3f5c923614aa37c5764bfd82e57b97a  build/client-check/sing-box.tar.gz' | sha256sum -c -
gzip -df build/client-check/mihomo.gz
tar -xzf build/client-check/sing-box.tar.gz -C build/client-check
chmod 700 build/client-check/mihomo build/client-check/sing-box-1.14.7-linux-amd64/sing-box
go run ./scripts/client-check --mihomo build/client-check/mihomo --singbox build/client-check/sing-box-1.14.7-linux-amd64/sing-box
