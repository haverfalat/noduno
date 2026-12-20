# AGENTS.md — Noduno Engineering Guidelines

This file is the authoritative engineering reference for all coding agents and subagents working in the **Noduno** repository. Read this document before making any changes. Updated December 13, 2026.

---

## 1. Project Overview

**Noduno** is a cross-platform institutional device management and remote administration platform written in Go. It consists of three binaries sharing a typed protocol package:

- **API Server (`cmd/api`, `internal/api`):** Fiber v3 HTTP + WebSocket backend backed by PostgreSQL (GORM). Manages authentication, RBAC (administrators, group operators, viewers), device enrollment, live presence, WebSocket session brokering, OTA agent releases, tamper-evident audit logging, connection/metrics history, and per-account user presets.
- **Device Agent (`cmd/agent`, `internal/deployment`):** Lightweight cross-platform service (macOS `launchd`, Windows SCM, Linux `systemd`) with a supervisor/worker architecture supporting OTA updates with SHA-256 verification, `-self-test` probing, and automatic rollback. Exposes native OS capabilities over authenticated WebSocket sessions (`files`, `terminal`, `screen`, `camera`, `audio`, `sysmgmt`).
- **Admin Console (`cmd/admin`, `internal/client`):** Fyne v2 GUI (`nodunoTheme`) built for native desktops and browsers via Go WebAssembly. Provides a power-user left-sidebar interface, global `Cmd/Ctrl+K` command palette, bulk action execution engine, device overview, remote desktop, webcam preview, audio monitoring/streaming, interactive PTY terminal (with account/elevation switching and saved multiline commands), file manager, task manager, service manager, Windows Registry / Unix config browser, hardware & peripheral management, diagnostics, custom cross-platform alert popups, and audit logs.

---

## 2. Engineering Principles

- **Preserve existing working functionality:** Never rewrite, duplicate, or break tested and deployed code.
- **Prefer incremental changes:** Make the smallest, cleanest change that solves the requirement end-to-end.
- **Avoid unnecessary dependencies:** Prefer the Go standard library and native OS APIs over third-party wrappers.
- **Follow existing conventions:** Match the existing package layout, error handling, JSON schemas, and Fyne UI patterns (`recordList`, `workspace`, `viewScope`, `grid`, `search`).
- **Modular, non-duplicated logic:** Centralize shared behavior (e.g., bulk execution engine, WebSocket session scopes, API helpers) rather than copy-pasting loops across views.
- **No mocks or fake UI actions:** Every button, menu item, and API endpoint must connect to real backend/agent functionality. Report unsupported operations explicitly.
- **Maintain backward compatibility:** Deployed agents may run older versions than the API server. Keep wire protocol additions backwards-compatible (`omitempty`, capability negotiation).

---

## 3. Repository Structure

```text
cmd/
  api/           API server entrypoint (DATABASE_URL, -create-admin, NODUNO_LISTEN, NODUNO_WEB_DIR)
  agent/         Cross-platform agent binary (supervisor, worker, installer, uninstaller, native OS modules)
    Info.plist   Embedded macOS TCC usage descriptions (Camera, Microphone)
  admin/         Shared Fyne desktop and WebAssembly administration console
internal/
  actions/       Single canonical action catalog, parameter schemas, validation, scheduler eligibility, notification templates
  api/           Fiber v3 routes, auth/RBAC, WebSocket session relay, presence, OTA releases, audit, presets, schema.sql
  capabilities/  Canonical capability IDs, OS compatibility metadata, and availability evaluation
  client/        Shared HTTP & WebSocket client used by both cmd/agent and cmd/admin
  configuration/ Shared agent config defaults, bounds, and validation
  deployment/    Cross-platform service installer, supervisor/worker OTA updater with rollback, and uninstaller
  errors/        Canonical structured error codes, categories, retryability, and HTTP status mapping
  events/        Canonical event categories, severity levels, category inference, and metadata redaction
  operations/    Canonical operation lifecycle states, display labels, and per-target outcome structs
  permissions/   Canonical permission catalog, scope/effect constants, session permission mapping, and 8 system roles
  protocol/      Shared wire structs (commands, inventory, report, files, terminal, screen, camera, audio, sysmgmt, audit)
  transport/     NDP2 binary framing, X25519+HKDF-SHA256+ChaCha20-Poly1305 AEAD, TLS 1.3, Zstd compression, backoff, metrics
scripts/
  dev-db.sh      Local PostgreSQL bootstrap (.local/data, database noduno_dev)
  dev.sh         Local dev build + API server startup
  build-web-admin.sh  WebAssembly console and matching Go runtime
  web/           Browser bootstrap assets and remote terminal build hooks
bin/             Local and cross-compiled binaries, including web-admin/
```

---

## 4. Development Workflow

### Prerequisites
- Go 1.26+
- PostgreSQL (managed locally via `scripts/dev-db.sh` into `.local/`)
- macOS Xcode Command Line Tools (for CGO CoreAudio / AVFoundation / CoreGraphics on macOS)

### Common Commands
```bash
# Start local Postgres and run API server on http://127.0.0.1:8787
sh scripts/dev.sh

# Build and serve the browser console at http://127.0.0.1:8787/web/
sh scripts/build-web-admin.sh
NODUNO_WEB_DIR="$PWD/bin/web-admin" sh scripts/dev.sh

# Run all unit, integration, and architecture boundary tests
TEST_DATABASE_URL="host='$PWD/.local' dbname=noduno_dev" go test -count=1 ./internal/... ./cmd/admin/... ./cmd/agent/...

# Build native binaries
go build -o bin/api ./cmd/api
go build -o bin/admin ./cmd/admin
go build -o bin/agent ./cmd/agent

# Build versioned macOS OTA agent release (cfgVersion required by -self-test)
go build -trimpath -ldflags '-X main.cfgVersion=2026.12.16' -o bin/agent-release ./cmd/agent

# Cross-compile Linux and Windows agents (CGO_ENABLED=0)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/agent-linux-amd64 ./cmd/agent
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o bin/agent-windows-amd64.exe ./cmd/agent
```

### Database Schema & Migrations
- Schema lives in `internal/api/schema.sql` and is embedded via `//go:embed schema.sql`.
- All schema changes **must be idempotent** (`create table if not exists`, `alter table ... add column if not exists`, `create index if not exists`) so existing databases upgrade seamlessly without data loss.

### OTA Agent Deployment
- Upload releases to `PUT /releases/{os}/{arch}?version={version}` with an administrator Bearer token.
- Supervisors first poll `/agent/update/{os}/{arch}` after 15s, then every 30s, verify SHA-256 and `-self-test`, run a 60s health trial, and automatically roll back on failure.
- Remember: `api` uses `d.DisallowUnknownFields()` in `read(c, &v)`. When adding new fields to `protocol.Report`, always deploy/restart `bin/api` **before** publishing an agent that sends the new fields.

### Shared Core & Dependency Rules
- Shared core packages (`internal/actions`, `internal/capabilities`, `internal/configuration`, `internal/errors`, `internal/events`, `internal/operations`, `internal/permissions`, `internal/protocol`) **must never** import `internal/api`, `internal/deployment`, `internal/client`, `gorm.io/*`, `github.com/gofiber/*`, or `fyne.io/*`. This is enforced by `internal/architecture_test.go`.
- **Adding a new action:**
  1. Add a single canonical `ActionDef` entry in `internal/actions/actions.go` (specifying `ID`, `Name`, `Description`, `Category`, `Params`, `RequiredPermission` from `internal/permissions`, `RequiredCapability` from `internal/capabilities`, `Risk`, `TimeoutSeconds`, `BulkEligible`, `ScheduleEligible`, and `AuditCategory` from `internal/events`).
  2. Bind its execution handler in `cmd/admin/bulk_registry.go` (`bulkHandlers[id]`) and implement the corresponding agent handler in `cmd/agent/` if it uses a new wire op.
  3. **Making an action scheduleable:** Set `ScheduleEligible: true` in `internal/actions/actions.go`. `GET /actions?scheduleable=true`, `internal/api/scheduler.go` (validation & execution permission re-check), and `cmd/admin/scheduler_export_views.go` (dynamic form generation) pick it up automatically. Never mark interactive or privacy-sensitive capabilities (`screen`, `camera`, `audio`, `clipboard`, `location`) as `ScheduleEligible: true` (enforced by `TestSchedulerEligibilitySafety`).
  4. Run `go test -count=1 ./internal/...` to verify catalog consistency and dependency boundaries.

---

## 5. Frontend Guidelines (`cmd/admin`)

- **Framework & Theme:** Fyne v2 with `nodunoTheme` (`cmd/admin/theme.go`). Supports persistent density modes (`ultra`, `compact` default, `comfortable`) and theme modes (`system`, `dark`, `light`) via `applyAppearance(...)` and `theme.ColorName*` / `theme.SizeName*` tokens.
- **Global Shell & Shortcuts:** Compact top bar with breadcrumbs, `Cmd/Ctrl+K` Command Palette (`cmd/admin/palette.go`), `Cmd/Ctrl+/` search focus, `Cmd/Ctrl+R` refresh, density/theme switchers, and Notification Center (`cmd/admin/notifications.go`).
- **Browser target:** Reuse the shared Fyne views. Keep platform-specific behavior in `*_js.go` and native implementations in platform-specific files. A browser build derives its API origin from the page. Use Fyne's URI readers and writers for browser-selected files and downloads. Browser audio playback uses an AudioContext resumed from the operator's click. The build script copies the pinned terminal module to a temporary directory and replaces the local PTY hooks. Keep the upstream terminal renderer and the remote connection path.
- **Thread Safety:** All UI mutations from goroutines **must** run inside `fyne.Do(...)` or `viewScope.update(...)`.
- **Performance & Lazy Loading:** Heavy tabs in `dashboard.go` and `device_details.go` MUST be lazy-loaded on first selection (never opening WebSockets or firing background HTTP calls for unopened tabs). Search inputs (`newSearch`) debounce at 110ms in production while remaining synchronous in unit tests.
- **Window Context & Packaging:** Always open detail dialogs (such as the Audit Event Inspector) in their originating `fyne.Window` (`parent`), never redirecting focus to the main window. On macOS, `icon_darwin.go` sets `NSApplication.applicationIconImage` at runtime, and `scripts/package-admin.sh` builds `bin/Noduno Admin.app` with `.icns` and `Info.plist`.
- **Shared Components:** Reuse `recordList` (sortable, searchable, multi-selectable table with context menu), `workspace` (multi-tab `DocTabs` session host), `newSearch`, `facts`, and `primary`.
- **Bulk Actions:** Register new bulk operations in the centralized `bulkRegistry` (`cmd/admin/bulk_registry.go`) and run them through `bulkEngine` (`cmd/admin/bulk_engine.go`) rather than writing ad-hoc loops.

---

## 6. Backend Guidelines (`internal/api`)

- **Routing & Auth:** Public/agent endpoints are registered before `app.Use(s.authenticate)`. Admin-only endpoints are registered after the `current(c).Admin` middleware.
- **Authorization (IAM / RBAC + ABAC):** Centralized permission evaluation lives in `internal/api/iam_engine.go` (`evaluatePermission`, `requirePerm`, `permissionCatalog`, 8 seeded system roles) and `internal/api/iam_routes.go` (`/iam/*`). Supports account lifecycle states (`active`, `disabled`, `suspended`, `pending`, `expired` — enforced in `login` and `authenticate`), nested account groups with cycle detection, custom roles, scoped grants (`global`, `device_group`, `device`), conditional Allow/Deny policies (explicit `deny` always overrides `allow`; deny-by-default), last-admin & self-promotion protection, effective permission inspection, and the Permission Simulator (`POST /iam/simulate`). Every device operation must also verify `s.canOperate(c, id)` or group membership. Never trust client-supplied permissions.
- **Validation:** Decode JSON bodies with `read(c, &v)` (which enforces `DisallowUnknownFields` and rejects trailing tokens). Validate IDs, bounds, and target OS/arch parameters.
- **Browser WebSocket admission:** Enable the web routes with `NODUNO_WEB_DIR`. The console uses the existing HTTP login and requests a ticket at `POST /web/devices/:id/sessions`. The API issues a one-use, 30-second Secure, HttpOnly, SameSite=Strict cookie scoped to `/web/sessions/:session`, checks the exact Origin against the request Host, and revalidates the login and device access before upgrade. Keep rejecting a mismatched `Sec-Fetch-Site` when present. Chrome can omit that header on an otherwise valid upgrade.
- **FastHTTP WebSocket Safety:** Always read request metadata (`c.IP()`, `c.Params(...)`, `current(c)`, `bearer(c)`) **before** calling `upgrade.Upgrade(c.RequestCtx(), ...)`. Never access `fiber.Ctx` inside the hijacked WebSocket callback.
- **Audit Logging & Unified Event Infrastructure:** Record all meaningful operations via `s.recordEvent(auditInput{...})` / `s.recordAudit(...)` (`internal/api/audit.go`, append-only SHA-256 hash chain with `category`, `severity`, `request_id`, `trace_id`, `duration_ms`, `metadata`). **Mandatory Rule:** Every new feature that communicates with an agent or performs a meaningful operation MUST integrate with this centralized event and audit infrastructure — never build untracked or isolated communication paths.
- **Redaction Rules:** Never log passwords, session tokens, private keys, raw private clipboard contents (log byte length & `redacted: true` only), or sensitive location coordinates in general audit logs (log `coordinates_redacted: true` and source classification only).

---

## 7. Agent Architecture (`cmd/agent`, `internal/deployment`)

- **Transport:** Persistent presence WebSocket (`/presence`), periodic report/heartbeat (`/report`), and on-demand bidirectional WebSocket sessions (`/sessions/next` -> `/agent/sessions/:session`) for `files`, `terminal`, `screen`, `camera`, `audio`, and `sysmgmt`.
- **Capability Negotiation:** Agents report supported capabilities in `Report.Capabilities` (`files`, `terminal`, `screen`, `multi_monitor`, `camera`, `audio`, `sysmgmt`, `clipboard`, `location`). The admin console gates features using `dashboard.available(device, capability)` and never advertises unsupported capabilities.
- **Remote Desktop & Multi-Monitor (`cmd/agent/screen*.go`, `cmd/admin/screen.go`):** Supports display enumeration (`ID`, `Name`, `X`, `Y`, `Width`, `Height`, `Primary`, `Connected`), single-display and simultaneous multi-monitor composited layouts (`side_by_side`, `stacked`, `grid`), quality presets (`Low bandwidth`, `Balanced`, `High quality`, `Maximum quality`), fullscreen mode (`Esc` to exit), screenshot PNG capture, live bandwidth/FPS telemetry, and macOS Accessibility (`AXIsProcessTrusted`) verification.
- **Persistent Scheduler & Multi-Format Exports:** `internal/api/scheduler.go` persists schedules (`scheduled_jobs`, `scheduled_runs`) in PostgreSQL with atomic claim to prevent duplicate runs and recover across restarts (`GET/POST /schedules`, `/schedules/:id/pause|resume|run-now`). `internal/api/export.go` (`POST /export`) generates CSV, JSON, JSONL, XLSX, TXT, PDF, and ZIP bundles off the UI thread with RBAC enforcement and audit logging.
- **Explicit Clipboard & Native Location (`cmd/agent/sysmgmt.go`, `cmd/agent/location_*.go`, `cmd/admin/capabilities_views.go`):** Clipboard sync is OFF by default (`clip.get`/`clip.set`/`clip.clear`, 256 KiB cap, no raw text in logs). Location (`loc.get`) is strictly on-demand and uses native OS providers (`CoreLocation` on macOS, `GeoCoordinateWatcher` on Windows, `gpsd` on Linux) — never silently substituting IP geolocation for GPS.
- **Agent Configuration:** Do not add redundant per-agent toggles for Remote Desktop, Camera, or Microphone; enforce access centrally via IAM roles/policies in `internal/api/sessions.go` (`evaluatePermission`).
- **Platform Separation:** Keep OS-specific native code isolated in `*_darwin.go`, `*_linux.go`, `*_windows.go`, and `*_other.go` with explicit `//go:build` constraints. Ensure `CGO_ENABLED=0` cross-builds succeed for `linux/amd64` and `windows/amd64`.
- **macOS Permissions & LaunchAgent:** macOS TCC blocks `root` LaunchDaemons from accessing Camera, Microphone, Screen Recording, and Accessibility. Use `requestPlatformPermissions()` (`-setup-permissions` / install pre-setup) and `-user` mode (`LaunchAgent` in the logged-in Aqua session) when interactive media/screen capture is required.
- **Clean Uninstallation:** `-uninstall` (and `-uninstall -user`) decommissions the device via `POST /agent/decommission`, stops/unregisters the service, removes only agent-owned files inside the agent root directory, and outputs a structured `UninstallReport`.

---

- **Playback sources:** Preserve the microphone path and negotiate output capture from reported playback support. Linux resolves sink monitor sources through PulseAudio or PipeWire Pulse. Windows opens WASAPI loopback on a render endpoint. macOS uses a private, unmuted Core Audio tap and system recording permission.
- **Network controls:** Use the dedicated `port_forward` and `vpn_routes` session kinds and their scoped permissions. Both support **multiple persistent per-device rules** stored in PostgreSQL (`port_forward_rules`, `vpn_route_rules` via `internal/api/network_rules.go`). Port forwarding dials `host:port` (defaulting to `127.0.0.1`). VPN routes work cross-platform (`darwin`, `linux`, `windows` — Tailscale is optional on Linux, never required), allowing per-device CIDR subnet rules (e.g. `10.0.0.0/16`) with multi-device activation lists (`activated_by_devices`) and live CIDR TCP tunneling (`probe` / `connect`). Record rule changes and session operations through the central audit path. Keep application payloads out of general audit logs.

## 8. Security Principles

1. Enforce server-side authentication and RBAC on every administrative and agent endpoint.
2. Never log credentials, Bearer tokens, or sensitive raw payloads.
3. Never bypass OS access controls, TCC prompts, or UAC/sudo boundaries.
4. Validate URLs (`http://`/`https://` only) and shell/service arguments against injection.
5. Require explicit user confirmation for destructive operations (process kill, power actions, file delete, device revocation, bulk destructive jobs).
6. Preserve audit history across device decommissioning and uninstallation.

---

## 9. Database Principles

- Preserve existing data; never drop columns or tables in routine upgrades.
- Use idempotent DDL in `internal/api/schema.sql`.
- Add indexes for time-series and per-device queries (`connection_events`, `metrics_history`).
- Use transactions (`s.db.Transaction`) when updating state and consuming pending commands atomically.

---

## 10. UI/UX Principles

- Compact, information-dense power-user layouts (left-sidebar navigation, sortable tables, split panes, keyboard shortcuts including `Cmd/Ctrl+K` command palette).
- Clear status indicators (`Online`/`Offline`, per-target bulk execution states, capability availability).
- Explain why an action is unavailable or unsupported instead of silently ignoring clicks.
- Never report a bulk job or notification as succeeded unless the target actually completed it.

---

## 11. Implementation Rules for Future Agents

1. Inspect relevant existing files before editing.
2. Understand the current protocol, API, and UI patterns.
3. Make minimal, modular, well-tested changes.
4. Preserve existing API contracts and deployed agent compatibility.
5. Keep frontend, backend, and agent behavior synchronized.
6. Verify cross-platform compilation (`darwin`, `linux/amd64`, `windows/amd64`) and run `go test`. For changes shared with the browser, run `sh scripts/build-web-admin.sh` and exercise affected paths in a browser.
7. Never leave placeholder UI buttons or unimplemented handlers.
8. Never claim a feature works unless it is wired end-to-end and verified.
9. Update `AGENTS.md` or `DEPLOYMENT.md` when architecture or workflow changes.
10. Provide a concise summary of changes and verification results.

---

## 12. Definition of Done

A feature is complete when:
- Protocol, backend, agent (all supported OS targets), and affected desktop and browser console paths are integrated end-to-end.
- Server-side permissions and audit logging are enforced.
- Errors, timeouts, and unsupported targets are handled gracefully.
- Existing tests pass and cross-platform builds succeed with zero errors.
- Documentation reflects any new commands, endpoints, or architecture changes.

---

## 13. Instructions for Subagents

All subagents working in this repository **must read this root `AGENTS.md` first**.

Subagents must:
- Follow the conventions, security rules, and build/test checks above.
- Avoid overlapping edits on shared files (`internal/protocol/*.go`, `internal/api/server.go`, `cmd/admin/device_details.go`).
- Communicate any shared interface or protocol changes explicitly.
- Avoid modifying unrelated files.
- Report exact changed files, test results, and any remaining issues or platform limitations.

## 14. Interactive media and transfer performance

### Data path and compatibility

- The viewer uses the shared Fyne console on the desktop or in WebAssembly. The native console requests tickets through `POST /devices/:id/sessions` and joins at `/sessions/:session`. The browser requests tickets through `POST /web/devices/:id/sessions` and joins at `/web/sessions/:session` using the browser WebSocket API. The agent obtains either type of ticket through `GET /sessions/next` and joins at `/agent/sessions/:session`. Polling dispatches tickets. Each desktop, camera, and file operation has its own session pair. Presence and HTTP reporting are independent. The browser uses the NDP2 relay. Eligible native sessions can negotiate a direct LAN or P2P connection.
- Keep IAM checks, session lifetime checks, audit inspection of JSON operations, and TLS at the existing boundary. NDP2 is framing. Optional session ciphers apply only when attached. Use HTTPS/WSS for deployments. No reverse proxy configuration is shipped here. Check WebSocket upgrades, idle timeouts and binary frame limits at the deployed proxy.
- With NDP2 destinations, the API forwards known binary media (agent to console) and file chunks (both directions) using a bounded streaming copy and a single WebSocket writer per direction. It does not decode video or re-encode JPEGs. JSON control and legacy messages take the inspected path. Older NDP2 servers can relay these binary messages with full-message buffering. Relay metrics require the updated API.
- Existing sessions use reliable ordered delivery, which makes dependent desktop patches possible. A direct WebRTC connection would require signaling, connectivity checks, fallback relays and equivalent admission/revocation controls. WebTransport would require a new QUIC endpoint and client stack. Neither is used. There is no hardware video codec negotiation or H.264, HEVC or AV1 decoder in this console. Do not claim GPU codec acceleration based on canvas refreshes.

### Desktop and camera

- `media_v2` on screen config or camera start opts into a 37-byte media header followed by JPEG or PNG in NDP2 `MsgStreamChunk`. The 13-byte legacy screen prefix holds codec, canvas dimensions and sequence. Bit 7 marks the extension, bit 6 marks a patch. The extension adds start time (Unix µs), capture and encode durations (µs), skip count and patch origin. Old screen frames and JSON camera frames remain readable. Without opt-in, the agent sends legacy screen binary or camera JSON.
- Windows GDI uses BitBlt at native size, StretchBlt at reduced size, then top-down GetDIBits and BGRA conversion. The existing Windows helper can return binary image bytes alongside length-prefixed JSON metadata over its authenticated local IPC. Only reuse its prior image if the caller's reference hash matches. The helper selection rules are unchanged. macOS uses CoreGraphics. Linux uses ImageMagick X11 raw RGBA output. Multiple monitors can still be composed before encoding.
- Compare complete scaled RGBA rows and send an aligned bounding rectangle for changes below 75% of canvas area. Static frames are suppressed. With `tiles` and `media_v2` enabled, sparse changes covering distant areas can use a single image of 64×64 tiles, up to 16 per row. Patch X=65535 marks this layout. Y holds the count. Big-endian uint16 (x,y) origins precede the compressed image. Send a full frame after a visual configuration/size change, on dense large changes, or on the next change at least 15 seconds after a full frame. OS capture still reads the display. DXGI Desktop Duplication and Windows Graphics Capture are not implemented. Both would need native resource lifetime, monitor-change and device-loss handling.
- Balanced requests 30 FPS, 75% scale and JPEG quality 75. The FPS selector includes 60. Allow up to 300 ms for initial configuration to avoid a redundant full image. Three outstanding frames or an exhausted byte budget block further negotiated production until a cumulative decode ACK. The budget starts at 96 KiB and adapts between 48 KiB and 1 MiB. A single oversize frame can cross the budget. Once per second, pressure adjusts pacing, software JPEG quality and, under sustained desktop congestion, scale. The Maximum quality preset requests 24 FPS and 100% scale with lossless PNG. PNG preserves the selected scale even under congestion and in composite layouts. Only frame cadence adapts in that mode. Windows capture uses per-monitor DPI awareness where supported, Windows helper composites request PNG sources, and 100% macOS capture uses display-mode pixel dimensions. Actual size enables a scrollable view with a minimum of one Fyne unit per source pixel. No fixed bitrate guarantee. The receiver reconstructs patches in sequence off the UI thread. A broken reference reconnects for a full frame. Only one pending complete image is retained for Fyne.
- Camera preview starts explicitly. macOS uses AVFoundation. Linux V4L2 and Windows DirectShow FFmpeg paths use a continuous bounded MJPEG pipe. Windows AVICap keeps a capture window open and still reads individual BMPs. A helper window expires after three idle seconds or stops explicitly. WinRT single-shot fallback can be slow. Resolution, frame rate and quality depend on the backend. Pre-encoded JPEGs pass through. Software JPEG quality can adapt, while FFmpeg quality is selected at start. The agent retries interrupted capture twice and stops the previous producer before switching.
- Live status reports UI submissions/s, compressed image Mb/s, CPU decode and UI refresh call time, skipped frames, pending state and reconnects. Camera capture time covers the wait for the next callback and may include backend encoding. Windows helper capture includes IPC overhead. Transit and age are estimates requiring synchronized clocks. UI time excludes display scanout. Transport diagnostics expose aggregate binary relay time including I/O and backpressure.

### File transfers

- The console requests `chunk_size` on download, ZIP download, or upload. An echoed size selects the binary path. The native console accepts `NODUNO_FILE_CHUNK_KIB` from 64–1024. The default is 1024 KiB, including in the browser. NDP2 type 9 carries a big-endian uint64 offset and raw bytes. The sender uses up to 16 ordered credits on relay and 32 on a direct connection. While interactive sessions are active in the sender's process, those limits fall to four and 16. Independent file sessions can run concurrently.
- The receiver checks offsets and declared length, ACKs written bytes, verifies the final SHA-256 over the complete file including the resumed prefix, then syncs native file output. Uploads commit by rename after verification. Upload retries reuse the staging identity, and native single-file download retries resume from the written offset. ZIP and browser downloads restart. Browser downloads and folder archives have a 128 MiB memory-staging limit. Closing a stream interrupts the transfer. Paused transfers keep a bounded reader for WebSocket controls. Pre-upgrade peers and the small text editor retain 64 KiB JSON stop-and-wait compatibility without a whole-file checksum.
- The progress dialog displays rate and completion statistics. Retry count and elapsed time cover the automatic attempts. Read, write and effective transfer speeds describe the final attempt, including cache effects. File hashes detect corruption and are not an authentication mechanism.

### Verification

```sh
go test ./cmd/agent -run '^$' -bench 'MediaStages|DesktopPatch|DistantEdits|FileWindow' -benchmem -benchtime=1x
go test -race ./cmd/agent -run 'TestMediaWire|TestWindowedFiles|TestCameraPipeSplit|TestMediaPressure'
sh scripts/dev-db.sh
NODUNO_TEST_CROSSBUILD=1 TEST_DATABASE_URL="host=$PWD/.local dbname=noduno_dev sslmode=disable" go test -count=1 ./internal/... ./cmd/admin/... ./cmd/agent/...
sh scripts/package-admin.sh
sh scripts/build-web-admin.sh
```

The file benchmark delays credit availability by 40 ms on loopback. The image benchmarks use synthetic pixels. Neither measures a live Windows camera or display. Use the matching console and agent for live checks and verify the release manifest and device-reported version separately.

## 15. Hybrid Direct LAN/P2P Transport, Two-Stage IPC & Release Architecture (2026.12.38+)

- **Control vs. Data Plane Separation (`internal/transport/direct.go`, `internal/client/direct.go`, `internal/api/sessions.go`):**
  - Authentication, IAM permission checks, session ticketing, and audit logging always stay on the API server.
  - For high-throughput / low-latency sessions (`screen`, `camera`, `audio`, `files`), when both endpoints advertise `X-Noduno-Direct: 1`, the API sends deterministic `direct_go` signals; the agent opens an ephemeral TCP listener with an ephemeral X25519 keypair + 32-byte random token, and the admin races candidate LAN/P2P addresses, derives directional **X25519 + HKDF-SHA256 + ChaCha20-Poly1305 AEAD** keys (`SealTo` / `OpenTo` zero-copy in-place), switches to raw NDP2-over-TCP with 4 MiB socket buffers, and closes the idle API relay. Behind restrictive NAT or with older peers, sessions seamlessly stay on the API **Relay**.
- **Hardware-Accelerated Media & Zero-Base64 Audio:**
  - Windows screen capture uses **GPU DXGI Desktop Duplication** (`cmd/agent/dxgi_windows.go`, `< 2 ms`, with GDI 1:1 `BitBlt` + cached-RAM downscale fallback) and native **GDI+ SIMD JPEG** (`cmd/agent/jpeg_windows.go`, `cmd/admin/jpeg_windows.go`); macOS uses **ImageIO** (`cmd/agent/jpeg_darwin.go`, `cmd/admin/jpeg_darwin.go`). Admin video decoding uses ping-pong double-buffered RGBA canvases (`cmd/admin/media.go`).
  - Windows camera streaming uses persistent **Media Foundation `IMFSourceReader`** (`cmd/agent/camera_mf_windows.go`) with hardware MJPG passthrough (no per-frame PowerShell / LED flashing).
  - Audio streaming (`cmd/agent/audio_stream.go`, `cmd/admin/audio.go`) uses 25-byte binary NDP2 `AudioFrame` packets (`Binary: true`) + bounded adaptive jitter buffer + `InteractiveStream()` traffic priority.
  - File transfers (`internal/client/file_stream.go`, `cmd/admin/files.go`, `cmd/agent/files.go`) use `1 MiB` chunks, `32`-slot sliding window, 4-buffer read-ahead I/O + SHA-256 verification, 8-byte binary `MsgAck` on direct connections, and a persistent `"files"` control stream for instant directory browsing.
- **True Fullscreen & Shortcut Passthrough (`cmd/admin/screen.go`):**
  - Fullscreen detaches `viewport` cleanly from `screenBody` into a zero-padding (`SetPadded(false)`) window (`fw.Show()` then `fw.SetFullScreen(true)`) with a floating top-right overlay, and restores `viewport` on `SetOnClosed`. `remoteCanvas` implements `desktop.Keyable` (`KeyDown`/`KeyUp`) to forward `Super`/`Win`, `Ctrl`, `Alt`, `Shift`, and function/shortcut keys (`KEYEVENTF_EXTENDEDKEY` on Windows).
- **Windows Two-Stage IPC Execution Context (`cmd/agent/session_manager_windows.go`, `cmd/agent/session_helper_windows.go`, `cmd/agent/terminal_ipc_windows.go`, `cmd/admin/terminal.go`):**
  - Terminal sessions support selecting execution context: **`System`** (Session 0 `NT AUTHORITY\SYSTEM` on Windows, `root` on Unix) vs **`Agent`** (routed via 2-stage IPC `term.open`/`term.input`/`term.resize`/`term.close` to a ConPTY in the logged-in user's desktop session on Windows, or the agent user on Unix).
- **Agent & Admin Client Releases (`internal/api/releases.go`, `cmd/admin/admin_updater.go`, `cmd/admin/updates_view.go`):**
  - `PUT /releases/:os/:arch?version=<ver>&kind=agent|admin` publishes both Agent OTA updates (`windows`, `darwin`, `linux`, `android`) and Admin Client updates.
  - Public Admin endpoints: `GET /admin/update/:os/:arch` (manifest), `GET /admin/release/:os/:arch` (binary), `GET /admin/installer/:os/:arch` (normal Admin installer download).
  - Production server (`10.0.0.9`, Caddy proxy at `https://nd-b.0xf.hu`): deploy `/opt/noduno/api` + `bin/web-admin/` + restart `noduno-api.service` **before** publishing new agent/admin releases. See [DEPLOYMENT.md](DEPLOYMENT.md).

## 16. Device Restrictions, Android/Android TV Agent & Unified Release Workflow (2026.12.45–2026.12.51+)

- **Combinable Device Restrictions (`internal/protocol/sysmgmt.go`, `internal/actions/actions.go`, `cmd/admin/lock_controls.go`):**
  - Canonical `device.restrict` action (`lock.apply` / `lock.status` via `sysmgmt`) supports any combination of:
    1. **Disable Internet (`internet_disabled`)**: `resolveAPIAllowedIPv4s` + `client.PinHostIPs` / `dialWithPinnedFallback` (`internal/client/client.go`) ensure Noduno HTTP polling and WebSockets keep reconnecting even when OS DNS/internet is blocked.
       - **Windows (`cmd/agent/lock_windows.go`)**: Two-layer block — saves `0.0.0.0/0` gateway to `C:\ProgramData\Noduno\routes_backup.json`, pins `/32` host routes for Noduno API IPs, deletes `0.0.0.0/0`, enables all Windows Defender Firewall profiles, allows API IPs, and blocks all remaining IPv4 CIDRs (`computeComplementIPv4CIDRs`) + `2000::/3` IPv6.
       - **macOS (`cmd/agent/lock_darwin.go`)**: `pfctl` ruleset (`/tmp/noduno_lock.pf`) preserving `lo0` and Noduno API IPs.
       - **Linux (`cmd/agent/lock_linux.go`)**: `iptables` `NODUNO_NETLOCK` chain preserving `lo` and Noduno API IPs.
    2. **Lock Screen Overlay (`screen_locked` + `lock_message`)**: Fullscreen topmost native overlay (Win32 GDI in Session 1+ helper, Cocoa `CGShieldingWindowLevel` `-lock-overlay` on macOS, `SYSTEM_ALERT_WINDOW` on Android).
    3. **Input Lock (`input_locked`)**: `WH_KEYBOARD_LL` + `WH_MOUSE_LL` hooks on Windows (allowing injected Admin remote control input), `CGEventTap` on macOS, `xinput` on Linux, `NodunoAccessibilityService.onKeyEvent` on Android. On Windows, also kills `taskmgr.exe` and sets `DisableTaskMgr`, `DisableLockWorkstation`, `DisableChangePassword`, and `HideFastUserSwitching` while locked, with a 500ms `HWND_TOPMOST` watchdog timer.
    4. **Disable Monitor (`monitor_off`)**: Pure pitch-black `#000000` topmost blackout + automatic physical input lock + periodic `SC_MONITORPOWER` off / `pmset displaysleepnow` until Admin clears it.
  - Batch & group targeting via `openBatchLockDialog` (specific devices, device group, or all online devices) in Device Overview, Groups, Bulk Toolbar, and Dashboard right-click menu.
- **Android & Android TV Agent (`android-agent/`):**
  - Gradle/Kotlin app supporting both Phone/Tablet (`LAUNCHER`) and Android TV (`LEANBACK_LAUNCHER`), compiled with `ANDROID_HOME=/opt/homebrew/share/android-commandlinetools gradle -p android-agent assembleDebug` -> `bin/noduno-agent-android.apk` (published via `PUT /releases/android/arm64?version=...&kind=agent`).
  - Communicates over JSON WebSocket frames (`POST /enroll`, `POST /report` every 4s, `/presence` with 10s 0-byte `BinaryMessage` heartbeats, `/sessions/next` polling `ID`/`Kind`).
  - Implements `files` (`list`, `mkdir`, `delete`, `rename`, chunked `download` with offset, chunked `download-zip`, chunked `upload`), `terminal` (`/system/bin/sh` with echo and `\r`/`\n` translation), `screen` (`MediaProjection` JPEG + `NodunoAccessibilityService` tap/scroll/D-pad/text), `camera` (`Camera2`), `audio` (`AudioManager` output/input reporting + `AudioSetting` volume control + `AudioRecord` PCM), `location`, `clipboard`, `notify.popup`, and `lock.apply`/`lock.status`.
  - Background persistence: `START_STICKY` foreground service with silent `IMPORTANCE_MIN` notification, `PARTIAL_WAKE_LOCK` + `WifiLock`, 60s `AlarmManager` watchdog, and `LOCKED_BOOT_COMPLETED` / `BOOT_COMPLETED`. For silent ADB updates without interrupting TV playback: `adb -s <ip>:5555 install -r bin/noduno-agent-android.apk`.
- **Auto-Updating `/web` PWA, Mobile Admin & One-Command Release (`scripts/`):**
  - `scripts/build-web-admin.sh` bundles `manifest.json` (iOS/Android Home Screen PWA) and `version.json` (`wasm_sha256`); `scripts/web/boot.js` cache-busts `noduno.wasm?v=<sha256>` and polls `/web/version.json` every 60s for live update prompts.
  - `scripts/build-mobile-admin.sh` packages `cmd/admin` via `fyne package -os android|ios` (`FyneApp.toml`, iOS requires full `Xcode.app`).
  - `scripts/release.sh <version>` runs all Go tests and builds `api-linux-amd64`, all OS agents (including `noduno-agent-android.apk`), desktop admins, and `bin/web-admin/`.
- **Admin UI Responsiveness & Window Discipline (`cmd/admin/`):**
  - `maximize_darwin.go` sets `setMaxSize` + `NSWindowDidResizeNotification` clamp to `visibleFrame` so macOS windows never resize off-screen.
  - `record_list.go` selects immediately on primary `MouseDown` (0ms latency, bypassing `DoubleTapped` wait), avoids redundant label/background refreshes, and preserves selection across `applyRows`. `bulk_ui.go` pre-builds toolbar buttons once.
  - `windowForObject(...)` (`lock_controls.go`) anchors modal dialogs (`screen.go`, `bulk_ui.go`) to their originating window, and `transfers.go` always prefills `save.SetFileName` on both desktop and browser.
