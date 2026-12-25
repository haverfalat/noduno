# Architecture

Noduno is a single Go module (`noduno`) split into four top-level directories:

- `cmd/` - thin `main` entrypoints for `api`, `agent`, and `admin`.
- `internal/` - private applications (`api`, `agent`, `admin`), each grouped into domain subpackages.
- `pkg/` - shared libraries (`buildinfo`, `core/*`, `protocol`, `transport`, `client`, `media/*`, `deployment`).
- `tests/` - black-box tests, including architecture boundary checks.

## Dependency Flow

```text
cmd/{api,agent,admin}
        │
        ▼
internal/{api,agent,admin}
        │
        ├──▶ pkg/client, pkg/media/*, pkg/deployment
        │
        └──▶ pkg/core/*, pkg/protocol, pkg/transport, pkg/buildinfo
```

`tests/architecture_test.go` enforces that `pkg/core/*`, `pkg/protocol`, `pkg/transport`, and `pkg/buildinfo` stay free of framework and app imports, and that `api`, `agent`, and `admin` never import each other.
