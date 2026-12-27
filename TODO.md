# Noduno TODO

Planned features and improvements to bring Noduno even closer to (and past) alternatives like MeshCentral, RustDesk, and Tactical RMM.

## Remote Desktop & Protocols

- [x] **Hardware video codecs (H.264 / H.265 / AV1 / WebRTC):** Move beyond JPEG/PNG tile streaming for much lower bandwidth and smoother 60 FPS video/WAN remote desktop.
- [x] **RDP login support:** Allow connecting to remote Windows machines via RDP (including credential/login prompt) through an agent relay or browser client.
- [ ] **Web RDP support:** Run RDP sessions directly in the browser (`/web/`), matching the desktop in-app IronRDP client (e.g. via IronRDP WASM or a server-side WebSocket gateway).
- [x] **VNC support:** Support relaying/viewing VNC sessions (agentless devices and Linux/macOS targets).

## Power & Discovery

- [ ] **Wake-on-LAN (WoL):** Send magic packets from the server or an online peer agent on the same LAN to wake powered-off devices.

## Helpdesk & Security

- [ ] **User consent prompts:** Optional per-group/per-profile prompt asking the local user to approve or decline remote view/control sessions (with timeout and audit log).

## Networking

- [x] **Port Forward & CIDR VPN tunnel runner (Tauri desktop):** Port the local TCP listener and CIDR tunnel runner into `admin/src-tauri/` and add Start/Stop controls in `NetworkRulesView.svelte` (backend/agent support already exists).

## Fixes & Polish

- [ ] **Foreground popups:** Ensure agent popups reliably open in the foreground on target desktops instead of appearing behind other windows.
- [ ] **Optimize periodic screenshot storage:** Heavily reduce storage size for automatic screenshots (e.g. modern codecs like WebP/AVIF, smarter compression/downscaling, and deduplicating unchanged frames).

## Mobile

- [ ] **Full desktop-to-mobile feature parity:** Make all mobile screens match desktop functionality (screen/monitor picker, display controls, RDP, VNC, and every device tool fully usable on touch devices).
- [ ] **Native mobile admin apps (iOS & Android):** Dedicated mobile apps (via Tauri mobile or native wrappers) building on the existing responsive SvelteKit console and touch remote desktop controls.
