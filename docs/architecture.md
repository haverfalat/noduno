# Architecture

Noduno separates control-plane state, device execution, and operator UI into three binaries with shared packages under `internal/`.

## Components

```text
Admin Console (Desktop / WebAssembly)
        |
        | HTTPS + WebSocket (NDP2)
        v
API Server (Fiber v3 + PostgreSQL)
        |
        | HTTPS + WebSocket (NDP2)
        v
Device Agent (Windows / macOS / Linux / Android)
```

### API Server (`cmd/api`, `internal/api`)

- Authenticates operators and agents with server-side session tokens.
- Evaluates authorization through a single IAM engine (`internal/api/iam_engine.go`) supporting `global`, `device_group`, and `device` scopes with nested account groups and explicit deny precedence.
- Tracks live device presence over `/presence` and relays on-demand WebSocket sessions (`/sessions/:session` <-> `/agent/sessions/:session`) for `files`, `terminal`, `screen`, `camera`, `audio`, `sysmgmt`, `port_forward`, and `vpn_routes`.
- Persists inventory, metrics history, connection events, scheduled jobs, network rules, and an append-only SHA-256 hash-chained audit log in PostgreSQL.
- Serves `/web/` static WebAssembly assets when `NODUNO_WEB_DIR` is configured.
- Serves self-enrolling group installers at `/<group>/<platform>/<arch>` and admin installers at `/admin/installer/<platform>/<arch>`.

### Device Agent (`cmd/agent`, `internal/deployment`)

- Uses a supervisor/worker model on Windows, macOS, and Linux.
- Supervisor polls `/agent/update/<os>/<arch>`, verifies SHA-256 checksums, runs `-self-test`, monitors a health trial, and rolls back automatically on failure.
- Reports host inventory and supported capabilities (`files`, `terminal`, `screen`, `multi_monitor`, `camera`, `audio`, `sysmgmt`, `clipboard`, `location`) to `/report`.
- Native platform code is isolated in `*_darwin.go`, `*_linux.go`, `*_windows.go`, and `*_other.go`.

### Admin Console (`cmd/admin`)

- Built with Fyne v2 for native desktops and WebAssembly browsers from the same Go source.
- Lazy-loads heavy tabs and uses per-device `Manage` flags evaluated by the server.
- Supports desktop self-update checks against `/admin/update/<os>/<arch>`.

## Transport

Control and media traffic uses NDP2 framing (`internal/transport`) over WebSockets. Binary media frames (screen, camera, file chunks) are relayed with bounded streaming copies without server-side decoding or re-encoding. JSON control frames are inspected for authorization and audit logging.

Browser sessions authenticate using a single-use, 30-second `HttpOnly`, `SameSite=Strict` cookie issued by `POST /web/devices/:id/sessions` with exact `Origin`/`Host` verification.

## Authorization Model

Access is deny-by-default and evaluated hierarchically:

1. Built-in `admin` accounts are allowed.
2. Direct user permission overrides (`allow` / `deny`).
3. Direct role assignments (`user_roles`).
4. Account group roles (`group_roles`), including nested parent groups.
5. Device group memberships (`viewer` / `operator`).
6. Scoped conditional policies (`policies` + `policy_bindings`).

Scopes inherit downward:

- `global` applies to all device groups and devices.
- `device_group` applies to that group and all devices in it.
- `device` applies only to that specific device.

An explicit `deny` at any matching scope always overrides any `allow`.

## Shared Core Boundaries

Packages under `internal/actions`, `internal/capabilities`, `internal/configuration`, `internal/errors`, `internal/events`, `internal/operations`, `internal/permissions`, and `internal/protocol` have no dependencies on `internal/api`, `internal/deployment`, `internal/client`, Fiber, GORM, or Fyne. This boundary is enforced by `internal/architecture_test.go`.
