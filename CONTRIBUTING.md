# Contributing

Thank you for contributing to Noduno.

## Local Setup

See [docs/development.md](docs/development.md) for full prerequisites and platform build dependencies.

```sh
git clone https://github.com/haverfalat/noduno.git
cd noduno

# Start PostgreSQL and the API server
sh scripts/dev.sh

# Build the desktop console and agent
make admin
make agent

# Build the browser WebAssembly console
make web
```

## Making Changes

1. Create a branch from `main`:
   ```sh
   git checkout -b fix/short-description
   ```
2. Keep changes focused and follow existing package boundaries:
   - Shared packages under `internal/actions`, `internal/capabilities`, `internal/configuration`, `internal/errors`, `internal/events`, `internal/operations`, `internal/permissions`, and `internal/protocol` must not import `internal/api`, `internal/deployment`, `internal/client`, Fiber, GORM, or Fyne (enforced by `internal/architecture_test.go`).
   - Isolate OS-specific code using `*_darwin.go`, `*_linux.go`, `*_windows.go`, and `*_other.go` build tags.
   - Keep wire protocol changes backward-compatible (`omitempty`, capability negotiation).
   - Record meaningful backend/agent operations through the centralized audit system (`internal/api/audit.go`).
3. Verify before opening a pull request:
   ```sh
   make vet
   make test
   ```
   If you modify `cmd/agent`, also verify cross-compilation:
   ```sh
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/agent
   CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/agent
   ```
   If you modify `cmd/admin` or `scripts/web/`, rebuild with `make web` and verify in a browser.
   If you modify `android-agent/`, verify the APK builds with `make android`.

## Pull Requests

- Target the `main` branch.
- Describe what changed, why, and how you tested it.
- Do not commit binaries, `.local/`, `.env*`, or credentials.
- CI (`.github/workflows/ci.yml`) runs `go vet ./...` and `go test -count=1 ./internal/... ./cmd/admin/... ./cmd/agent/...` on every pull request.

## Releases

Do not bump `VERSION` or push tags in regular pull requests. Maintainers publish releases by updating `VERSION` and pushing a `vX.Y.Z` tag. See [docs/releasing.md](docs/releasing.md).
