<div align="center">

<img src="cmd/admin/assets/icon.png" width="84" alt="Noduno logo">

# Noduno

**Self-hosted cross-platform device management, remote control, endpoint restrictions, and fleet automation in Go.**

[![CI](https://github.com/haverfalat/noduno/actions/workflows/ci.yml/badge.svg)](https://github.com/haverfalat/noduno/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/haverfalat/noduno?label=version)](https://github.com/haverfalat/noduno/releases)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux%20%7C%20Android%20%7C%20Web-2b3137)](#platform-compatibility)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

</div>

---

Noduno is a versatile, self-hosted device management and remote administration platform built for mixed-OS environments, from corporate IT fleets, offices, and remote support teams to labs, kiosks, digital signage, schools, and homelabs. It ships as three Go binaries backed by PostgreSQL: a Fiber v3 API and WebSocket relay server, a lightweight native OS agent with supervisor/worker OTA rollback, and a single Fyne v2 admin console that compiles natively for desktop **and** to WebAssembly for browsers.

No third-party cloud relay, no per-seat licensing, and no separate web frontend to maintain.

<p align="center">
  <img src="docs/screenshots/01-devices-dashboard.png" alt="Noduno Devices Dashboard" width="100%">
  <br>
  <em>Main fleet dashboard with live presence, OS/resource columns, quick bulk action toolbar, list/grid views, and global Command Palette (Cmd/Ctrl+K).</em>
</p>

---

## Table of Contents

- [Why Noduno](#why-noduno)
- [Feature Showcase](#feature-showcase)
  - [Fleet Dashboard, Thumbnail Grid, and Command Palette](#fleet-dashboard-thumbnail-grid-and-command-palette)
  - [Composable Device Restrictions and Lockdown Controls](#composable-device-restrictions-and-lockdown-controls)
  - [Live Screen Casting](#live-screen-casting)
  - [Deep Native Remote Control](#deep-native-remote-control)
  - [Zero-Compiler Group Installers and GitHub Auto-Sync](#zero-compiler-group-installers-and-github-auto-sync)
  - [Cross-Platform Port Forwarding and CIDR VPN Routes](#cross-platform-port-forwarding-and-cidr-vpn-routes)
  - [Scoped Hierarchical IAM and Tamper-Evident Audit Logs](#scoped-hierarchical-iam-and-tamper-evident-audit-logs)
  - [Persistent Task Scheduler and Multi-Format Exports](#persistent-task-scheduler-and-multi-format-exports)
- [Platform Compatibility](#platform-compatibility)
- [Installation](#installation)
  - [API Server](#api-server)
  - [Device Agents (Windows, macOS, Linux, Android)](#device-agents-windows-macos-linux-android)
  - [Admin Console (Desktop and Browser)](#admin-console-desktop-and-browser)
- [Quick Start (Local Development)](#quick-start-local-development)
- [Configuration and Permissions](#configuration-and-permissions)
- [Architecture and Documentation](#architecture-and-documentation)
- [Troubleshooting and FAQ](#troubleshooting-and-faq)
- [Contributing](#contributing)
- [License](#license)

---

## Why Noduno

Most open-source remote administration tools force a tradeoff between consumer screen-sharing apps (no RBAC, no audit trail, no policy or lockdown controls) and heavyweight enterprise RMM suites (dozens of services, slow web stacks, paid tiers for basic features). Noduno is built to be an all-arounder across environments with practical, native engineering:

- **Single shared admin UI for desktop and web:** One Go/Fyne codebase powers the native macOS/Windows/Linux admin app and the responsive `/web/` WebAssembly console served directly by the API binary.
- **Versatile across environments:** Manage corporate workstations, unattended servers, kiosks, Android TV displays, engineering machines, shared labs, or personal fleets from one console, with scoped IAM, bulk orchestration, live screen casting, and composable endpoint restrictions built in.
- **Pre-login and elevated OS control:** Windows agents run in Session 0 (`SYSTEM`) with `Winlogon`/UAC desktop switching and `Ctrl+Alt+Del` (`SendSAS`); macOS uses a two-stage `LaunchDaemon` + `LaunchAgent` architecture; Linux discovers active X11/Wayland/greeter sessions via `loginctl` and captures V4L2 webcams in pure Go.
- **Zero-friction fleet updates:** Self-hosted servers can automatically sync signed-checksum GitHub Releases (`haverfalat/noduno`) and stamp group enrollment credentials onto agent binaries on the fly without a Go compiler on the server.

---

## Feature Showcase

### Fleet Dashboard, Thumbnail Grid, and Command Palette

Manage hundreds of endpoints from a compact, keyboard-driven interface. Switch between a sortable detail table and a live-updating **Thumbnail Grid** with a custom tile-size slider to monitor an entire fleet or group at a glance. Every bulk action (commands, file push, alerts, services, processes, power, restrictions, screen cast) operates on the current selection or the active group filter through a centralized bulk execution engine with per-target status reporting.

Press `Cmd/Ctrl+K` from anywhere to jump to any device, tab, or bulk action.

<p align="center">
  <img src="docs/screenshots/11-devices-grid.png" alt="Noduno Live Thumbnail Grid" width="100%">
  <br>
  <em>Live Thumbnail Grid view with adjustable tile size slider, refresh interval, State/Group filters, compact active restriction counts, and illustrative desktop preview thumbnails.</em>
</p>

<p align="center">
  <img src="docs/screenshots/10-command-palette.png" alt="Noduno Global Command Palette" width="100%">
  <br>
  <em>Global Command Palette (Cmd/Ctrl+K) searching across devices, views, and bulk actions without leaving the keyboard.</em>
</p>

### Composable Device Restrictions and Lockdown Controls

Lock down an individual endpoint, an entire device group, or an ad-hoc selection with four independent controls that can be combined freely or triggered via presets (**Focus Lock** and **Blackout**), useful for incident response, unattended maintenance, kiosks, exam rooms, and shared workstations:

- **Disable Internet:** Blocks outbound network access on the endpoint while explicitly preserving the Noduno API connection so operators never lose remote control.
- **Lock Screen Overlay:** Displays a fullscreen lock overlay with a custom operator message and hardens against Task Manager / bypass attempts.
- **Lock Keyboard and Mouse Input:** Freezes local physical input while remote admin mouse and keyboard control continue to work normally.
- **Disable Monitor:** Blanks displays and keeps them locked until an operator re-enables them.

<p align="center">
  <img src="docs/screenshots/03-restrictions-dialog.png" alt="Device Restrictions and Lockdown Controls dialog" width="100%">
  <br>
  <em>Composable Device Restrictions targeting specific devices or groups, with custom lock messages and one-click presets.</em>
</p>

### Live Screen Casting

Broadcast the operator's screen to one device, a group, or a bulk selection in either **Fullscreen (Locked)** mode (disabling local input while presenting) or **Windowed (Unlocked)** mode, suited for onboarding, live training, digital signage, control rooms, and shared-screen presentations.

Casting reuses the same low-latency binary framing (`NDP2`) and direct LAN/P2P relay path as remote desktop, supports configurable FPS, quality, and resolution targets, and continues running in the background with a live control bar so operators can keep using the admin console while presenting.

<p align="center">
  <img src="docs/screenshots/04-screen-cast-dialog.png" alt="Live Screen Casting dialog" width="100%">
  <br>
  <em>Live Screen Cast configuration with display picker, fullscreen locked vs. windowed modes, FPS/quality controls, and background casting.</em>
</p>

### Deep Native Remote Control

Double-click any device to open its dedicated management window with lazy-loaded tabs so unopened modules never waste bandwidth or open idle WebSockets:

- **Remote Desktop & Multi-Monitor:** Adaptive JPEG/PNG streaming with `media_v2` dirty-region patches, single-display or composited multi-monitor layouts (`side_by_side`, `stacked`, `grid`), quality presets, fullscreen mode, PNG screenshot capture, and live FPS/bandwidth telemetry.
- **Interactive PTY Terminal:** Real remote shells with elevation/account switching and saved multiline command snippets.
- **File Manager, Processes, Services, Registry & Hardware:** Browse/upload/download files, inspect/terminate processes, control OS services, browse Windows Registry or Unix configs, inspect storage/hardware, send native alert popups, and access on-demand clipboard or native OS location providers.
- **Webcam and Audio (Microphone + System Loopback):** Stream webcam feeds and listen to either microphone input or system audio playback (WASAPI loopback on Windows, Core Audio tap on macOS, PulseAudio/PipeWire monitor sources on Linux).

<p align="center">
  <img src="docs/screenshots/02-device-overview.png" alt="Device Overview and Quick Controls" width="100%">
  <br>
  <em>Device detail view for a Windows workstation showing live telemetry, display inventory, quick action buttons, and categorized system modules.</em>
</p>

### Zero-Compiler Group Installers and GitHub Auto-Sync

Every device group automatically receives an enrollment secret and ready-to-share public installer URLs matching the group name case-insensitively:

```text
https://noduno.example.com/<group>/windows/amd64
https://noduno.example.com/<group>/darwin/arm64
https://noduno.example.com/<group>/linux/amd64
https://noduno.example.com/<group>/android
```

When an endpoint downloads its installer URL, the API server takes the cached base binary for that platform and appends a compact binary configuration trailer (`NODUNOCFG1`) containing the server URL and group enrollment secret. No Go toolchain is needed on the server, and every new machine immediately installs the latest release into the right group.

On the agent side, a lightweight **supervisor/worker** process polls `/agent/update/{os}/{arch}` every 30 seconds, verifies SHA-256 digests, runs `-self-test` against the candidate binary, monitors a 60-second health trial, and automatically rolls back if anything fails. Self-hosted servers can also auto-sync new releases from `haverfalat/noduno` via `noduno-manifest.json` (enabled by default, opt-out with `NODUNO_AUTO_SYNC=false`).

<p align="center">
  <img src="docs/screenshots/07-groups-installers.png" alt="Device Groups and Self-Enrolling Installers" width="100%">
  <br>
  <em>Device Groups view with per-group enrollment, installer links, and group-scoped Restrictions and Screen Cast shortcuts.</em>
</p>

<p align="center">
  <img src="docs/screenshots/09-updates.png" alt="OTA Updates and GitHub Release Sync" width="100%">
  <br>
  <em>Updates and rollout view supporting one-click GitHub Release sync, manual binary publishing, and per-device version tracking.</em>
</p>

### Cross-Platform Port Forwarding and CIDR VPN Routes

Access internal services behind NAT without installing third-party VPN daemons:

- **Port Forwarding:** Persistent per-device TCP forwarding rules stored in PostgreSQL that dial any target `host:port` (defaulting to `127.0.0.1`) over an audited `port_forward` session.
- **CIDR VPN Routes:** Define per-device subnet rules (for example, `10.24.0.0/16`) with multi-device activation lists and live CIDR TCP tunneling across Windows, macOS, and Linux. Tailscale is never required.

### Scoped Hierarchical IAM and Tamper-Evident Audit Logs

Control who can touch which devices with fine-grained server-side authorization:

- **Scoped RBAC + ABAC:** Assign any of 8 built-in roles or custom roles at `global`, `device_group`, or individual `device` scope. Organize users into nested account groups with cycle detection, apply direct permission overrides or conditional allow/deny policies (explicit `deny` always wins), and test access before deploying with the built-in **Permission Simulator**.
- **Account Lifecycle & Safety:** Manage account states (`active`, `disabled`, `suspended`, `pending`, `expired`), revoke active sessions, and rely on last-admin and self-promotion guards.
- **Hash-Chained Audit Trail:** Every administrative action, session open, restriction change, and denied attempt is recorded in PostgreSQL with an append-only SHA-256 hash chain, trace IDs, latency, and redacted metadata. Search logs using structured query syntax (for example, `user:aszka sev:warning -heartbeat`) and export directly to CSV or JSON.

<p align="center">
  <img src="docs/screenshots/05-iam-access.png" alt="IAM and Access Control" width="100%">
  <br>
  <em>IAM and Access panel covering Accounts, Account Groups, Roles, Policies, and the Permission Simulator.</em>
</p>

<p align="center">
  <img src="docs/screenshots/06-audit-logs.png" alt="Audit Logs with Advanced Search" width="100%">
  <br>
  <em>Tamper-evident Audit Logs with structured search, category/severity filters, trace IDs, and double-click event inspection.</em>
</p>

### Persistent Task Scheduler and Multi-Format Exports

Automate recurring maintenance with a PostgreSQL-backed **Scheduler** supporting cron expressions, intervals, timezones, pause/resume, manual `Run Now`, and atomic job claims that survive server restarts without duplicate runs. Interactive and privacy-sensitive capabilities (screen, camera, audio, clipboard, location) are strictly blocked from unattended scheduling.

Export fleet inventory, audit trails, and operational reports off the UI thread into **CSV, JSON, JSONL, XLSX, TXT, PDF, or ZIP** bundles with full RBAC enforcement.

<p align="center">
  <img src="docs/screenshots/08-scheduler.png" alt="Persistent Task Scheduler" width="100%">
  <br>
  <em>Persistent PostgreSQL Task Scheduler managing recurring cron and interval actions with execution history.</em>
</p>

---

## Platform Compatibility

Noduno reports real OS capabilities per device (`Report.Capabilities`) and gates UI controls accordingly instead of silently failing.

| Capability | Windows (amd64/arm64) | macOS (arm64/amd64) | Linux (amd64/arm64) | Android / Android TV |
| :--- | :--- | :--- | :--- | :--- |
| Service / Daemon & OTA Rollback | Windows SCM (`SYSTEM`) | `LaunchDaemon` + `LaunchAgent` | `systemd` (`root`) | Foreground Service + APK |
| Remote Desktop (View + Control) | Full (incl. `Winlogon` / UAC + `SendSAS`) | Full (requires Screen Recording & Accessibility) | X11 full; Wayland via portal/pipewire | MediaProjection view + Accessibility control |
| Multi-Monitor Compositing | Supported | Supported | X11 supported | Single display |
| Live Screen Casting (Receiver) | Fullscreen & Windowed | Fullscreen & Windowed | Fullscreen & Windowed | Supported |
| Device Restrictions (Net/Lock/Input/Blackout) | Full (Firewall + Overlay + Input + Monitor) | Supported | Supported (X11/network) | Limited to OS APIs |
| Interactive PTY Terminal | PowerShell / cmd | Native PTY (`/bin/zsh`, etc.) | Native PTY (`/bin/bash`, etc.) | Shell where permitted |
| File Manager | Full | Full | Full | App/shared storage |
| Webcam Capture | Native | AVFoundation (TCC required) | Pure-Go V4L2 (no external deps) | Not supported |
| Audio (Mic + System Loopback) | WASAPI Mic + Loopback | CoreAudio Mic + System Tap | PulseAudio / PipeWire Mic + Monitor | Not supported |
| Port Forward & CIDR VPN Routes | Supported | Supported | Supported | Not supported |
| Alert Popups (`ui.popup`) | Native dialog | Native dialog | Native dialog | Android Notification |
| Native Location (`loc.get`) | `GeoCoordinateWatcher` | `CoreLocation` | `gpsd` | Not supported |

**Admin Console Targets:**
- **Native Desktop:** Windows (`amd64`), macOS (`arm64` / `amd64`), Linux (`amd64` / `arm64`).
- **Browser (`/web/`):** Served directly by the API server as Go WebAssembly with a responsive layout for desktop and mobile viewports.

---

## Installation

### API Server

#### Prerequisites
- PostgreSQL 14+ (schema initializes and migrates idempotently on startup from `internal/api/schema.sql`).
- Go 1.26+ if building from source, or download the prebuilt `noduno-api-*` binary from [GitHub Releases](https://github.com/haverfalat/noduno/releases).

#### Build and Run

```bash
git clone https://github.com/haverfalat/noduno.git
cd noduno
go build -o bin/api ./cmd/api

# Create the initial administrator account
DATABASE_URL="postgres://noduno:secret@127.0.0.1:5432/noduno?sslmode=disable" \
  ./bin/api -create-admin admin -password "ChangeMeNow!"

# Start the API server (also serves /web/ if NODUNO_WEB_DIR is set)
DATABASE_URL="postgres://noduno:secret@127.0.0.1:5432/noduno?sslmode=disable" \
  NODUNO_LISTEN="0.0.0.0:8787" \
  NODUNO_WEB_DIR="$PWD/bin/web-admin" \
  ./bin/api
```

Place the API behind a TLS-terminating reverse proxy (Caddy, Nginx, or Traefik) with WebSocket upgrade support for production deployments. See [docs/self-hosting.md](docs/self-hosting.md) and [DEPLOYMENT.md](DEPLOYMENT.md) for reverse proxy and systemd service examples.

### Device Agents (Windows, macOS, Linux, Android)

#### Option 1: Zero-Compiler Group Installer URL (Recommended)

Create a group in the Admin Console (for example, `Engineering`), then download and run its platform URL on the target device:

- **Windows (PowerShell as Administrator):**
  ```powershell
  Invoke-WebRequest "https://noduno.example.com/Engineering/windows/amd64" -OutFile noduno-agent.exe
  .\noduno-agent.exe
  ```
- **macOS (Apple Silicon):**
  ```bash
  curl -fsSL "https://noduno.example.com/Engineering/darwin/arm64" -o noduno-agent
  chmod +x noduno-agent
  sudo ./noduno-agent -setup-permissions
  sudo ./noduno-agent
  ```
- **Linux (x86_64):**
  ```bash
  curl -fsSL "https://noduno.example.com/Engineering/linux/amd64" -o noduno-agent
  chmod +x noduno-agent
  sudo ./noduno-agent
  ```
- **Android / Android TV:**
  Download `https://noduno.example.com/Engineering/android` (APK), install it on the device, and grant the Accessibility and Screen Capture prompts as needed. See [docs/android.md](docs/android.md) for ADB and Android TV setup.

#### Option 2: Manual CLI Enrollment

```bash
./bin/agent -install -server "https://noduno.example.com" -token "<group-or-invite-token>"
```

To cleanly decommission and remove an agent:

```bash
./bin/agent -uninstall
```

### Admin Console (Desktop and Browser)

- **Prebuilt Desktop App:** Download from [GitHub Releases](https://github.com/haverfalat/noduno/releases) or directly from your API server's `/admin/installer/<os>/<arch>` endpoint.
- **Build Native Desktop App from Source:**
  ```bash
  go build -o bin/admin ./cmd/admin
  # On macOS, package as a .app bundle with icon and Info.plist:
  sh scripts/package-admin.sh
  ```
- **Build Browser WebAssembly Console (`/web/`):**
  ```bash
  sh scripts/build-web-admin.sh
  # Then run the API with NODUNO_WEB_DIR="$PWD/bin/web-admin" and open https://noduno.example.com/web/
  ```

---

## Quick Start (Local Development)

Run a complete local stack (PostgreSQL + API server + Browser Admin) in minutes:

```bash
# 1. Start local PostgreSQL (.local/data) and run the API on http://127.0.0.1:8787
sh scripts/dev.sh

# 2. In a second terminal, create a local admin account
DATABASE_URL="host=$PWD/.local dbname=noduno_dev" \
  go run ./cmd/api -create-admin admin -password "dev-password"

# 3. Build and launch the native desktop Admin Console
go run ./cmd/admin

# 4. (Optional) Build the WebAssembly console and serve it at http://127.0.0.1:8787/web/
sh scripts/build-web-admin.sh
NODUNO_WEB_DIR="$PWD/bin/web-admin" sh scripts/dev.sh
```

Run the full test suite (unit, integration, and package boundary tests):

```bash
TEST_DATABASE_URL="host='$PWD/.local' dbname=noduno_dev" \
  go test -count=1 ./internal/... ./cmd/admin/... ./cmd/agent/...
```

---

## Configuration and Permissions

### Key Server Environment Variables

| Variable | Default | Description |
| :--- | :--- | :--- |
| `DATABASE_URL` | *(required)* | PostgreSQL connection string (`postgres://...` or Unix socket `host=... dbname=...`). |
| `NODUNO_LISTEN` | `:8787` | Address and port the API server binds to. |
| `NODUNO_WEB_DIR` | *(empty)* | Directory containing the built WebAssembly console (`bin/web-admin`) to serve at `/web/`. |
| `NODUNO_GITHUB_REPO` | `haverfalat/noduno` | GitHub repository used for OTA release sync and base installer downloads. |
| `NODUNO_AUTO_SYNC` | `true` | Automatically sync new releases from `NODUNO_GITHUB_REPO` (`false` to manage releases manually). |

### OS Permission Notes

- **macOS:** Apple TCC blocks `root` LaunchDaemons from Screen Recording, Camera, Microphone, and Accessibility. Noduno uses a two-stage `LaunchDaemon` + logged-in `LaunchAgent` design and provides `-setup-permissions` to guide TCC approval without bypassing OS controls.
- **Windows:** Installing as a Windows Service runs the agent under `SYSTEM` (Session 0), enabling pre-login remote desktop (`Winlogon`), UAC prompt interaction, `Ctrl+Alt+Del` (`SendSAS`), and firewall-backed internet restrictions.
- **Linux:** Running under `systemd` as `root` enables service management, `loginctl` session discovery, and network restrictions. Webcam capture uses Linux V4L2 directly in Go with no external binaries required.
- **Android:** Remote viewing requires MediaProjection consent; remote touch/navigation requires enabling the Noduno Accessibility Service.

---

## Architecture and Documentation

```text
cmd/
  api/           Fiber v3 HTTP + WebSocket API server and relay
  agent/         Cross-platform supervisor/worker agent and OS modules
  admin/         Shared Fyne v2 desktop & WebAssembly admin console
internal/
  actions/       Canonical action catalog, schemas, and scheduler rules
  api/           Routes, IAM engine, WebSocket relay, OTA sync, scheduler, audit
  capabilities/  Canonical capability IDs and OS compatibility evaluation
  client/        Shared HTTP/WebSocket client for agent and admin
  deployment/    Cross-platform installer, supervisor/worker OTA updater, uninstaller
  permissions/   Permission catalog and 8 built-in system roles
  protocol/      Shared typed wire protocol structs
  transport/     NDP2 binary framing, X25519 + ChaCha20-Poly1305 AEAD, TLS 1.3, Zstd
scripts/         Local dev DB, web-admin WASM builder, macOS packaging
docs/            In-depth guides and screenshots
```

Additional documentation:
- [Architecture Overview](docs/architecture.md)
- [Self-Hosting Guide](docs/self-hosting.md)
- [Deployment Reference](DEPLOYMENT.md)
- [Android & Android TV Guide](docs/android.md)
- [Development Guide](docs/development.md)
- [Releasing & CI/CD](docs/releasing.md)
- [Engineering Guidelines](AGENTS.md)

---

## Troubleshooting and FAQ

**Can I run Noduno completely air-gapped without contacting GitHub?**
Yes. Set `NODUNO_AUTO_SYNC=false` on the API server and publish compiled agent/admin binaries directly through the **Updates** tab or `PUT /releases/{os}/{arch}?version=<ver>`.

**Why does remote desktop or screen casting fail on macOS after installing?**
macOS requires explicit user approval in **System Settings > Privacy & Security** for Screen Recording and Accessibility (plus Camera/Microphone if used). Run `sudo ./noduno-agent -setup-permissions` and approve the prompts for the logged-in user session.

**Can I control Windows lock screens and UAC prompts?**
Yes. When installed as a Windows Service (`SYSTEM`), the agent switches into the active input desktop (`Winlogon` / UAC) via `OpenInputDesktop` / `SetThreadDesktop` and supports sending `Ctrl+Alt+Del` via `SendSAS`.

**The `/web/` console loads, but live sessions disconnect immediately.**
Ensure your reverse proxy forwards `Upgrade` and `Connection` headers for WebSockets, does not strip the `Origin` header, and has an idle timeout long enough for interactive sessions.

**What happens if a bad OTA agent update is published?**
The agent supervisor verifies the SHA-256 digest, executes `-self-test` on the downloaded binary before switching, and runs a 60-second health trial. If the new worker crashes or fails health checks, the supervisor automatically rolls back to the previous known-good binary.

---

## Contributing

Contributions, bug reports, and platform fixes are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/development.md](docs/development.md) before opening a pull request.

---

## License

Noduno is licensed under the [MIT License](LICENSE).
