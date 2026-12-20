# Noduno

Noduno is a self-hosted, cross-platform device management and remote administration platform written in Go. It consists of three components sharing a typed wire protocol:

- **API Server (`cmd/api`)** — Fiber v3 HTTP and WebSocket backend backed by PostgreSQL. Handles authentication, scoped IAM (RBAC + policies), live presence, session relaying, OTA releases, scheduled jobs, exports, and tamper-evident audit logging.
- **Device Agent (`cmd/agent`, `android-agent`)** — Background service for Windows, macOS, Linux, and Android / Android TV. Supports automatic SHA-256 verified updates with rollback on desktop platforms.
- **Admin Console (`cmd/admin`)** — Shared Fyne v2 interface built for native desktops and browsers via WebAssembly.

## Features

| Area | Capabilities |
| --- | --- |
| Remote Control | Desktop streaming and input control, multi-monitor layouts, camera preview, microphone and playback audio streaming |
| Terminal & Files | Interactive PTY terminal, chunked file manager with SHA-256 verification, ZIP archive downloads |
| System Management | Process manager, service control, Windows Registry / Unix config browser, installed applications, network diagnostics |
| Restrictions & Casting | Network disable (preserving agent connection), lock screen overlay, input lock, monitor blackout, live screen casting |
| Fleet Operations | Persistent scheduled jobs, bulk actions, live thumbnail grid, multi-format exports (CSV, JSON, JSONL, XLSX, TXT, PDF, ZIP) |
| Networking | Per-device persistent TCP port forwarding rules and cross-platform CIDR VPN routes |
| Security & IAM | Built-in and custom roles, nested account groups, scoped grants (`global`, `device_group`, `device`), allow/deny policies, permission simulator, SHA-256 chained audit log |
| Alerts | Native desktop popups and high-priority Android notifications with optional action links |
| Deployment | Group self-enrolling installer URLs (`/<group>/<platform>/<arch>`), GitHub Release-driven OTA updates |

## Quick Start

### Prerequisites

- Go 1.26 or later
- PostgreSQL
- Xcode Command Line Tools (macOS) or X11/OpenGL development headers (Linux desktop console builds)

### Local Development

```sh
# Start PostgreSQL and the API server on http://127.0.0.1:8787
sh scripts/dev.sh

# Build the browser console and serve it at http://127.0.0.1:8787/web/
make web
NODUNO_WEB_DIR="$PWD/bin/web-admin" sh scripts/dev.sh

# Build the native desktop console and agent
make admin
make agent
```

On first run, `scripts/dev.sh` prompts for an initial `admin` password (12 to 72 bytes).

1. Sign in to the Admin Console at `http://127.0.0.1:8787/web/` or run `./bin/admin`.
2. Create a device group and open **Enroll device** to copy the one-time enrollment code or group installer URL.
3. Run `./bin/agent -server http://127.0.0.1:8787` in another terminal and enter the code.
4. Double-click the device row to open details, remote desktop, terminal, or file management.

## Self-Hosting

The API server runs as a single static binary backed by PostgreSQL. Schema migrations are embedded and idempotent, applying automatically on startup.

```sh
export DATABASE_URL="postgres://noduno:password@127.0.0.1:5432/noduno?sslmode=disable"
export NODUNO_LISTEN=":8787"
export NODUNO_URL="https://noduno.example.com"
export NODUNO_WEB_DIR="/opt/noduno/web-admin"

./api -create-admin admin
./api
```

By default, the API checks the official GitHub repository (`haverfalat/noduno`) for new releases and serves updated binaries to connected agents and consoles. See [docs/self-hosting.md](docs/self-hosting.md) for systemd units, reverse proxy notes, and environment variables.

## Platform Support

| Platform | Agent | Admin Console | Notes |
| --- | --- | --- | --- |
| Windows (`amd64`) | Supported | Supported | Service install via SCM, full remote control and restrictions |
| macOS (`arm64`) | Supported | Supported | LaunchDaemon or LaunchAgent (`-user`) for TCC permissions |
| Linux (`amd64`) | Supported | Supported | systemd service, X11/Wayland support where available |
| Android / Android TV (`arm64`) | Supported | Web console | Requires Accessibility for input control and MediaProjection for screen capture; see [docs/android.md](docs/android.md) |
| Browser (WebAssembly) | N/A | Supported | Same Fyne UI served from `/web/` |

## Releasing

Noduno uses a single `VERSION` file and SemVer Git tags (`vX.Y.Z`). Pushing a tag triggers GitHub Actions to run tests, build all platform binaries (Linux, Windows, macOS, WebAssembly, Android APK), generate `noduno-manifest.json`, and publish a GitHub Release.

```sh
# 1. Update VERSION (e.g. 1.0.1)
echo "1.0.1" > VERSION

# 2. Commit and push a matching tag
git add VERSION
git commit -m "chore: release v1.0.1"
git tag v1.0.1
git push origin main --tags
```

See [docs/releasing.md](docs/releasing.md) for local release builds and release manifest details.

## Documentation

- [Architecture](docs/architecture.md) — system components, transport, IAM, and audit design
- [Self-Hosting](docs/self-hosting.md) — deployment, environment variables, installer URLs, and GitHub OTA sync
- [Development](docs/development.md) — repository layout, Makefile targets, testing, and contributing guidelines
- [Contributing](CONTRIBUTING.md) — branch workflow, checks, and pull request guidelines
- [Releasing](docs/releasing.md) — versioning, CI/CD, and release artifact format
- [Android Agent](docs/android.md) — setup, permissions, supported operations, and OS limitations

Additional repository reference notes are kept in [DEPLOYMENT.md](DEPLOYMENT.md) and [AGENTS.md](AGENTS.md).

## License

Licensed under the [MIT License](LICENSE).
