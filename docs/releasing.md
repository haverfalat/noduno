# Releasing

Noduno uses a single `VERSION` file at the repository root and standard SemVer tags (`vX.Y.Z`). All binaries (`api`, `agent`, `admin`, `web-admin`, and `android-agent`) read their version from the same source.

## Release Process (GitHub Actions)

1. Update `VERSION` to the new release version (for example `1.0.1`).
2. Commit the change to `main`.
3. Create and push a matching Git tag:

```sh
echo "1.0.1" > VERSION
git add VERSION
git commit -m "chore: release v1.0.1"
git tag v1.0.1
git push origin main --tags
```

GitHub Actions (`.github/workflows/release.yml`) automatically:

1. Runs `go test -count=1 ./internal/... ./cmd/admin/... ./cmd/agent/...`.
2. Builds Linux (`amd64`, `arm64`) API servers.
3. Builds Linux (`amd64`), Windows (`amd64`), macOS (`arm64`), and Android (`arm64`) agents.
4. Builds Linux (`amd64`), Windows (`amd64`), and macOS (`arm64`) desktop admin consoles.
5. Builds the `/web` WebAssembly bundle (`web-admin.tar.gz`).
6. Generates `noduno-manifest.json` with SHA-256 checksums and file sizes.
7. Publishes all assets as a GitHub Release tagged `vX.Y.Z`.

You can also trigger a manual release from the Actions tab using `workflow_dispatch`. Leaving the version input empty uses the `VERSION` file.

## Local Release Build

To run tests and build all artifacts locally on macOS (without pushing a tag):

```sh
make release
```

Or pass an explicit version:

```sh
sh scripts/release.sh 1.0.1
```

Outputs are written to `bin/`.

## Android Versioning

`android-agent/app/build.gradle.kts` reads `nodunoVersion` from `-PnodunoVersion` (passed by CI and `scripts/release.sh`) or falls back to the root `VERSION` file. `versionCode` is derived automatically from `major * 10000 + minor * 100 + patch`.

## Manual OTA Upload

If your instance is offline from GitHub, upload a release binary directly with an administrator Bearer token:

```sh
curl -fsS -X PUT \
  -H "Authorization: Bearer $TOKEN" \
  --data-binary @bin/agent-windows-amd64.exe \
  "https://noduno.example.com/releases/windows/amd64?version=1.0.1&kind=agent"
```
