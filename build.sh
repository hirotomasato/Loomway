#!/usr/bin/env bash
# Build Loomway Desktop using the shared UI from ui/.
# 1. build the shared UI (Vite + TS)    2. copy dist into the Wails embed dir
# 3. wails build (skip its own frontend build). On Ubuntu 24.04 pass webkit2_41.
set -euo pipefail
cd "$(dirname "$0")"
export PATH="$PATH:$(go env GOPATH)/bin"
UI="${LOOMWAY_UI:-ui}"
TAGS="${WAILS_TAGS:-webkit2_41,with_utls,with_gvisor,with_quic,with_wireguard,with_dhcp,with_clash_api}"
(cd "$UI" && npm run build)
mkdir -p frontend/dist
find frontend/dist -mindepth 1 -maxdepth 1 -exec rm -rf {} +
cp -r "$UI/dist/." frontend/dist/
wails build -s -tags "$TAGS" "$@"
