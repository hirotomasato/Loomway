<p align="center">
  <img src="docs/banner.png" width="100%">
</p>

<p align="center">
  <a href="../../releases/latest"><img src="https://img.shields.io/badge/download-latest_release-5eead4?style=for-the-badge&labelColor=0b0d10" alt="Download"></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/platform-Windows_%7C_macOS_%7C_Linux-111418?style=flat-square&labelColor=0b0d10" alt="Platforms">
  <img src="https://img.shields.io/badge/stack-Go_%2B_Wails-111418?style=flat-square&labelColor=0b0d10" alt="Stack">
  <img src="https://img.shields.io/badge/license-GPL--3.0-111418?style=flat-square&labelColor=0b0d10" alt="License">
</p>

<img src="docs/screenshots/accounts.png" width="100%">
<img src="docs/screenshots/connect.png" width="49%"> <img src="docs/screenshots/relays.png" width="49%">

## Install

Windows installer: [Releases](../../releases/latest) — `Loomway-amd64-installer.exe` or `Loomway-arm64-installer.exe`.

Linux / macOS: build from source (below).

```bash
./build.sh        # Linux → build/bin/loomway-desktop
```

## Quick start

1. URnetwork key ([ur.io](https://ur.io)); Cloudflare token with *Account Settings: Read*, *Cloudflare Pages: Edit*, *Workers KV Storage: Edit*, *DNS: Edit*.
2. Accounts → Add keys → one key per line (`label|urn_...`).
3. Rescan a row → pins a provider, runs the gates.
4. Deploy → token, account, custom domain. Empty name becomes `au5`, `de3`, …
5. Relays → copy a VLESS URI or subscription; export VLESS / Clash / sing-box / base64.
6. Connect → pick a relay, start the tunnel.

## Gates

| Gate | Passes when |
|---|---|
| ip-api | not hosting, not proxy, ISP not datacenter |
| IP2Location | `is_proxy=false` |
| IPPure (via exit) | `isResidential=true` |
| Scamalytics | score ≤ 10, no blacklist |

IPPure score sets the tier: treasure ≤ 10, qualified ≤ 20, expanded ≤ 35, low ≤ 50.

## Connect

Embedded [sing-box](https://github.com/SagerNet/sing-box).

| Mode | Notes |
|---|---|
| VPN (TUN) | `loomway0`, all traffic, admin/root, Wintun bundled on Windows |
| Proxy (SOCKS/HTTP) | `127.0.0.1:2080` |

DNS over the relay on TUN (DoH; Cloudflare or Google, or system). Auto-reconnect checks every 30 s, switches relay when dead. Counters and health live. Tunnel closes with the window.

**Patrol** checks egress per account. **Auto-patrol** (15–240 min) rebinds DOWN/DRIFTED accounts and updates the Workers KV. History: `~/.loomway/history.jsonl`.

## Build

Go 1.26, Node 20+, [Wails](https://wails.io) v2. Linux needs GTK3 and WebKitGTK.

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@latest

./build.sh            # Linux
./build-windows.sh    # Windows amd64
wails dev             # Vite dev server on :5173
```

Tags: `webkit2_41` (Linux) and `with_utls, with_gvisor, with_quic, with_wireguard, with_dhcp, with_clash_api`.

```bash
wails build -s -platform windows/amd64,windows/arm64 -nsis \
  -tags "with_utls,with_gvisor,with_quic,with_wireguard,with_dhcp,with_clash_api"
```

```
main.go, app.go, autopatrol.go   Wails bootstrap, bindings
internal/ur/                     URnetwork: enumerate, bind, egress, gates, tier, registry
internal/cf/                     Cloudflare: token, Pages, KV, domains
internal/sub/                    VLESS URI, Clash, sing-box, proxy export
internal/connect/                embedded sing-box tunnel
ui/                              TypeScript + Vite
build/                           icons, installer, metadata
```

## Data

| Path | |
|---|---|
| `~/.ur/creds-*.json` | account key, winner, gate results |
| `~/.ur/cf_tokens.json` | account id → token, auto-patrol |
| `~/.loomway/used.json` | duplicate registry |
| `~/.loomway/history.jsonl` | bind and patrol events |
| `projects_state.json` | deployed relays |

Token stays in memory. Use a dedicated Cloudflare account. URnetwork free tier: one exit per account, 30 GiB/day.

```bash
go test ./...
```

GPL-3.0, same as sing-box.
