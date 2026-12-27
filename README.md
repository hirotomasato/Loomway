<p align="center">
  <img src="docs/banner.png" alt="Loomway" width="100%">
</p>

<p align="center">
  <b>Residential exits from URnetwork, behind Cloudflare Pages VLESS relays.</b><br>
  Windows · macOS · Linux
</p>

<p align="center">
  <a href="../../releases/latest"><img src="https://img.shields.io/badge/download-latest%20release-0b0d10?style=flat-square&logo=github&logoColor=5eead4&labelColor=0b0d10&color=5eead4" alt="Download latest release"></a>
  <a href="../../releases/latest"><img src="https://img.shields.io/badge/Windows%20installer-amd64%20%7C%20arm64-0b0d10?style=flat-square&labelColor=0b0d10&color=5eead4" alt="Windows installer"></a>
  <a href="../../releases/latest"><img src="https://img.shields.io/badge/Linux%20%7C%20macOS-portable-0b0d10?style=flat-square&labelColor=0b0d10&color=5eead4" alt="Linux and macOS"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPL--3.0-0b0d10?style=flat-square&labelColor=0b0d10&color=5eead4" alt="License"></a>
</p>

<p align="center">
  <img src="docs/screenshots/accounts.png" alt="Accounts" width="100%">
</p>
<p align="center">
  <img src="docs/screenshots/connect.png" alt="Connect" width="49%">
  <img src="docs/screenshots/relays.png" alt="Relays" width="49%">
</p>

## How it works

Loomway pins a residential exit from [URnetwork](https://ur.io), checks it against four
reputation gates, deploys a Cloudflare Pages worker that carries VLESS over WebSocket to that
exit, and connects through it.

```
client  →  VLESS + TLS + WS  →  Cloudflare Pages worker  →  HTTPS CONNECT  →  URnetwork exit  →  internet
```

| Gate | Passes when |
|---|---|
| ip-api | not hosting, not proxy, ISP not datacenter |
| IP2Location | `is_proxy=false` |
| IPPure (through the exit) | `isResidential=true` |
| Scamalytics | score ≤ 10, no blacklist hits |

IPPure's score grades the exit: **treasure** ≤ 10, **qualified** ≤ 20, **expanded** ≤ 35, **low** ≤ 50.

## Install

Download `Loomway-amd64-installer.exe` (or `Loomway-arm64-installer.exe`) from
[Releases](../../releases/latest) and run it. It installs to Program Files, adds Desktop and
Start Menu shortcuts, and registers an uninstaller.

`loomway-desktop.exe` is the portable version. On Linux and macOS, build from source.

## Quick start

1. Get a URnetwork key from [ur.io](https://ur.io) and a Cloudflare token with
   *Account Settings: Read*, *Cloudflare Pages: Edit*, *Workers KV Storage: Edit* and
   *DNS: Edit* (for the custom domain).
2. **Accounts → Add keys**: paste one key per line (`label|urn_...` or just `urn_...`).
3. Click a row → **Rescan** to pin a fresh provider and run the four gates.
4. **Countries** shows provider counts per country; click one to rescan an account against it.
5. **Deploy**: paste the Cloudflare token, choose the account and a custom domain, deploy.
   The project name is generated in order (`au5`, `de3`, …) when left empty.
6. **Relays**: copy a node's VLESS URI or subscription, or export all as VLESS, Clash,
   sing-box or base64.
7. **Connect**: pick a relay and start the tunnel.

## Connect

An embedded [sing-box](https://github.com/SagerNet/sing-box) instance, no extra binary.

| Mode | What it does |
|---|---|
| **VPN (TUN)** | Creates the `loomway0` interface and routes all traffic. Needs admin/root (Wintun is bundled on Windows). |
| **Proxy (SOCKS/HTTP)** | Mixed proxy on `127.0.0.1:2080`. No admin rights. |

On TUN the OS resolver is hijacked into sing-box and defaults to DoH over the relay; the relay
host itself resolves through the system resolver. Upload/download counters, health and reconnect
count are shown live. **Auto-reconnect** probes every 30 s and moves to the next relay if the
current one dies. Closing the window stops the tunnel.

**Patrol** checks each exit's egress. **Auto-patrol** (15–240 min) rebinds DOWN/DRIFTED accounts
and hot-updates the relay's Workers KV from `~/.ur/cf_tokens.json`. Events go to
`~/.loomway/history.jsonl`.

## Build from source

Requires Go 1.26, Node 20+ and the [Wails](https://wails.io) v2 CLI. On Linux also GTK3 and
WebKitGTK.

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@latest
./build.sh            # Linux
./build-windows.sh    # Windows amd64
wails dev             # hot reload, Vite on ui/
```

`build.sh` adds `webkit2_41` and the sing-box tags `with_utls, with_gvisor, with_quic,
with_wireguard, with_dhcp, with_clash_api`. Output goes to `build/bin/`.

## Data

| Path | What |
|---|---|
| `~/.ur/creds-*.json` | per-account key, pinned winner, gate results |
| `~/.ur/cf_tokens.json` | account id → token, for auto-patrol |
| `~/.loomway/used.json` | duplicate registry |
| `~/.loomway/history.jsonl` | bind and patrol events |
| `projects_state.json` | deployed relays |

Keys and tokens stay on your machine; the Cloudflare token is kept in memory only. Use a
dedicated Cloudflare account. Free URnetwork tier: one active exit per account, 30 GiB/day.

## Tests

```bash
go test ./...
```

## License

GPL-3.0. Loomway embeds [sing-box](https://github.com/SagerNet/sing-box), also GPL-3.0.
