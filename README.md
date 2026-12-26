<div align="center">

<img src="admin/static/icon.png" width="84" alt="Noduno logo">

# Noduno

**Self-hosted cross-platform RMM, remote desktop, and fleet management built with Go, PostgreSQL, SvelteKit, and Tauri.**

[![CI](https://github.com/haverfalat/noduno/actions/workflows/ci.yml/badge.svg)](https://github.com/haverfalat/noduno/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/haverfalat/noduno?label=version)](https://github.com/haverfalat/noduno/releases)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux%20%7C%20Android%20%7C%20Web-2b3137)](#platform-support)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

</div>

---

Noduno is a self-hosted remote monitoring, remote desktop, and endpoint management platform for Windows, macOS, Linux (desktop and headless servers), and Android. It combines a single Go API server backed by PostgreSQL, a lightweight native device agent with automatic OTA rollback, and a fast SvelteKit 5 + Tauri v2 admin console that runs as a native desktop app, web app, and mobile PWA.

No third-party cloud relay, no per-seat fees, and no bloated stack.

<p align="center">
  <img src="docs/screenshots/01-devices.png" alt="Noduno Fleet Dashboard" width="100%">
  <br>
  <em>Fleet dashboard with live telemetry, device inspector, profile status, and multi-select bulk actions.</em>
</p>

---

## Contents

- [Why Noduno](#why-noduno)
- [Features](#features)
- [Platform Support](#platform-support)
- [Quick Start](#quick-start)
- [Configuration](#configuration)
- [Repository Layout](#repository-layout)
- [FAQ](#faq)
- [License](#license)

---

## Why Noduno

Most self-hosted remote access tools either stop at basic screen sharing (no RBAC, no audit trail, no fleet orchestration) or require deploying a sprawling stack of containers and agents. Noduno keeps the footprint small while covering the full operational lifecycle:

- **One Go API server + PostgreSQL:** Handles REST, WebSocket relay, NDP2 binary framing (`X25519` + `ChaCha20-Poly1305` AEAD + `Zstd`), direct LAN handoff, IAM, task scheduling, and serves the `/web/` console directly.
- **Native desktop, web, and mobile console:** A single SvelteKit 5 + Tailwind v4 frontend compiles to both a static web/PWA bundle (with touch remote desktop controls) and a native Tauri v2 desktop app with multi-window device views, native Win32 screen casting, auto-saved MP4/MP3 recordings, Start Menu integration, and in-place self-updates.
- **Workstations, kiosks, and headless servers together:** Supports pre-login Windows `SYSTEM` (Session 0 / `Winlogon` / UAC / `SendSAS`), macOS `LaunchDaemon` + `LaunchAgent`, Linux X11/Wayland desktops, and headless Linux/Windows servers (`--headless` or auto-detected).
- **Zero-compiler group installers:** Every device group gets public download URLs that stamp the server URL, enrollment secret, and profile directly into cached release binaries on download.

---

## Features

### Remote Desktop, Surveillance, Terminal, and Files

Open any endpoint in a dedicated window with lazy-loaded modules so idle tabs do not consume bandwidth:

- **Remote Desktop & Multi-Monitor:** Adaptive JPEG/PNG streaming with dirty-region tile patches, multi-monitor layouts (`single`, `side_by_side`, `stacked`, `grid`), HDR/ACM color-managed Windows capture, clipboard sync, PNG snapshots, and MP4 recording.
- **Surveillance & Camera/Audio:** Live camera streaming (native MediaFoundation on Windows, AVFoundation on macOS, pure-Go V4L2 on Linux), microphone listen/talkback, system audio loopback capture, and MP3/MP4 auto-save recording.
- **Interactive PTY Terminal:** Real remote shells (`SYSTEM` or logged-in user context) with saved command snippets.
- **File Browser & System Management:** Browse, upload, download files or folders (as folder or ZIP with progress), inspect and terminate processes, manage OS services, browse Windows Registry or Unix configs, and view hardware/storage with volume labels.

<p align="center">
  <img src="docs/screenshots/02-device-overview.png" alt="Device Overview and Telemetry" width="100%">
  <br>
  <em>Per-device overview showing live CPU/RAM/disk/network metrics, hardware inventory, user sessions, restriction state, and quick actions.</em>
</p>

### Agent Profiles and Activity Logging

Define reusable, versioned agent profiles per group and roll out revisions to outdated devices with one click:

- **Application Activity Log:** Tracks foreground applications and window titles with configurable minimum usage thresholds.
- **Disk Activity Log:** Logs file creations, modifications, moves, renames, and deletions. Watches user folders by default, with per-profile toggles for **secondary/mounted drives** and **full filesystem including system files**.
- **Screenshot History:** Periodic high-resolution multi-monitor captures with optional idle skipping.
- **Headless Server Mode:** Automatically detects servers without a display (or force with `--headless` / `NODUNO_HEADLESS=1`), skips GUI-only collectors, and marks GUI tabs as `N/A` in the console.

<p align="center">
  <img src="docs/screenshots/03-profiles.png" alt="Agent Profiles" width="100%">
  <br>
  <em>Versioned agent profiles for workstations, headless servers, and locked-down labs with one-click installer generation.</em>
</p>

### Restrictions, Live Screen Casting, and Bulk Orchestration

Target a single endpoint, a selection, or an entire group:

- **Composable Device Restrictions:** Independently toggle **Disable Internet** (preserves the Noduno API connection), **Lock Screen Overlay** with custom message, **Lock Keyboard/Mouse Input**, and **Disable Monitor**, or apply one-click presets.
- **Live Screen Casting:** Cast the operator screen to one or many endpoints in **Fullscreen (Locked)** or **Windowed (Unlocked)** mode. Runs in the background via the built-in background task bar.
- **Bulk Actions & Persistent Scheduler:** Run bulk commands, file pushes, popups, websites, audio/media broadcasts, and power actions immediately or on cron/interval schedules stored in PostgreSQL.

### Scoped IAM and Tamper-Evident Audit Logs

- **RBAC + ABAC:** Built-in and custom roles scoped to `global`, `device_group`, or individual `device`. Supports nested account groups, explicit allow/deny policies (deny always wins), account lifecycle states, session revocation, and a live **Permission Simulator**.
- **Hash-Chained Audit Log:** Every administrative action, session open, restriction change, and denied request is stored in PostgreSQL with a SHA-256 hash chain, structured search (`user:`, `action:`, `-exclude`), and CSV/JSON/XLSX/PDF/ZIP exports.

<p align="center">
  <img src="docs/screenshots/04-iam.png" alt="IAM and Access Control" width="100%">
  <br>
  <em>Access Control panel managing accounts, nested groups, scoped roles, explicit policies, and the permission simulator.</em>
</p>

<p align="center">
  <img src="docs/screenshots/05-audit.png" alt="Audit Log" width="100%">
  <br>
  <em>Searchable audit trail recording operator sessions, restrictions, config changes, and RBAC denials.</em>
</p>

### Port Forwarding, CIDR VPN Routes, and Mobile Console

- **Network Tunneling:** Persistent per-device TCP port forwarding and CIDR subnet routing without third-party VPN daemons.
- **Mobile Web / PWA:** Full responsive console at `/web/` with touchpad virtual cursor, drag/right-click/scroll controls, and on-screen keyboard input for managing devices from a phone.

<p align="center">
  <img src="docs/screenshots/06-mobile.png" alt="Mobile PWA Console" width="320">
  <br>
  <em>Responsive mobile console served directly from the API server at <code>/web/</code>.</em>
</p>

---

## Platform Support

| Capability | Windows (amd64) | macOS (arm64) | Linux (amd64) | Android / Android TV |
| :--- | :--- | :--- | :--- | :--- |
| Service & OTA Auto-Rollback | Windows SCM (`SYSTEM`) | `LaunchDaemon` + `LaunchAgent` | `systemd` (`root`) | Foreground Service + APK |
| Remote Desktop & Multi-Monitor | Full (`Winlogon` / UAC / `SendSAS`, HDR/ACM) | Full (Screen Recording & Accessibility) | X11 full; Wayland via `grim` | MediaProjection + Accessibility |
| Headless Server Mode | Supported | Supported | Supported (auto-detected) | N/A |
| Live Screen Cast Receiver | Fullscreen & Windowed | Fullscreen & Windowed | Fullscreen & Windowed | Supported |
| Restrictions (Net/Lock/Input/Monitor) | Full | Supported | Supported | OS-limited |
| PTY Terminal & File Manager | Full | Full | Full | Shell / App storage |
| Webcam & Audio (Mic + Loopback) | MediaFoundation + WASAPI | AVFoundation + CoreAudio | Pure-Go V4L2 + Pulse/PipeWire | Not supported |
| Port Forward & CIDR VPN | Supported | Supported | Supported | Not supported |
| Native Location & Popups | Supported | Supported | Supported | Notifications |

**Admin Console:** Native desktop apps for Windows, macOS, and Linux (Tauri v2), plus browser and mobile PWA at `/web/`.

---

## Quick Start

### 1. Run the API Server

Requires PostgreSQL 14+ (schema migrates automatically on startup) and Go 1.26+ (or prebuilt binaries from [GitHub Releases](https://github.com/haverfalat/noduno/releases)).

```bash
git clone https://github.com/haverfalat/noduno.git
cd noduno

# Build the API server and web console
go build -o bin/api ./cmd/api
cd admin && bun install && bun run build && cd ..

# Create the initial admin user
export DATABASE_URL="postgres://noduno:secret@127.0.0.1:5432/noduno?sslmode=disable"
./bin/api -create-admin admin -password "ChangeMeNow!"

# Start the server (serves /web/ automatically when NODUNO_WEB_DIR is set)
NODUNO_LISTEN="0.0.0.0:8787" \
NODUNO_URL="https://noduno.example.com" \
NODUNO_WEB_DIR="$PWD/admin/build" \
./bin/api
```

For production systemd units and reverse proxy examples (Caddy/Nginx with WebSocket upgrades), see [DEPLOYMENT.md](DEPLOYMENT.md).

### 2. Enroll Devices

Create a group in the Admin Console (for example, `engineering`), then download and run its stamped installer URL on any target machine:

```powershell
# Windows (PowerShell as Administrator)
Invoke-WebRequest "https://noduno.example.com/engineering/windows/amd64" -OutFile noduno-agent.exe
.\noduno-agent.exe
```

```bash
# Linux (desktop or headless server)
curl -fsSL "https://noduno.example.com/engineering/linux/amd64" -o noduno-agent
chmod +x noduno-agent
sudo ./noduno-agent

# macOS (Apple Silicon)
curl -fsSL "https://noduno.example.com/engineering/darwin/arm64" -o noduno-agent
chmod +x noduno-agent
sudo ./noduno-agent -setup-permissions
sudo ./noduno-agent
```

Or run manually from source/CLI:

```bash
./noduno-agent -install -server "https://noduno.example.com" -token "<group-or-invite-token>"
# Force headless server mode:
./noduno-agent -headless -server "https://noduno.example.com"
# Clean uninstall:
./noduno-agent -uninstall
```

### 3. Launch the Admin Console

- **Browser / Mobile PWA:** Open `https://noduno.example.com/web/`.
- **Desktop App:** Download from [GitHub Releases](https://github.com/haverfalat/noduno/releases) or build locally:
  ```bash
  cd admin
  bun install
  bunx tauri build
  ```

---

## Configuration

| Variable | Default | Description |
| :--- | :--- | :--- |
| `DATABASE_URL` | *(required)* | PostgreSQL connection string. |
| `NODUNO_LISTEN` | `:8787` | Listen address for the API server. |
| `NODUNO_URL` | `http://127.0.0.1:8787` | Public base URL embedded into generated group installers. |
| `NODUNO_WEB_DIR` | *(empty)* | Path to built `admin/build` static directory served at `/web/`. |
| `NODUNO_GITHUB_REPO` | `haverfalat/noduno` | GitHub repository for automatic OTA release sync. |
| `NODUNO_AUTO_SYNC` | `true` | Auto-sync new GitHub Releases (`false` for air-gapped deployments). |
| `NODUNO_SYNC_INTERVAL` | `15m` | Polling interval for GitHub Release sync (minimum `1m`). |

---

## Repository Layout

```text
cmd/
  api/            Thin API server entrypoint
  agent/          Thin device agent entrypoint
internal/
  api/            Fiber v3 API server, IAM, WebSocket relay, scheduler, audit, profiles
  agent/          Cross-platform agent (screen, camera, audio, files, terminal, activity, lock, netctl)
admin/            SvelteKit 5 + Tailwind v4 + Tauri v2 admin console (web, PWA, desktop)
android-agent/    Kotlin Android and Android TV agent
pkg/
  buildinfo/      Release version (embeds VERSION)
  core/           Domain catalogs (actions, capabilities, configuration, errors, events, permissions)
  protocol/       Shared HTTP and WebSocket wire types
  transport/      NDP2 framing, X25519 + ChaCha20-Poly1305 AEAD, Zstd, direct LAN
  client/         Shared HTTP/WebSocket client
  media/          Shared PCM16 audio playback/capture, loopback tap, JPEG codecs, recording
  deployment/     OS service installer, OTA supervisor/rollback, uninstaller
tests/            Black-box unit, integration, and architecture boundary tests
```

Run tests and checks:

```bash
go test -count=1 ./tests/...
cd admin && bun run check && bun run build
```

---

## FAQ

**Can Noduno run completely air-gapped?**
Yes. Set `NODUNO_AUTO_SYNC=false` and upload release binaries manually through the **Updates** tab or `PUT /releases/{os}/{arch}?version=<ver>`.

**How do OTA updates avoid bricking remote agents?**
The agent supervisor verifies the SHA-256 checksum, runs `-self-test` on the downloaded binary before switching, and monitors a 60-second health window. If the new worker fails to connect or exits abnormally, the supervisor automatically rolls back to the previous binary.

**Does the Windows agent work on lock screens and UAC prompts?**
Yes. When installed as a Windows Service (`SYSTEM`), it uses an interactive session helper with `Winlogon`/UAC desktop switching and `SendSAS` (`Ctrl+Alt+Del`).

**What happens on headless Linux servers?**
The agent auto-detects missing X11/Wayland displays (or runs with `--headless`), skips screen/screenshot/window collectors, and keeps Terminal, Files, Processes, Services, Disk Activity, Port Forwarding, Metrics, and OTA updates active.

---

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and [AGENTS.md](AGENTS.md) for engineering guidelines and architecture boundary rules.

## License

MIT License. See [LICENSE](LICENSE).
