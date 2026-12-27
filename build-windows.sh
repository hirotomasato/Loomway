#!/usr/bin/env bash
# Cross-build Loomway Desktop for Windows (amd64) from Linux/macOS.
# The shared UI is built first, then Wails compiles; no webkit tag on Windows.
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$PATH:$(go env GOPATH)/bin"
UI="${LOOMWAY_UI:-ui}"
TAGS="${WAILS_TAGS:-with_utls,with_gvisor,with_quic,with_wireguard,with_dhcp,with_clash_api}"
(cd "$UI" && npm run build)
mkdir -p frontend/dist
find frontend/dist -mindepth 1 -maxdepth 1 -exec rm -rf {} +
cp -r "$UI/dist/." frontend/dist/
wails build -s -platform windows/amd64 -tags "$TAGS" "$@"
