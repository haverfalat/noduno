# Noduno Engineering Guidelines

## Layout

- `cmd/{api,agent,admin}` - Thin `main` entrypoints only.
- `internal/api` - Fiber v3 + PostgreSQL API server (audit, auth, devices, export, iam, network, realtime, releases, scheduler, sessions).
- `internal/agent` - Cross-platform device agent (audio, camera, collector, diag, files, flow, hardware, helper, ipc, location, lock, mediaplayer, netctl, openurl, permissions, popup, screen, spool, sysmgmt, terminal).
- `internal/admin` - Fyne v2 desktop & WebAssembly console (bulk, files, iam, media, network, platform, remote, state, sysmgmt, ui).
- `pkg/buildinfo` - Release version (embeds root `VERSION`, overridable via `-ldflags -X noduno/pkg/buildinfo.Version=...`).
- `pkg/core/*` - Shared domain definitions (`actions`, `capabilities`, `configuration`, `errors`, `events`, `operations`, `permissions`) with no web/DB/GUI dependencies.
- `pkg/protocol` - Shared HTTP and WebSocket wire types.
- `pkg/transport` - NDP2 binary framing, X25519 + ChaCha20-Poly1305 AEAD, Zstd, direct LAN.
- `pkg/client` - Shared HTTP/WebSocket client for agent and admin.
- `pkg/media/{audio,codec,recording}` - Shared PCM16 playback (`oto/v3`), capture, loopback tap, JPEG codecs, WAV (`go-audio/wav`), and MJPEG-AVI (`icza/mjpeg`).
- `pkg/deployment` - Service installer, OTA supervisor/updater, uninstaller.
- `tests/` - Black-box test suite (including dependency boundary checks).

## Rules

1. **Single source of truth:** Define versions only in `VERSION`, domain catalogs in `pkg/core/`, and shared media code in `pkg/media/`.
2. **Use proven libraries:** Prefer existing dependencies (`excelize/v2`, `fpdf`, `go-audio/wav`, `icza/mjpeg`, `oto/v3`, `bbolt`, `robfig/cron/v3`, `zenity`, `open-golang`) over manual reimplementations or shell-outs.
3. **Boundaries (enforced by `tests/architecture_test.go`):**
   - `pkg/core/*`, `pkg/protocol`, `pkg/transport`, and `pkg/buildinfo` must not import `internal/*`, `pkg/client`, `pkg/deployment`, `gorm`, `fiber`, or `fyne`.
   - `internal/agent` must not import `internal/api`, `internal/admin`, `gorm`, or `fyne`.
   - `internal/admin` must not import `internal/api`, `internal/agent`, or `gorm`.
4. **Security & audit:** Enforce IAM checks server-side on every endpoint, audit meaningful operations via `s.RecordEvent(...)`, never log secrets/tokens/private payloads, and never read `fiber.Ctx` inside a hijacked FastHTTP WebSocket callback.
5. **Fyne thread safety:** Run all UI mutations from background goroutines inside `fyne.Do(...)` or `viewScope.Update(...)`.
6. **Keep code small & idiomatic:** Split large files (350+ lines) into focused units, keep all tests under `tests/`, keep comments minimal (build tags, embeds, CGO preambles, non-obvious invariants), avoid em/en dashes, and format with `gofmt -s`.
7. **Low-profile agent & installers:** Avoid frequent disk writes and leftover temp files (prune old OTA binaries). Stamp server/enrollment config via `deployment.WriteEmbeddedConfig` on installer downloads while keeping `/admin/release/` raw for SHA-256 self-update checks.

## Commands

```sh
go test -count=1 ./tests/...
make build
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/api ./cmd/agent
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/api ./cmd/agent
sh scripts/build-web-admin.sh
```
