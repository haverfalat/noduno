# Contributing

Thank you for contributing to Noduno.

## Local Setup

Prerequisites:

- Go 1.26 or newer
- PostgreSQL 14 or newer
- Bun (for the SvelteKit admin console in `admin/`)
- Rust + platform Tauri prerequisites (only needed for building the native desktop app)

```sh
git clone https://github.com/haverfalat/noduno.git
cd noduno

# Run the API server
export DATABASE_URL="postgres://postgres:postgres@127.0.0.1:5432/noduno?sslmode=disable"
export NODUNO_WEB_DIR="$PWD/admin/build"
go run ./cmd/api

# Run or build the admin console
cd admin
bun install
bun run dev     # local dev server
bun run build   # static build for /web/
```

## Making Changes

1. Create a branch from `main`:
   ```sh
   git checkout -b fix/short-description
   ```
2. Follow the repository structure and conventions in [AGENTS.md](AGENTS.md):
   - Shared packages under `pkg/core/*`, `pkg/protocol`, `pkg/transport`, and `pkg/buildinfo` must not import `internal/*`, `pkg/client`, `pkg/deployment`, `gorm`, or `fiber` (enforced by `tests/architecture_test.go`).
   - `internal/agent` must not import `internal/api` or `gorm`.
   - Isolate OS-specific code using `*_darwin.go`, `*_linux.go`, `*_windows.go`, and `*_other.go` build tags.
   - Keep wire protocol changes backward-compatible (`omitempty`, capability negotiation).
   - Record meaningful backend and agent operations via `s.RecordEvent(...)`.
3. Verify before opening a pull request:
   ```sh
   go test -count=1 ./tests/...
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/api ./cmd/agent
   CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/api ./cmd/agent
   ```
   If you modify `admin/`:
   ```sh
   cd admin && bun run check && bun run build
   ```
   If you modify `admin/src-tauri/`:
   ```sh
   cd admin/src-tauri && cargo check
   ```

## Pull Requests

- Target the `main` branch.
- Describe what changed, why, and how you tested it.
- Do not commit binaries, `.local/`, `.env*`, or credentials.
- Format Go code with `gofmt -s`.

## Releases

Do not bump `VERSION` or push tags in regular pull requests. Maintainers publish releases by updating `VERSION` (along with `admin/package.json`, `admin/src-tauri/tauri.conf.json`, and `admin/src-tauri/Cargo.toml`) and pushing a `vX.Y.Z` tag. GitHub Actions (`.github/workflows/release.yml`) builds and publishes the release artifacts automatically.

For production server setup and updates, see [DEPLOYMENT.md](DEPLOYMENT.md).
