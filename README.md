<div align="center">

<img src="admin/static/icon.png" width="84" alt="Noduno logo">

# Noduno

**Self-hosted cross-platform remote desktop and computer management for Windows, macOS, Linux, and Android.**

[![CI](https://github.com/haverfalat/noduno/actions/workflows/ci.yml/badge.svg)](https://github.com/haverfalat/noduno/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/haverfalat/noduno?label=version)](https://github.com/haverfalat/noduno/releases)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux%20%7C%20Android%20%7C%20Web-2b3137)](#platform-support)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

</div>

---

Noduno is a self-hosted remote desktop and device administration tool. Run one Go server with PostgreSQL, install the lightweight agent on your computers or servers, and control everything from the native desktop app, web browser, or phone.

No third-party cloud relay, no per-device fees, and no complex container stack.

<p align="center">
  <img src="docs/screenshots/01-devices.png" alt="Noduno Devices List and Live Thumbnail Grid" width="100%">
  <br>
  <em>Switch between a detailed device list and a live thumbnail grid, with a side inspector and multi-select bulk actions.</em>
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

Most self-hosted remote desktop tools stop at basic screen sharing, while enterprise management tools require heavy setups and paid tiers. Noduno keeps things fast and self-contained:

- **One Go server + PostgreSQL:** Handles the API, encrypted WebSocket and direct LAN streaming (`X25519` + `ChaCha20-Poly1305` + `Zstd`), user permissions, scheduled tasks, and serves the `/web/` console directly.
- **Desktop app, web browser, and mobile in one UI:** Built with SvelteKit 5, Tailwind v4, and Tauri v2. Use it as a native desktop app (multi-window device views, native Win32 screen casting, auto-saved MP4/MP3 recordings, Start Menu shortcut, built-in self-updater) or open `/web/` on any browser or phone.
- **Desktops, kiosks, and headless servers:** Supports Windows lock screens and UAC prompts (`SYSTEM` service + `Ctrl+Alt+Del`), macOS (`LaunchDaemon` + `LaunchAgent`), Linux X11/Wayland desktops, Android/Android TV, and headless servers (`--headless` or auto-detected).
- **One-link group installers:** Every device group gets direct download links that bake your server URL, enrollment secret, and profile straight into the agent binary.

---

## Features

### Remote Desktop, Surveillance, Terminal, and Files

Open any device in its own window with tabs that only connect when you open them:

- **Remote Desktop & Multi-Monitor:** Low-latency JPEG/PNG streaming with dirty-region updates, single or combined multi-monitor layouts (`side_by_side`, `stacked`, `grid`), HDR/ACM color-accurate Windows capture, clipboard sync, PNG snapshots, and MP4 recording.
- **Surveillance, Camera, and Audio:** View live webcams (MediaFoundation on Windows, AVFoundation on macOS, pure-Go V4L2 on Linux), listen to microphones or system audio playback, talk back to devices, and auto-save MP3/MP4 recordings.
- **Interactive Terminal:** Full remote shell (`SYSTEM` or logged-in user) with saved commands.
- **File Manager & System Tools:** Browse, upload, and download files or whole folders (as a folder or ZIP with progress), manage processes and services, edit Windows Registry or Unix configs, and view hardware and drives with volume labels.

<p align="center">
  <img src="docs/screenshots/02-device-overview.png" alt="Device Overview" width="100%">
  <br>
  <em>Device overview with live CPU, RAM, disk, and network stats, hardware details, active user sessions, and quick actions.</em>
</p>

### Agent Profiles and Activity Logs

Create reusable profiles per group and push updates to older devices with one click:

- **Application Activity:** Logs active applications and window titles with a configurable minimum time threshold.
- **Disk Activity:** Logs file creations, edits, moves, renames, and deletions. Watches user folders by default, with optional toggles for **other drives** and **all files including system files**.
- **Periodic Screenshots:** Captures high-resolution multi-monitor screenshots on a schedule, with an option to skip when the user is idle.
- **Headless Server Support:** Automatically detects servers without a screen (or force with `--headless` / `NODUNO_HEADLESS=1`), skips GUI-only collectors, and marks GUI tabs as `N/A`.

<p align="center">
  <img src="docs/screenshots/03-profiles.png" alt="Agent Profiles" width="100%">
  <br>
  <em>Versioned agent profiles for workstations, headless servers, and lab computers with one-click installer downloads.</em>
</p>

### Device Restrictions, Screen Casting, and Bulk Actions

Apply actions to one computer, a selection, or a whole group:

- **Device Restrictions:** Independently toggle **Disable Internet** (keeps the Noduno connection alive), **Lock Screen Overlay** with a custom message, **Lock Keyboard/Mouse**, and **Turn Off Monitor**.
- **Live Screen Casting:** Share your screen to one or many computers in **Fullscreen (Locked)** or **Windowed (Unlocked)** mode. Keeps running in the background while you use the rest of the app.
- **Bulk Actions & Schedules:** Run commands, push files, send popups, open websites, broadcast audio/media, or reboot/shut down immediately or on recurring cron/interval schedules.

### Access Control and Audit Log

- **Users, Groups, Roles, and Policies:** Assign built-in or custom roles globally, per device group, or per individual device. Group users together, add explicit allow/deny rules (deny always wins), suspend accounts, and test rules with the built-in **Permission Simulator**.
- **Audit Log:** Every login, remote session, restriction change, and denied action is saved in PostgreSQL with a SHA-256 hash chain, structured search (`user:`, `action:`, `-exclude`), and CSV/JSON/XLSX/PDF/ZIP exports.

<p align="center">
  <img src="docs/screenshots/04-iam.png" alt="Access Control" width="100%">
  <br>
  <em>Access Control for managing accounts, user groups, roles, policies, and testing permissions.</em>
</p>

<p align="center">
  <img src="docs/screenshots/05-audit.png" alt="Audit Log" width="100%">
  <br>
  <em>Searchable audit log tracking remote sessions, restrictions, config changes, and denied actions.</em>
</p>

### Port Forwarding, VPN Routes, and Mobile Console

- **Port Forwarding & CIDR Routes:** Forward remote TCP ports locally or route private subnets across Windows, macOS, and Linux without installing a separate VPN client.
- **Mobile Web / PWA:** Open `/web/` on a phone to control computers with a virtual touchpad cursor, tap/drag/right-click/scroll controls, and an on-screen keyboard.

<p align="center">
  <img src="docs/screenshots/06-mobile.png" alt="Mobile Console" width="320">
  <br>
  <em>Mobile-friendly web console served directly at <code>/web/</code>.</em>
</p>

---

## Platform Support

| Feature | Windows (amd64) | macOS (arm64) | Linux (amd64) | Android / Android TV |
| :--- | :--- | :--- | :--- | :--- |
| Service & Auto-Rollback Updates | Windows SCM (`SYSTEM`) | `LaunchDaemon` + `LaunchAgent` | `systemd` (`root`) | Foreground Service + APK |
| Remote Desktop & Multi-Monitor | Full (`Winlogon` / UAC / `SendSAS`, HDR/ACM) | Full (Screen Recording & Accessibility) | X11 full; Wayland via `grim` | MediaProjection + Accessibility |
| Headless Server Mode | Supported | Supported | Supported (auto-detected) | N/A |
| Screen Cast Receiver | Fullscreen & Windowed | Fullscreen & Windowed | Fullscreen & Windowed | Supported |
| Restrictions (Net/Lock/Input/Monitor) | Full | Supported | Supported | OS-limited |
| Terminal & File Manager | Full | Full | Full | Shell / App storage |
| Webcam & Audio (Mic + System) | MediaFoundation + WASAPI | AVFoundation + CoreAudio | Pure-Go V4L2 + Pulse/PipeWire | Not supported |
| Port Forward & CIDR VPN | Supported | Supported | Supported | Not supported |
| Location & Native Popups | Supported | Supported | Supported | Notifications |

**Admin Console:** Native desktop apps for Windows, macOS, and Linux (Tauri v2), plus browser and mobile PWA at `/web/`.

---

## Quick Start

### 1. Run the API Server

Requires PostgreSQL 14+ (tables are created automatically on startup) and Go 1.26+ (or prebuilt binaries from [GitHub Releases](https://github.com/haverfalat/noduno/releases)).

```bash
git clone https://github.com/haverfalat/noduno.git
cd noduno

# Build the API server and web console
go build -o bin/api ./cmd/api
cd admin && bun install && bun run build && cd ..

# Create the first admin account
export DATABASE_URL="postgres://noduno:secret@127.0.0.1:5432/noduno?sslmode=disable"
./bin/api -create-admin admin -password "ChangeMeNow!"

# Start the server (serves /web/ automatically when NODUNO_WEB_DIR is set)
NODUNO_LISTEN="0.0.0.0:8787" \
NODUNO_URL="https://noduno.example.com" \
NODUNO_WEB_DIR="$PWD/admin/build" \
./bin/api
```

For production `systemd` units and reverse proxy configs (Caddy/Nginx with WebSocket upgrades), see [DEPLOYMENT.md](DEPLOYMENT.md).

### 2. Install Agents

Create a group in the Admin Console (for example, `engineering`), then download and run its installer link on each device:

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

Or run directly from the CLI:

```bash
./noduno-agent -install -server "https://noduno.example.com" -token "<group-or-invite-token>"
# Force headless server mode:
./noduno-agent -headless -server "https://noduno.example.com"
# Clean uninstall:
./noduno-agent -uninstall
```

### 3. Open the Admin Console

- **Web / Phone:** Open `https://noduno.example.com/web/`.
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
| `NODUNO_WEB_DIR` | *(empty)* | Path to built `admin/build` static files served at `/web/`. |
| `NODUNO_GITHUB_REPO` | `haverfalat/noduno` | GitHub repository used for automatic release sync. |
| `NODUNO_AUTO_SYNC` | `true` | Auto-sync new GitHub Releases (`false` for offline/air-gapped setups). |
| `NODUNO_SYNC_INTERVAL` | `15m` | How often to check GitHub Releases (minimum `1m`). |

---

## Repository Layout

```text
cmd/
  api/            API server entrypoint
  agent/          Device agent entrypoint
internal/
  api/            Fiber v3 API server, IAM, WebSocket relay, scheduler, audit, profiles
  agent/          Cross-platform agent (screen, camera, audio, files, terminal, activity, lock, netctl)
admin/            SvelteKit 5 + Tailwind v4 + Tauri v2 admin console (web, mobile PWA, desktop)
android-agent/    Kotlin Android and Android TV agent
pkg/
  buildinfo/      Release version (embeds VERSION)
  core/           Shared domain definitions (actions, capabilities, configuration, errors, events, permissions)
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

**Can Noduno run completely offline / air-gapped?**
Yes. Set `NODUNO_AUTO_SYNC=false` and upload release binaries manually in the **Updates** page or via `PUT /releases/{os}/{arch}?version=<ver>`.

**What happens if a bad agent update is published?**
The agent supervisor checks the SHA-256 hash, runs `-self-test` before switching, and watches the new worker for 60 seconds. If it crashes or fails to connect, it rolls back automatically to the previous binary.

**Does the Windows agent work on lock screens and UAC prompts?**
Yes. When installed as a Windows Service (`SYSTEM`), it runs a session helper that switches desktops for `Winlogon` and UAC prompts and supports `Ctrl+Alt+Del` (`SendSAS`).

**What happens on headless Linux servers?**
The agent detects missing X11/Wayland displays automatically (or via `--headless`), skips screen and window collectors, and keeps Terminal, Files, Processes, Services, Disk Activity, Port Forwarding, Metrics, and auto-updates working normally.

---

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and [AGENTS.md](AGENTS.md) for guidelines and architecture rules.

## License

MIT License. See [LICENSE](LICENSE).
