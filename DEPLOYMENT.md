# Noduno deployment

Updated December 13, 2026.

## Browser admin console

The current deployment serves [Noduno Admin](https://noduno.example.com/web/) through the existing Noduno API. Operators sign in with their existing Noduno accounts.

### Build and run locally

```sh
sh scripts/build-web-admin.sh
NODUNO_WEB_DIR="$PWD/bin/web-admin" sh scripts/dev.sh
```

Open [the local browser console](http://127.0.0.1:8787/web/). The build uses Go 1.26 or later and writes `index.html`, `boot.js`, `wasm_exec.js`, `noduno.wasm`, and `icon.png` to `bin/web-admin/`. Publish those files together so the Go runtime and WebAssembly binary match.

### Publish a console-only update

Rebuild with `sh scripts/build-web-admin.sh` and publish the contents of `bin/web-admin/` together. The existing API can serve a UI-only update from its configured asset directory. Restart the service if changing `NODUNO_WEB_DIR` in the systemd unit. If the console requires new API behavior, use the API and web rollout below.

### Deploy the API and web assets

1. Build the matching API binary for the server. For Linux amd64, run `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/api-linux-amd64 ./cmd/api`.
2. Stage the API binary and the contents of `bin/web-admin/` on the server. Verify the SHA-256 checksums before activation. Keep a copy of the running API binary and systemd configuration for rollback.
3. Set `NODUNO_WEB_DIR` to the absolute path of the deployed asset directory. On the current host, `noduno-api.service` runs `/opt/noduno/api`, and the drop-in at `/etc/systemd/system/noduno-api.service.d/90-web-admin.conf` sets the web directory. Keep the existing database and release configuration.
4. Activate the staged binary, run `systemctl daemon-reload` if the unit configuration changed, and restart `noduno-api.service`. An API restart interrupts existing live sessions. The browser rollout on December 13 used the same database schema as the previous build.
5. Serve the console and API on the same HTTPS origin. Forward the public `Host`, `Origin`, and WebSocket upgrade for `/web/sessions/`. Serve `/web/noduno.wasm` as `application/wasm`. Loopback HTTP is supported for local development.

```sh
systemctl is-active noduno-api
curl -fsS -o /dev/null https://noduno.example.com/web/
curl -fsSI https://noduno.example.com/web/noduno.wasm
curl -sS -o /dev/null -w '%{http_code}\n' https://noduno.example.com/inventory
```

Expect HTTP 200 for the console and its assets, and HTTP 401 for inventory without a login. Compare the served WASM checksum with the staged artifact. Sign in with an authorized account and open a live session on an approved device to verify production authentication and WebSocket relaying.

To roll back, restore the previous API binary and web configuration as a pair, reload systemd if the drop-in changed, and restart the API. For the first web rollout, leave `NODUNO_WEB_DIR` unset when restoring the previous binary. Verify the API with the existing native console.

### Browser session behavior

Login uses the existing API. To open a live session, the browser requests a ticket and receives a one-use, 30-second cookie scoped to that WebSocket path. The API validates the exact origin, originating login, and device access before joining the authenticated NDP2 relay. Existing agents continue to use their existing endpoints. Browser sessions use the relay. The desktop can negotiate a direct LAN or P2P path for eligible sessions.

Browser transfers stage downloads and folder archives in memory with a 128 MiB limit. Browser downloads restart when retried. Bulk downloads may require the browser's permission to save multiple files.

The deployed HTTPS page and WASM checksum were verified, along with unauthenticated API and WebSocket responses. Chrome sign-in, inventory, terminal, and byte-for-byte upload and download were verified locally against a live macOS agent. Production sign-in and live browser screen sharing, camera, and audio still need verification.

## Roll out website presets, playback, and networking

Deploy the updated API before publishing updated agents. The API adds the website preset kind, recognizes the new network permissions and session kinds, and accepts playback fields in inventory reports. Publish the matching desktop and WebAssembly consoles after updating the API.

### Port forwarding

Grant `network.forward` to an eligible operator with device access, or use an administrator account. In Noduno Desktop, open the device's **Port Forwarding** tab, enter a device TCP port, and choose a local port. Local port 0 lets the OS assign a free port. The listener binds to `127.0.0.1` on the console computer and connects to `127.0.0.1` on the device. It uses the authenticated session relay. Closing the device window or selecting **Stop forwarding** closes the listener and active connections. Open the displayed address in a local browser or TCP client.

### Tailscale exit nodes and subnets

On a Linux agent, install and authenticate Tailscale, enable IP forwarding as required, and give the agent OS-level permission to manage Tailscale preferences. Grant `network.routes.manage` in Noduno to an eligible operator with device access, or use an administrator account.

Open the device's **VPN Routes** tab from either console. Enable the exit node setting or enter CIDRs such as `10.0.0.0/16`, then confirm the advertised configuration. Noduno reads the current advertisements before applying changes. Approve the routes and exit node using your tailnet's policy or admin console. Select the exit node or accept subnet routes in your Tailscale client to use them. [Exit node setup](https://tailscale.com/docs/features/exit-nodes/how-to/setup?tab=linux) · [Subnet router setup](https://tailscale.com/docs/features/subnet-routers/how-to/setup).

### Playback capture

macOS 14.2 or later uses Core Audio taps for system-wide playback and the primary stream on a selected output. The macOS agent declares system audio capture in its usage descriptions. macOS controls permission prompts and recording access. Windows uses WASAPI loopback, and Linux uses PulseAudio or PipeWire Pulse monitor sources. The Windows and Linux defaults capture the mix on the current default output. [Apple Core Audio taps](https://developer.apple.com/documentation/coreaudio/capturing-system-audio-with-core-audio-taps) · [Microsoft WASAPI loopback](https://learn.microsoft.com/en-us/windows/win32/coreaudio/loopback-recording).

## Agent installation

In the Groups tab, choose Installer and select the target operating system and architecture. The same group installer can enroll multiple computers. Run it on each target. macOS requests administrator approval, Windows requests elevation through UAC when needed, and Linux requests sudo authentication.

Set NODUNO_URL to the HTTPS address reachable from the school computers before generating installers. The default loopback address is suitable for local development. NODUNO_SOURCE selects the source checkout used for builds. NODUNO_VERSION identifies the installer build. NODUNO_LISTEN sets the API bind address when using a TLS reverse proxy.

### Windows desktop sharing

Download a fresh Windows group executable from Groups → Installer. The API caches builds in memory, so restart the API with the updated checkout or change its build version before downloading.

1. Double-click the download on the desktop you want to share.
2. Approve Windows administrator access if prompted. Check the server and the administrator account in the Noduno prompt before approving sharing. Declining either prompt stops this launch.
3. Keep the console open. In the updated admin console, choose the online row marked **Windows Desktop**. This label indicates that the device reports screen support and you have operator access.
4. Close the console or press Ctrl+C to stop sharing. Sharing does not resume automatically at login. Download a new executable to update this app.

The foreground agent shares the desktop it was launched from. It cannot control the secure UAC desktop, a locked desktop, or a different login session. PowerShell inherits the launching account and its privileges. It requires ConPTY and Windows PowerShell. Camera streaming requires FFmpeg with DirectShow. Use the updated admin console to opt in to clipboard sync.

The foreground device has its own identity, separate from an installed service. The elevated account stores a random device ID per server and group credential in `HKCU\Software\Noduno\Desktop`. The existing deployment endpoint rotates the device credential at launch. A second foreground instance in the same login session is blocked.

For service-only installation, run the group executable with `-install`. Windows services run in Session 0 and do not share the signed-in desktop. An existing service stays installed when the foreground executable runs.

The Windows agent rejects screen and clipboard requests in Session 0 or when it cannot identify its session. An updated console stops retrying after the agent reports an unavailable desktop. A nonzero session ID alone does not establish that the workstation is unlocked.

After PowerShell starts, the agent reports its inherited Windows account and session ID in an optional terminal context frame. The console distinguishes service session 0 from an interactive session and shows an unconfirmed identity for older agents. This information describes the account at startup. It does not switch accounts or grant permissions.

Windows service uninstallation removes recognized agent files and lists unfamiliar files and directories under `remaining`. Only a successful server decommission response sets `credential_revoked`. If revocation fails, revoke the device in the admin console even if the local configuration was removed. The separate foreground device retains its own registration.

### Installed services

Service installers persist a bootstrap credential and stable identity before the service starts. Enrollment retries automatically while the API is unavailable. Repeating an interrupted enrollment retains the same device row. Once enrolled, the bootstrap credential is replaced with the device token. Installed agents store their own device token and identity in the protected installation directory. The enrollment secret embedded in an installer allows new registrations in that group. Treat distributed installers as credentials.

The service uses launchd on macOS, the Windows Service Control Manager on Windows, and the native service manager selected by kardianos/service on Linux. It runs under a system account independently of interactive login. Audio access depends on the operating system session and audio service permissions.

Installation directories are /Library/Application Support/Noduno on macOS, ProgramData/Noduno on Windows, and /var/lib/noduno on Linux. Windows access is restricted to SYSTEM and Administrators. Unix installations require root.

## Publishing updates (Agents & Admin Clients)

Build workers and admin binaries from the same source with an explicit version (defaults to root `VERSION`, overridable via `-X noduno/pkg/buildinfo.Version=$VER`):

```sh
VER="2026.12.38"
# API (Linux amd64)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/api-linux-amd64 ./cmd/api

# Agents (macOS requires CGO for CoreAudio/AVFoundation; Linux/Windows use CGO_ENABLED=0)
go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o bin/agent-darwin-arm64 ./cmd/agent
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o bin/agent-windows-amd64.exe ./cmd/agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o bin/agent-linux-amd64 ./cmd/agent

# Admin Consoles (Windows Admin requires mingw-w64 for Fyne CGO)
go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o bin/admin ./cmd/admin
sh scripts/package-admin.sh
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=/opt/homebrew/bin/x86_64-w64-mingw32-gcc go build -trimpath -ldflags "-H windowsgui -X noduno/pkg/buildinfo.Version=$VER" -o bin/admin-windows-amd64.exe ./cmd/admin
```

### Production Server Deployment (`https://noduno.example.com`)
Always build and deploy `/opt/noduno/api` + `bin/web-admin/` **before** publishing new agent/admin releases (`api` decodes JSON with `DisallowUnknownFields`):
1. Run `sh scripts/release.sh <version>` to run tests and build `bin/api-linux-amd64`, `bin/web-admin/`, all agents (`windows/amd64`, `darwin/arm64`, `linux/amd64`, `bin/noduno-agent-android.apk`), and desktop admins.
2. Copy `bin/api-linux-amd64` to `/opt/noduno/api` and `bin/web-admin/.` to `/opt/noduno/web-admin-5WlsIjDN/` on `10.0.0.9`.
3. Restart `noduno-api.service` (`systemctl restart noduno-api && systemctl is-active noduno-api`). `/web` clients automatically detect new `version.json` builds within 60s.
4. Upload **Agent** releases (`kind=agent`, default) and **Admin Client** releases (`kind=admin`) with an admin Bearer token:
   - `PUT /releases/{os}/{arch}?version={version}&kind=agent` (`os`: `windows`, `darwin`, `linux`, `android`)
   - `PUT /releases/{os}/{arch}?version={version}&kind=admin`
5. For Android / Android TV updates over ADB without interrupting foreground playback: `adb -s <ip>:5555 install -r bin/noduno-agent-android.apk`.

### Installers & Auto-Update Endpoints
- **Agent public group installers:** `GET /{groupid}/{platform}/{arch}` (e.g. `https://noduno.example.com/1/win/amd64`, `https://noduno.example.com/1/mac/arm64`, `https://noduno.example.com/1/android/arm64`).
- **Admin client normal installers:** `GET /admin/installer/{platform}/{arch}` (e.g. `https://noduno.example.com/admin/installer/win/amd64`, `https://noduno.example.com/admin/installer/mac/arm64`).
- **Admin client self-update manifest:** `GET /admin/update/{os}/{arch}` + `GET /admin/release/{os}/{arch}` (used by **Updates -> Check & Update Admin** in Noduno Desktop).

Installed agent supervisors check `/agent/update/{os}/{arch}` after 15 seconds, then every 60 seconds. The supervisor downloads to a temporary file while the current worker keeps running, pins the manifest checksum, verifies SHA-256 and `-self-test`, journals the pending candidate, runs a 60-second health trial, automatically rolls back on failure, and prunes old release binaries on commit.

Configuration and enrollment state are independent of release files. A rejected release is skipped until a different binary is published. Publish a different build to retry an unsuccessful update.

Update authenticity currently relies on authenticated HTTPS and administrator-only release publication. Separate artifact signatures, staged rollouts, and supervisor self-updates remain open work.

## Recovery and logging

The native service manager restarts the supervisor. Windows recovery is configured to restart after five seconds. The supervisor restarts worker processes, monitors local progress, and maintains a lease. An orphaned worker exits when its supervisor lease expires or changes. Process locks prevent simultaneous supervisors and installations.

The agent reconnects after network failures and preserves its enrolled identity. Loss of API access during a candidate trial causes conservative rollback. A committed worker retries API startup instead of requiring a new enrollment.

Logs rotate at 2 MiB with one compressed backup and a 7-day retention limit in the installation directory. Credentials are excluded from routine lifecycle logs.

## Agent verification status

Automated tests cover shared group enrollment, persistent identity, checksum rejection, temporary file cleanup, interrupted trial recovery, worker crashes, and restoring a working executable after a crashing update. Native service installation, reboot recovery, Windows UAC/SCM behavior, Linux service-manager behavior, and macOS launchd behavior still require testing on the target systems.

This implementation has not completed production acceptance testing. Uninstall/reinstall recovery, artifact signatures, long-duration resource tests, and native service fault tests remain open. Local builds and process-level tests do not establish reboot or session-independent operation on all supported platforms.

## Windows desktop verification

From an elevated PowerShell on an unlocked test desktop, run the following command from the checkout.

    go test -v -count=1 -timeout=2m ./tests/...

Alternatively, build the test executable with `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o bin/noduno-windows-amd64.test.exe ./tests` and run it using `.\noduno-windows-amd64.test.exe -test.v -test.timeout=2m`. Check that the capture and administrator terminal tests both pass. A skipped test leaves that behavior unverified. These tests use a local WebSocket and capture a frame in memory. They do not enroll the machine.

For a live check, double-click the group download from a standard Windows desktop. Cancel UAC and verify that the app exits without connecting. Repeat and approve UAC, then decline Noduno sharing and verify the same result. Finally approve both prompts after verifying the server and account. Select the online **Windows Desktop** device, verify pointer and keyboard control in an empty editor, then open and close a terminal several times. Close the foreground console and verify the device disconnects. Check that launching again reuses its device record.
