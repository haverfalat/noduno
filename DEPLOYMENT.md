# Deploying Noduno

This guide covers running the Noduno server in production, setting up HTTPS behind a reverse proxy, installing agents, and publishing updates.

## Requirements

- Linux server (or Windows/macOS host) running the `api` binary
- PostgreSQL 14 or newer (tables are created automatically on startup)
- A domain name with HTTPS (recommended via Caddy or Nginx)
- If building from source: Go 1.26+ and Bun

## 1. Build the Server and Web Console

Download prebuilt binaries from [GitHub Releases](https://github.com/haverfalat/noduno/releases), or build from source:

```sh
# API server (Linux amd64)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/api-linux-amd64 ./cmd/api

# Web and mobile console (outputs to admin/build/)
cd admin
bun install
bun run build
cd ..
```

To build the native desktop admin app (Windows, macOS, or Linux):

```sh
cd admin
bunx tauri build
```

## 2. Create Your First Admin Account

```sh
export DATABASE_URL="postgres://noduno:your-password@127.0.0.1:5432/noduno?sslmode=disable"
./bin/api-linux-amd64 -create-admin admin -password "ChangeMeNow!"
```

## 3. Run as a Systemd Service (Linux)

Copy the API binary to `/opt/noduno/api` and the contents of `admin/build/` to `/opt/noduno/web/`.

Create `/etc/systemd/system/noduno-api.service`:

```ini
[Unit]
Description=Noduno API Server
After=network-online.target postgresql.service
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/opt/noduno
Environment=DATABASE_URL=postgres://noduno:your-password@127.0.0.1:5432/noduno?sslmode=disable
Environment=NODUNO_LISTEN=127.0.0.1:8787
Environment=NODUNO_URL=https://noduno.example.com
Environment=NODUNO_WEB_DIR=/opt/noduno/web
Environment=NODUNO_AUTO_SYNC=true
ExecStart=/opt/noduno/api
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
```

Enable and start the service:

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now noduno-api
sudo systemctl status noduno-api
```

## 4. Environment Variables

| Variable | Default | Description |
| :--- | :--- | :--- |
| `DATABASE_URL` | *(required)* | PostgreSQL connection string. |
| `NODUNO_LISTEN` | `:8787` | Address and port the server listens on. |
| `NODUNO_URL` | `http://127.0.0.1:8787` | Public URL baked into agent and admin installers. |
| `NODUNO_WEB_DIR` | *(empty)* | Directory containing the built SvelteKit console (`admin/build/`) served at `/web/`. |
| `NODUNO_GITHUB_REPO` | `haverfalat/noduno` | GitHub repository checked for automatic release syncing. |
| `NODUNO_AUTO_SYNC` | `true` | Set to `false` for offline or air-gapped deployments. |
| `NODUNO_SYNC_INTERVAL` | `15m` | How often to check GitHub for newer releases (minimum `1m`). |

## 5. Reverse Proxy & HTTPS

Serve both the API and `/web/` on the same HTTPS origin. WebSocket upgrades must be forwarded, along with client IP headers (`X-Forwarded-For`, `X-Real-IP`, or `CF-Connecting-IP`). Noduno automatically trusts loopback, private, and link-local proxy addresses so real client IPs appear in device records and the audit log.

### Caddy Example

```caddyfile
noduno.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

### Nginx Example

```nginx
server {
    listen 443 ssl http2;
    server_name noduno.example.com;

    ssl_certificate     /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;

    client_max_body_size 128m;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 3600s;
    }
}
```

### Verify the Deployment

```sh
systemctl is-active noduno-api
curl -fsS -o /dev/null https://noduno.example.com/web/
curl -sS -o /dev/null -w '%{http_code}\n' https://noduno.example.com/inventory
```

Expect HTTP `200` for `/web/` and HTTP `401` for `/inventory` without authentication.

## 6. Installing Agents

Create a group in the Admin Console (for example, `office`), then download and run its installer link on each target device. Every installer already includes your `NODUNO_URL` and group enrollment key, so treat distributed installers like credentials.

```powershell
# Windows (PowerShell as Administrator)
Invoke-WebRequest "https://noduno.example.com/office/windows/amd64" -OutFile noduno-agent.exe
.\noduno-agent.exe
```

```sh
# Linux (desktop or headless server)
curl -fsSL "https://noduno.example.com/office/linux/amd64" -o noduno-agent
chmod +x noduno-agent
sudo ./noduno-agent

# macOS (Apple Silicon)
curl -fsSL "https://noduno.example.com/office/darwin/arm64" -o noduno-agent
chmod +x noduno-agent
sudo ./noduno-agent -setup-permissions
sudo ./noduno-agent
```

Useful agent flags:

- `-headless` forces headless server mode (also auto-detected when no display is present).
- `-uninstall` cleanly removes the installed service and agent files.

### Install Directories and Logs

| OS | Directory | Service Manager |
| :--- | :--- | :--- |
| Windows | `C:\ProgramData\Noduno` | Windows Service Control Manager |
| macOS | `/Library/Application Support/Noduno` | `launchd` |
| Linux | `/var/lib/noduno` | `systemd` (via `kardianos/service`) |

Logs rotate automatically at 2 MiB with 7-day retention and exclude secrets and tokens.

## 7. Updates & Rollbacks

### Automatic Updates (Default)

When `NODUNO_AUTO_SYNC=true`, the server checks GitHub Releases on the configured interval and syncs newer agent and admin builds.

- **Agents** check `/agent/update/{os}/{arch}` shortly after startup and every 60 seconds. Each update verifies SHA-256, runs `-self-test`, and performs a 60-second health trial. If anything fails, the agent rolls back automatically to the previous working version.
- **Desktop Admin** checks `/admin/update/{os}/{arch}` from the **Updates** page and downloads from `/admin/release/{os}/{arch}`.
- **Web Admin** is served directly from `NODUNO_WEB_DIR` at `/web/`.

### Manual Uploads (Offline / Air-Gapped)

Set `NODUNO_AUTO_SYNC=false`, then upload builds via the **Updates** page or API using an admin Bearer token:

```sh
# Upload an agent binary (os: windows, darwin, linux, android)
curl -X PUT -H "Authorization: Bearer $TOKEN" \
  --data-binary @bin/agent-linux-amd64 \
  "https://noduno.example.com/releases/linux/amd64?version=1.0.39&kind=agent"

# Upload an admin binary
curl -X PUT -H "Authorization: Bearer $TOKEN" \
  --data-binary @bin/noduno-admin-windows-amd64.exe \
  "https://noduno.example.com/releases/windows/amd64?version=1.0.39&kind=admin"
```

### Public Download Endpoints

- **Group agent installer:** `GET /{group}/{platform}/{arch}` (or `/{group}/p/{profileId}/{platform}/{arch}` for a specific profile)
- **Admin installer (prefilled with server URL):** `GET /admin/installer/{platform}/{arch}`
- **Raw self-update endpoints:** `GET /agent/release/{os}/{arch}` and `GET /admin/release/{os}/{arch}`

### Server Upgrade & Rollback

1. Back up the current `/opt/noduno/api` binary and `/opt/noduno/web/` directory.
2. Replace them with the new matching build (deploy the API and web console together).
3. Run `sudo systemctl restart noduno-api`.

To roll back, restore the previous binary and web directory pair and restart `noduno-api`.
