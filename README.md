English | [简体中文](README.zh-CN.md)

<p align="center">
  <img src="assets/pinnode-nine-ring.svg" alt="PinNode" width="128">
</p>

<h1 align="center">PinNode</h1>

<p align="center">
  Turn any Android phone into a temporary, PIN-paired Tailscale jump box — even when the site Wi-Fi has no internet.
</p>

<p align="center">
  <a href="https://github.com/lsy223622/PinNode/releases/latest">
    <img src="https://img.shields.io/github/v/release/lsy223622/PinNode?style=flat-square" alt="Latest Release">
  </a>
  <a href="https://github.com/lsy223622/PinNode/actions/workflows/server.yml">
    <img src="https://github.com/lsy223622/PinNode/actions/workflows/server.yml/badge.svg" alt="Server CI">
  </a>
  <a href="https://github.com/lsy223622/PinNode/actions/workflows/android.yml">
    <img src="https://github.com/lsy223622/PinNode/actions/workflows/android.yml/badge.svg" alt="Android CI">
  </a>
  <img src="https://img.shields.io/badge/Go-1.27.3-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27.3">
  <img src="https://img.shields.io/badge/Android-13%2B%20(API%2033%2B)-3DDC84?style=flat-square&logo=android&logoColor=white" alt="Android 13+">
  <a href="LICENSE">
    <img src="https://img.shields.io/badge/License-GPL--3.0-blue?style=flat-square" alt="License: GPL-3.0">
  </a>
</p>

<p align="center">
  <a href="#quick-start">Quick Start</a> ·
  <a href="#built-in-templates">Templates</a> ·
  <a href="#how-it-works">How It Works</a> ·
  <a href="#documentation">Docs</a>
</p>

<p align="center">
  <img src="docs/screenshots/android-pairing.png" alt="PinNode Android 6-digit PIN pairing screen" width="260">&nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/screenshots/android-connected.png" alt="PinNode Android connected rescue jump box status" width="260">
</p>
<p align="center">
  <sub>Android client: 6-digit PIN pairing &nbsp;·&nbsp; Dual-network jump box status (Tailscale over cellular, LAN over Wi-Fi)</sub>
</p>

<p align="center">
  <img src="docs/screenshots/server-console.png" alt="PinNode Server Admin Console showing pending PIN and active jump box" width="720">
</p>
<p align="center">
  <sub>PinNode Server Console: pending one-time PINs, active node health, and real-time route state</sub>
</p>

---

## Why PinNode?

Need to troubleshoot an on-site router, NAS, or isolated LAN where the Wi-Fi has **no WAN access**, or hand a temporary Tailscale node to someone on site without sharing your Tailscale login?

PinNode splits the job cleanly: **PinNode Server** holds your Tailscale OAuth credentials and defines the node policy, while **PinNode Android** only needs a **one-time 6-digit PIN** to join, run, and automatically clean up after itself.

- **Zero credentials on the phone** — Tailscale OAuth secrets stay encrypted on your server. The phone only gets a single-use, 10-minute auth key and a session token.
- **Dual-network rescue mode** — When site Wi-Fi has no internet, PinNode pins Tailscale control, WireGuard/DERP, and non-LAN traffic to **mobile data**, while forwarding only the authorized LAN prefixes over **Wi-Fi** (fail-closed, never falls back silently).
- **Coexists with official Tailscale** — Uses its own package ID (`com.lsy223622.pinnode`) and data directory, so it never touches your personal Tailscale app.
- **Admin control & auto-cleanup** — Live config updates (`PATCH` with optimistic locking), real-time console & SSE logs, and automatic route withdrawal + device deletion when the session ends.

## Built-in Templates

Every template runs on the same session state machine — templates are just convenient starting presets in the admin UI:

| Template | Traffic Path | What It Does |
| --- | --- | --- |
| **Rescue Connection** | Control/non-LAN → Cellular · LAN → Wi-Fi | Advertises the current Wi-Fi gateway as a `/32` route while keeping Tailscale connected over cellular. |
| **Wi-Fi Subnet Router** | Default OS network selection | Advertises the normalized IPv4 subnet of the connected Wi-Fi network (or custom CIDRs). |
| **Exit Node** | Default OS network selection | Advertises `0.0.0.0/0` & `::/0` as an exit node, or routes this phone through another exit node. |
| **Normal Node** | Default OS network selection | Joins the tailnet as a standard managed device (accepts tailnet DNS/routes, advertises no LAN). |

## How It Works

```mermaid
flowchart LR
    Admin["Admin Browser"] -->|"1. Save profile & create 6-digit PIN"| Server["PinNode Server (Go + SQLite)"]
    Server <-->|"OAuth / API (encrypted at rest)"| TS["Tailscale API"]
    Phone["PinNode Android"] -->|"2. Redeem PIN (idempotent)"| Server
    Server -->|"3. One-time auth key + session config"| Phone
    Phone -->|"4. Join tailnet (provisioning hostname)"| TS
    Phone -->|"5. Bind stable node ID & sync revisions"| Server
```

1. **Create a PIN**: In the admin web UI, pick a Tailscale credential, choose a template or custom config, and generate a 6-digit PIN (5-minute TTL, single-use).
2. **Redeem & Join**: On the phone, enter the server URL and PIN. The server mints a single-use, pre-authorized, non-ephemeral auth key (`tag:pinnode` in release, `tag:pinnode-test` in debug).
3. **Bind by Stable Node ID**: Once the device joins with its random provisioning hostname, the server verifies its creation time, tag, and non-ephemeral state, binds its exact `nodeId` in SQLite, sets an optional static Tailscale IPv4, and enables the exact routes.
4. **Sync & Clean Up**: The phone syncs config revisions on a schedule. When the session expires, the app closes (`onAppClose`), the network drops, or the admin clicks **Stop**, the server withdraws enabled routes, deletes the device from Tailscale, and revokes any leftover auth key.

## Quick Start

### 1. Run PinNode Server

Download the `linux-amd64` archive from [GitHub Releases](https://github.com/lsy223622/PinNode/releases), or build from source (requires Go `1.27.3`):

```bash
git clone https://github.com/lsy223622/PinNode.git
cd PinNode
cd server && go build -o ../pinnode-server . && cd ..
```

Create a state directory and prepare your environment variables (PinNode Server reads process env vars directly — it does **not** parse `.env` files itself):

```bash
sudo install -d -m 700 -o pinnode -g pinnode /var/lib/pinnode
cp server/.env.example pinnode.env
$EDITOR pinnode.env
```

Minimum variables to set:

```bash
PINNODE_LISTEN_ADDR=127.0.0.1:6633
PINNODE_TAILNET=your-tailnet.example
PINNODE_DATABASE_PATH=/var/lib/pinnode/pinnode.db
PINNODE_SECRET_PATH=/var/lib/pinnode/pinnode.secret
PINNODE_ALLOW_REMOTE_SETUP=false
```

Load the environment, start the server, and verify `/healthz`:

```bash
set -a && . ./pinnode.env && set +a
./pinnode-server

curl http://127.0.0.1:6633/healthz
# {"status":"ok"}
```

> [!IMPORTANT]
> On first boot, the server creates a 32-byte root key at `pinnode.secret` next to the SQLite file. **Back up `pinnode.db` (via `pinnode-server backup`) and `pinnode.secret` as a pair, stored separately.** Once `pinnode.secret` exists, it is authoritative and env vars cannot override it.

### 2. Initialize Admin & Tailscale Credential

First-time admin setup is restricted to `localhost` by default. If the server is remote, forward the port over SSH:

```bash
ssh -L 6633:127.0.0.1:6633 user@your-server
```

Open `http://127.0.0.1:6633/`, create the admin account (password ≥ 15 characters), and add a **Tailscale OAuth client** (recommended over 90-day API tokens):

- **Required OAuth scopes**: `auth_keys`, `devices:core`, `devices:routes`
- **Tag alignment**: Grant the OAuth client permission to assign `tag:pinnode` (for release builds) or `tag:pinnode-test` (for debug builds), and configure matching `tagOwners` / `autoApprovers` in your tailnet ACL policy.

> [!TIP]
> For remote access, always put PinNode Server behind an HTTPS reverse proxy (Nginx/Caddy/Traefik) and set `PINNODE_TRUSTED_PROXY_CIDRS` to your proxy's IP/CIDR. See [`deploy/nginx.conf`](deploy/nginx.conf) and [`deploy/pinnode.service`](deploy/pinnode.service).

### 3. Pair an Android Device

1. Install the signed APK from [GitHub Releases](https://github.com/lsy223622/PinNode/releases) (requires Android 13+ / API 33+).
2. Enter your PinNode Server's HTTPS URL (hidden automatically on fixed-server custom builds).
3. Grant the Android VPN permission.
4. Enter the 6-digit PIN from the admin console.

## Configuration & Session Reference

<details>
<summary><strong>Server Environment Variables</strong></summary>

| Variable | Default / Example | Description |
| --- | --- | --- |
| `PINNODE_LISTEN_ADDR` | `:6633` (release) / `:6634` (debug) | HTTP listen address. Use `127.0.0.1:6633` behind a reverse proxy. |
| `PINNODE_TAILNET` | `-` (example: `example.com`) | Target tailnet name. Set explicitly in production. |
| `PINNODE_TAILSCALE_BASE_URL` | `https://api.tailscale.com` | Override only for local testing/mocking. |
| `PINNODE_DATABASE_PATH` | `data/pinnode.db` | SQLite database path (WAL mode). |
| `PINNODE_SECRET_PATH` | `<db-dir>/pinnode.secret` | Instance root key path (used only when DB-adjacent key doesn't exist yet). |
| `PINNODE_INSTANCE_KEY` | unset | Base64-encoded 32-byte root key (used only on fresh deploy without key file). |
| `PINNODE_CODE_TTL` | `5m` | Pairing PIN lifetime. |
| `PINNODE_PROVISIONING_TTL` | `10m` | Auth key & device provisioning window (min `1m`). |
| `PINNODE_SYNC_LEASE_TTL` | `5m` | Cleanup lease TTL for `onAppClose` sessions (min `2m`). |
| `PINNODE_ADMIN_SESSION_TTL` | `12h` | Admin browser session lifetime (`15m`–`7d`). |
| `PINNODE_POW_DIFFICULTY` | `18` | Login/setup SHA-256 PoW difficulty (`16`–`24`). |
| `PINNODE_ALLOW_REMOTE_SETUP` | `false` | Allow first-time admin setup from non-loopback clients. |
| `PINNODE_TRUSTED_PROXY_CIDRS` | empty | Trusted reverse-proxy CIDRs for `X-Forwarded-*` headers. |

</details>

<details>
<summary><strong>Session Config Options</strong></summary>

| Field | Effect |
| --- | --- |
| `networkMode` | `default` (prefer unmetered OS network) or `cellular` (control/non-LAN on mobile data, `wifiRoutes` on Wi-Fi). |
| `acceptRoutes` / `acceptDNS` | Maps to Tailscale `RouteAll` / `CorpDNS`. |
| `tailscaleIp` | Assigns a specific Tailscale IPv4 (`100.64.0.0/10`) after device binding. |
| `useExitNode` | Routes phone traffic through an exit node (by ID, IP, or `auto:any`). |
| `subnetRouter` + `advertiseRoutes` | Advertises and server-approves up to 16 normalized CIDRs. |
| `autoGatewayRoute` | Adds the current Wi-Fi IPv4 gateway as a `/32` (mutually exclusive with `autoWiFiSubnetRoute`). |
| `autoWiFiSubnetRoute` | Adds the normalized IPv4 subnet of the current Wi-Fi interface. |
| `advertiseExitNode` | Advertises `0.0.0.0/0` and `::/0` (never bound to `wifiRoutes`). |
| `exitPolicy` | Auto-exit on duration (`afterConfigSeconds`, `afterLoginSeconds`), timestamp (`at`), `networkChange` (`any-change`, `wifi-lost`, `cellular-lost`), or `onAppClose`. |

</details>

## Building from Source

```bash
# Server unit tests & vet
cd server && go test ./... && go vet ./...

# Go tests (excluding Android NDK libtailscale)
make go-test

# Android unit tests & debug APK (outputs ./pinnode-debug.apk)
make pinnode-debug
```

- **Android build toolchain**: Min API `33` (Android 13), Compile/Target API `36`, NDK `30.0.16248370`, Java/Kotlin `17`, AGP `8.13.0`, Kotlin `1.9.22`. Run `make androidsdk` to bootstrap SDK packages.
- **Fixed-server custom APK**: Copy `android/local.properties.example` to `android/local.properties` and set `pinnode.serverUrl`, `pinnode.serverName`, and `pinnode.serverLocked=true`. Custom builds use the `.custom` app ID suffix (and `.debug` for debug builds).

## Current Scope & Known Boundaries

- **Dual-network `cellular` mode**: Verified on an Android 16 reference device; other OEMs, modems, and IPv6 topologies should be tested on target hardware before production reliance.
- **OEM force-kills**: Force-stopping the app may skip Android lifecycle callbacks; VPN stops with the process, while remote cleanup finishes on next app launch or when the server's `onAppClose` lease expires.
- **Boot persistence**: Normal process/session recovery is implemented; physical device reboot recovery is not separately validated.
- **Tailscale API outages**: Control-plane errors can delay route withdrawal or device deletion even after the local VPN stops; the server reaper retries automatically.
- **Advanced Tailscale prefs**: Fields like `runSSHServer`, `runWebClient`, `appConnector`, and `remoteConfig` are mapped to backend prefs, but not every combination has live tailnet test coverage.

## Documentation

| Document | Description |
| --- | --- |
| [Server Operations (`server/README.md`)](server/README.md) | Production deployment (systemd + Nginx), OAuth setup, backups, credential rotation, and password recovery |
| [Architecture (`docs/architecture.md`)](docs/architecture.md) | Component design, state machine, dual-network socket binding, and lifecycle handoff |
| [HTTP API v1 (`docs/api.md`)](docs/api.md) | Human-readable API v1 reference and stable error codes |
| [OpenAPI 3.1 (`docs/openapi.yaml`)](docs/openapi.yaml) | Machine-readable API contract |
| [Threat Model (`docs/threat-model.md`)](docs/threat-model.md) | Assets, trust boundaries, cryptographic controls, and residual risks |
| [Releasing (`docs/releasing.md`)](docs/releasing.md) | Versioning, APK signing, release assets, and pre-release checklist |
| [Upstream Changes (`docs/upstream-changes.md`)](docs/upstream-changes.md) | Minimal patch against Tailscale `v1.102.4` (`netstack.go` & JNI bridge) |

## Security & License

- **Security reports**: Please report vulnerabilities privately via [GitHub Security Advisories](https://github.com/lsy223622/PinNode/security/advisories/new) — see [`SECURITY.md`](SECURITY.md). Never include credentials, tokens, or database backups in public issues.
- **License**: PinNode is licensed under [GNU General Public License v3.0](LICENSE). Upstream Tailscale code and third-party notices are preserved in [`LICENSES.md`](LICENSES.md), [`NOTICE`](NOTICE), and [`PATENTS`](PATENTS).
