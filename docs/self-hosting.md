# Self-Hosting

## Requirements

- Linux server (amd64 or arm64)
- PostgreSQL 14 or later
- Reverse proxy terminating HTTPS/WSS (Caddy, Nginx, or Traefik)

## Environment Variables

| Variable | Default | Description |
| --- | --- | --- |
| `DATABASE_URL` | Required | PostgreSQL connection string |
| `NODUNO_LISTEN` | `:8787` | Listen address for the API server |
| `NODUNO_URL` | `http://127.0.0.1:8787` | Public base URL baked into generated group installers |
| `NODUNO_WEB_DIR` | Empty | Directory containing the built `web-admin` bundle served at `/web/` |
| `NODUNO_SOURCE` | `.` | Go source directory used when dynamically building group installers |
| `NODUNO_VERSION` | `dev` | Version string embedded into generated agents |
| `NODUNO_GITHUB_REPO` | `haverfalat/noduno` | GitHub repository checked for automatic OTA updates |
| `NODUNO_AUTO_SYNC` | `true` | Set to `false` to disable automatic GitHub Release syncing |
| `NODUNO_SYNC_INTERVAL` | `15m` | How often to check GitHub Releases (minimum `1m`) |

## Initial Setup

1. Create a PostgreSQL database and user.
2. Download `api-linux-amd64` (or `api-linux-arm64`) and `web-admin.tar.gz` from the latest GitHub Release.
3. Extract `web-admin.tar.gz` to `/opt/noduno/web-admin`.
4. Run the initial administrator creation command:

```sh
export DATABASE_URL="postgres://noduno:password@127.0.0.1:5432/noduno?sslmode=disable"
/opt/noduno/api -create-admin admin
```

5. Start the API server under systemd.

## Example systemd Unit

```ini
[Unit]
Description=Noduno API Server
After=network.target postgresql.service

[Service]
Type=simple
User=noduno
WorkingDirectory=/opt/noduno
Environment=DATABASE_URL=postgres://noduno:password@127.0.0.1:5432/noduno?sslmode=disable
Environment=NODUNO_LISTEN=127.0.0.1:8787
Environment=NODUNO_URL=https://noduno.example.com
Environment=NODUNO_WEB_DIR=/opt/noduno/web-admin
ExecStart=/opt/noduno/api
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
```

## Reverse Proxy

Configure your reverse proxy to forward HTTP and WebSocket upgrades (`Upgrade` and `Connection` headers) to `127.0.0.1:8787`. Allow request bodies up to at least `128 MiB` for release uploads and file transfers, and ensure idle timeouts support long-lived WebSocket sessions.

Example Caddyfile:

```text
noduno.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

## Installer URLs

Every device group automatically receives an enrollment secret on creation. Public installer URLs work immediately, match group names case-insensitively, and stamp the latest downloaded release binary with an embedded group config trailer (falling back to building from `NODUNO_SOURCE` only if no release binary exists yet):

- `https://noduno.example.com/<group>/windows/amd64` (alias: `win`, `x64`, `x86_64`)
- `https://noduno.example.com/<group>/darwin/arm64` (alias: `mac`, `macos`, `aarch64`)
- `https://noduno.example.com/<group>/linux/amd64`
- `https://noduno.example.com/<group>/android` (alias: `apk`, `/<group>/android/arm64`)

Desktop admin installers are served at:

- `https://noduno.example.com/admin/installer/windows/amd64`
- `https://noduno.example.com/admin/installer/darwin/arm64`
- `https://noduno.example.com/admin/installer/linux/amd64`

## GitHub Release Sync

When `NODUNO_GITHUB_REPO` is set (default `haverfalat/noduno`), the API checks the repository's latest GitHub Release containing `noduno-manifest.json`, downloads updated assets, verifies their SHA-256 checksums, and makes them available to agents and admin consoles automatically.
