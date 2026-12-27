<p align="center">
  <img src="docs/banner.png" alt="Loomway" width="100%">
</p>

<h3 align="center">Residential exits from URnetwork, behind Cloudflare Pages VLESS relays.</h3>

<p align="center">
  Windows · macOS · Linux &nbsp;·&nbsp; Go + Wails &nbsp;·&nbsp; a single window, no terminal
</p>

<p align="center">
  <a href="../../releases/latest"><img src="https://img.shields.io/badge/download-latest_release-5eead4?style=for-the-badge&labelColor=0b0d10" alt="Download"></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/platform-Windows_%7C_macOS_%7C_Linux-111418?style=flat-square&labelColor=0b0d10" alt="Platforms">
  <img src="https://img.shields.io/badge/stack-Go_%2B_Wails-111418?style=flat-square&labelColor=0b0d10" alt="Stack">
  <img src="https://img.shields.io/badge/license-GPL--3.0-111418?style=flat-square&labelColor=0b0d10" alt="License">
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#connect">Connect</a> ·
  <a href="#build-from-source">Build</a> ·
  <a href="#data">Data</a>
</p>

---

## What it does

Loomway turns a residential exit from [URnetwork](https://ur.io) into a Cloudflare Pages relay:

- pins one residential exit per account,
- screens it through four reputation gates,
- deploys a Pages worker that speaks VLESS over WebSocket and chains every connection back to that exit,
- lets you connect to it from the app itself (TUN or SOCKS/HTTP) or export the config for any client.

```
client  ── VLESS + TLS + WS ──▶  Cloudflare Pages worker  ── HTTPS CONNECT ──▶  URnetwork exit  ──▶  internet
```

**The four gates**, all must pass:

| Gate | Passes when |
|---|---|
| ip-api | not hosting, not proxy, ISP not a datacenter |
| IP2Location | `is_proxy=false` |
| IPPure (queried through the exit) | `isResidential=true` |
| Scamalytics | score ≤ 10, no blacklist hits |

IPPure's score becomes the tier: **treasure** ≤ 10 · **qualified** ≤ 20 · **expanded** ≤ 35 · **low** ≤ 50.

## Install

**Windows** — download `Loomway-amd64-installer.exe` or `Loomway-arm64-installer.exe` from
[Releases](../../releases/latest). It installs to Program Files, adds Desktop and Start Menu
shortcuts, checks for WebView2, and registers an uninstaller that can also clear your account data.
`loomway-desktop.exe` runs without installing.

**Linux** — `./build.sh`, then `build/bin/loomway-desktop`.
**macOS** — `wails build -platform darwin/universal`.

Verify downloads against `SHA256SUMS.txt` on the release page.

## Quick start

1. Get a URnetwork key from [ur.io](https://ur.io), and a Cloudflare token with
   *Account Settings: Read*, *Cloudflare Pages: Edit*, *Workers KV Storage: Edit* and
   *DNS: Edit* (needed for the custom domain).
2. **Accounts → Add keys** — paste one key per line (`label|urn_...` or just `urn_...`).
3. Click a row → **Rescan** — pins a fresh provider and runs the four gates.
4. **Deploy** — paste the Cloudflare token, pick an account and a custom domain.
   Project names are generated in sequence (`au5`, `de3`, …) when left empty.
5. **Relays** — copy a node's VLESS URI or subscription, or export all as VLESS, Clash,
   sing-box or base64.
6. **Connect** — pick a relay and start the tunnel.

## Screenshots

<img src="docs/screenshots/accounts.png" alt="Accounts" width="100%">
<img src="docs/screenshots/connect.png" alt="Connect" width="49%"> <img src="docs/screenshots/relays.png" alt="Relays" width="49%">

## Connect

An embedded [sing-box](https://github.com/SagerNet/sing-box), no extra binary to install.

| Mode | Behaviour |
|---|---|
| **VPN (TUN)** | Creates `loomway0` and routes all traffic. Needs admin/root; Wintun is bundled on Windows. |
| **Proxy (SOCKS/HTTP)** | Mixed proxy on `127.0.0.1:2080`. No admin needed. |

On TUN the OS resolver is hijacked into sing-box and defaults to DoH over the relay; the relay
host itself resolves through the system resolver. Live upload/download counters, health and
reconnect count. **Auto-reconnect** probes every 30 s and rotates to the next relay when the
current one is dead. Closing the window stops the tunnel.

**Patrol** checks the egress of every pinned exit. **Auto-patrol** (every 15–240 min) rebinds
DOWN/DRIFTED accounts and hot-updates the relay's Workers KV using `~/.ur/cf_tokens.json`.
Every bind and patrol lands in `~/.loomway/history.jsonl`.

## Build from source

Go 1.26, Node 20+ and the [Wails](https://wails.io) v2 CLI. On Linux: GTK3 and WebKitGTK.

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@latest

./build.sh            # Linux
./build-windows.sh    # Windows amd64
wails dev             # hot reload; Vite serves ui/ on :5173
```

`build.sh` adds `webkit2_41` (Ubuntu 24.04 ships WebKitGTK 4.1) and the sing-box tags
`with_utls, with_gvisor, with_quic, with_wireguard, with_dhcp, with_clash_api`. Output goes to
`build/bin/`. For both Windows installers:

```bash
wails build -s -platform windows/amd64,windows/arm64 -nsis \
  -tags "with_utls,with_gvisor,with_quic,with_wireguard,with_dhcp,with_clash_api"
```

## Layout

```
main.go, app.go, autopatrol.go   Wails bootstrap and bindings
internal/ur/                     URnetwork client: enumerate, bind, egress, gates, tier, registry
internal/cf/                     Cloudflare REST: token verify, Pages deploy, KV, custom domain
internal/sub/                    VLESS URI, Clash, sing-box, proxy-only text
internal/connect/                embedded sing-box tunnel
ui/                              TypeScript + Vite UI
build/                           icons, Windows installer, platform metadata
docs/                            banner and screenshots
```

## Data

Stays on this machine — never committed.

| Path | What |
|---|---|
| `~/.ur/creds-*.json` | per-account key, pinned winner, gate results |
| `~/.ur/cf_tokens.json` | account id → token, used by auto-patrol |
| `~/.loomway/used.json` | duplicate registry |
| `~/.loomway/history.jsonl` | bind and patrol events |
| `projects_state.json` | deployed relays |

Use a dedicated Cloudflare account: a token can create Pages projects and read KV. The token is
held in memory only. Free URnetwork tier: one active exit per account, 30 GiB per day.

## Tests

```bash
go test ./...
```

## License

GPL-3.0. Loomway embeds [sing-box](https://github.com/SagerNet/sing-box), also GPL-3.0.
