# Development

## Prerequisites

- Go 1.26+
- PostgreSQL (or use `scripts/dev-db.sh` for a local cluster under `.local/`)
- macOS: Xcode Command Line Tools
- Linux: `libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev` (required for `cmd/admin` tests and builds)
- Android: JDK 17 and Android SDK (`compileSdk 34`)

## Repository Layout

```text
cmd/
  api/            API server entrypoint
  agent/          Cross-platform desktop/server agent
  admin/          Shared Fyne desktop and WebAssembly console
android-agent/    Kotlin Android and Android TV agent
internal/
  actions/        Canonical action catalog and parameter schemas
  api/            HTTP/WebSocket handlers, IAM engine, scheduler, exports, schema.sql
  capabilities/   Capability definitions and compatibility metadata
  client/         Shared HTTP/WebSocket client used by agent and admin
  configuration/  Shared agent config defaults and validation
  deployment/     OS service installer, updater with rollback, uninstaller
  errors/         Structured error codes and HTTP status mapping
  events/         Audit event categories and redaction helpers
  operations/     Operation lifecycle states and outcome structs
  permissions/    Canonical permission catalog and built-in system roles
  protocol/       Shared wire protocol structs
  transport/      NDP2 framing, crypto, compression, backoff
scripts/          Dev, packaging, web WASM, and local release scripts
docs/             Project documentation
.github/          CI and release workflows
```

## Common Commands

```sh
make test      # Run Go unit and architecture tests
make vet       # Run go vet across all packages
make api       # Build bin/api
make admin     # Build bin/admin (stamped with VERSION)
make agent     # Build bin/agent (stamped with VERSION)
make web       # Build bin/web-admin WebAssembly bundle
make android   # Build bin/noduno-agent-android.apk
make release   # Run tests and build all local release artifacts
```

## Database Schema

The database schema lives in `internal/api/schema.sql` and is embedded into the API binary. All migrations must be idempotent (`create table if not exists`, `alter table ... add column if not exists`, `create index if not exists`).

For database-backed integration tests:

```sh
sh scripts/dev-db.sh
TEST_DATABASE_URL="host='$PWD/.local' dbname=noduno_dev" go test -count=1 ./tests/...
```

## Adding a New Action

1. Add an `ActionDef` entry in `pkg/core/actions/actions.go` using canonical permission, capability, and event constants.
2. Register the execution handler in `internal/admin/bulk/bulk_registry.go`.
3. Implement the agent handler in `internal/agent/` (and `android-agent/` if supported on Android).
4. Set `ScheduleEligible: true` only for non-interactive, non-privacy-sensitive actions (enforced by tests).
5. Run `make test`.

## Web Console

The browser console uses the same Go/Fyne UI compiled to WebAssembly via `scripts/build-web-admin.sh`. Platform-specific adapters live in `*_js.go`. Run `make web` and test UI changes in a desktop or mobile browser.
