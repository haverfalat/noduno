<div align="center">

<img src="admin/static/icon.png" width="84" alt="Noduno logo">

# Noduno

**Self-hosted remote desktop and computer management for Windows, macOS, Linux, and Android.**

[![CI](https://github.com/haverfalat/noduno/actions/workflows/ci.yml/badge.svg)](https://github.com/haverfalat/noduno/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/haverfalat/noduno?label=version)](https://github.com/haverfalat/noduno/releases)
[![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux%20%7C%20Android%20%7C%20Web-2b3137)](#platform-support)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

</div>

---

Noduno lets you view, control, monitor, and lock down computers and servers from one self-hosted console. It is built for offices, schools, labs, kiosks, and homelabs that want full remote control without paying per device or sending traffic through a third-party cloud.

Run one server binary with PostgreSQL, install the lightweight agent on your machines, and connect from the desktop app, any browser, or your phone.

<p align="center">
  <img src="docs/screenshots/01-devices-split.png" alt="Noduno Devices List and Live Thumbnail Grid" width="100%">
  <br>
  <em>Manage all your computers in a detailed list or a live thumbnail grid, with quick actions and bulk controls.</em>
</p>

---

## Contents

- [Why Noduno](#why-noduno)
- [What You Can Do](#what-you-can-do)
- [Platform Support](#platform-support)
- [Quick Start](#quick-start)
- [Configuration](#configuration)
- [FAQ](#faq)
- [Contributing & License](#contributing--license)

---

## Why Noduno

- **Fully self-hosted:** Your server handles everything. No third-party relay servers, no accounts with outside vendors, and no per-seat limits.
- **Fast and lightweight:** One Go server binary + PostgreSQL on the backend, and a small background agent on each computer. Direct local network connections are used automatically when available, with end-to-end encryption.
- **Desktop app, web, and mobile:** Use the native desktop app (Windows, macOS, Linux) with multi-window device views and automatic updates, or open `/web/` in any browser or phone.
- **Works on desktops and headless servers:** Manage Windows PCs (including lock screens and admin prompts), Macs, Linux desktops, Android devices, and headless Linux servers in the same console.
- **Simple group installers:** Every group gets a direct download link with your server address and settings already built in. Download and run it on a new machine and it shows up automatically.

---

## What You Can Do

### Remote Desktop, Terminal, Files, Camera, and Audio

Double-click any computer to open it in its own window:

- **Remote Desktop:** Fast screen viewing and control across single or multiple monitors, clipboard sync, screenshots, and automatic MP4 video recording.
- **Camera & Audio:** View connected webcams, listen to microphones or system audio, talk to a device, and save MP3/MP4 recordings automatically.
- **Remote Terminal:** Open a live command prompt or shell (as system/admin or as the logged-in user) and save frequently used commands.
- **File Manager & System Tools:** Browse, upload, and download files or entire folders (as a folder or ZIP), view and end running processes, start/stop services, browse the Windows Registry or Linux/macOS config files, and inspect drives and hardware.

<p align="center">
  <img src="docs/screenshots/02-device-overview.png" alt="Device Overview" width="100%">
  <br>
  <em>Live CPU, memory, disk, and network usage alongside hardware info, active users, and one-click tools.</em>
</p>

### Profiles and Activity Monitoring

Create reusable settings profiles per group and update devices with one click:

- **Application Activity:** See which apps and windows were used and for how long.
- **Disk Activity:** Track created, edited, moved, renamed, and deleted files. Watches user folders by default, with optional toggles for other drives and all system files.
- **Periodic Screenshots:** Save scheduled multi-monitor screenshots, with an option to skip when the user is idle.
- **Headless Servers:** Automatically detected when a server has no display (or enabled with `--headless`). GUI-only tools are skipped cleanly while terminal, files, services, disk logs, metrics, and updates stay active.

<p align="center">
  <img src="docs/screenshots/03-profiles.png" alt="Agent Profiles" width="100%">
  <br>
  <em>Reusable profiles for workstations, headless servers, and lab machines with built-in installer links.</em>
</p>

### Restrictions, Screen Casting, and Bulk Actions

Run actions on one computer, a selection, or an entire group at once:

- **Lockdown Controls:** Turn off internet access (while keeping remote control working), show a fullscreen lock screen with a custom message, freeze the local keyboard and mouse, or turn off the monitor.
- **Live Screen Casting:** Present your screen to one or many computers in fullscreen (locked) or windowed mode while continuing to work in the console.
- **Bulk Actions & Schedules:** Push files, run commands, send popups, open websites, play audio/video, or restart/shut down computers right away or on a recurring schedule.

### Users, Permissions, and Audit Log

- **Access Control:** Create user accounts and groups, assign roles globally, per device group, or per computer, add explicit allow/deny rules, and test what any user can do before saving.
- **Audit Log:** Every login, remote session, restriction change, and blocked action is logged and searchable, with one-click exports to CSV, JSON, Excel, PDF, or ZIP.

<p align="center">
  <img src="docs/screenshots/04-iam.png" alt="Access Control" width="100%">
  <br>
  <em>Manage accounts, groups, roles, and policies, and test effective permissions.</em>
</p>

<p align="center">
  <img src="docs/screenshots/05-audit.png" alt="Audit Log" width="100%">
  <br>
  <em>Searchable audit log of all operator sessions, settings changes, restrictions, and denied actions.</em>
</p>

### Port Forwarding, Private Network Access, and Mobile

- **Port Forwarding & Subnet Access:** Reach internal web apps, databases, or local ports on remote machines without setting up a separate VPN.
- **Control from Your Phone:** Open `/web/` on mobile for a touch-friendly layout with a virtual touchpad cursor, click/drag/scroll controls, and an on-screen keyboard.

<p align="center">
  <img src="docs/screenshots/06-mobile.png" alt="Mobile Console" width="320">
  <br>
  <em>Mobile-ready web console served straight from your server at <code>/web/</code>.</em>
</p>

---

## Platform Support

| Feature | Windows | macOS | Linux | Android / Android TV |
| :--- | :--- | :--- | :--- | :--- |
| Background Service & Auto-Updates | Yes | Yes | Yes | Yes |
| Remote Desktop & Multi-Monitor | Yes (incl. lock screen & UAC) | Yes | Yes (X11 & Wayland) | Yes |
| Headless Server Mode | Yes | Yes | Yes (auto-detected) | N/A |
| Screen Cast Receiver | Yes | Yes | Yes | Yes |
| Restrictions (Net, Lock, Input, Monitor) | Yes | Yes | Yes | Limited |
| Terminal & File Manager | Yes | Yes | Yes | Limited |
| Webcam & Audio (Mic + System) | Yes | Yes | Yes | No |
| Port Forwarding & Subnet Access | Yes | Yes | Yes | No |
| Popups & Location | Yes | Yes | Yes | Notifications |

**Admin Console:** Native desktop apps for Windows, macOS, and Linux, plus the web and mobile console at `/web/`.

---

## Quick Start

### 1. Start the Server

You need PostgreSQL 14+ (tables are created automatically on first run) and either the prebuilt binaries from [GitHub Releases](https://github.com/haverfalat/noduno/releases) or Go 1.26+ and Bun to build from source.

```bash
git clone https://github.com/haverfalat/noduno.git
cd noduno

# Build the server and web console
go build -o bin/api ./cmd/api
cd admin && bun install && bun run build && cd ..

# Create your first admin account
export DATABASE_URL="postgres://noduno:secret@127.0.0.1:5432/noduno?sslmode=disable"
./bin/api -create-admin admin -password "ChangeMeNow!"

# Run the server
NODUNO_LISTEN="0.0.0.0:8787" \
NODUNO_URL="https://noduno.example.com" \
NODUNO_WEB_DIR="$PWD/admin/build" \
./bin/api
```

For production Linux server setup (systemd service + Caddy or Nginx reverse proxy), see [DEPLOYMENT.md](DEPLOYMENT.md).

### 2. Add Devices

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

Useful CLI flags:

```bash
./noduno-agent -headless -server "https://noduno.example.com"   # Force headless server mode
./noduno-agent -uninstall                                       # Cleanly remove the agent
```

### 3. Open the Admin Console

- **Browser / Phone:** Go to `https://noduno.example.com/web/`.
- **Desktop App:** Download the installer or executable from [GitHub Releases](https://github.com/haverfalat/noduno/releases), or build it locally with `cd admin && bun install && bunx tauri build`.

---

## Configuration

| Variable | Default | Description |
| :--- | :--- | :--- |
| `DATABASE_URL` | *(required)* | PostgreSQL connection string. |
| `NODUNO_LISTEN` | `:8787` | Address and port the server listens on. |
| `NODUNO_URL` | `http://127.0.0.1:8787` | Public URL baked into group installer downloads. |
| `NODUNO_WEB_DIR` | *(empty)* | Folder containing the built web console (`admin/build`) served at `/web/`. |
| `NODUNO_GITHUB_REPO` | `haverfalat/noduno` | Repository used for automatic release syncing. |
| `NODUNO_AUTO_SYNC` | `true` | Set to `false` to run completely offline / air-gapped. |
| `NODUNO_SYNC_INTERVAL` | `15m` | How often to check for new releases (minimum `1m`). |

---

## FAQ

**Can I run Noduno completely offline without GitHub?**
Yes. Set `NODUNO_AUTO_SYNC=false` and upload agent or admin builds manually on the **Updates** page.

**What happens if a bad agent update gets pushed?**
Each agent verifies checksums, runs a self-test before switching, and checks health for 60 seconds after updating. If anything fails, it rolls back automatically to the previous working version.

**Does it work on Windows lock screens and admin (UAC) prompts?**
Yes. When installed as a Windows service, you can view and interact with the lock screen, UAC prompts, and send `Ctrl+Alt+Del`.

**Does it work on headless Linux servers?**
Yes. Servers without a display are detected automatically, skipping screen/window features while keeping terminal, files, services, processes, disk activity, port forwarding, and updates working.

---

## Contributing & License

Built with Go, PostgreSQL, SvelteKit, Tailwind CSS, and Tauri. For development setup and code guidelines, see [CONTRIBUTING.md](CONTRIBUTING.md) and [AGENTS.md](AGENTS.md).

Licensed under the [MIT License](LICENSE).
