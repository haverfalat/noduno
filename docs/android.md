# Android & Android TV Agent

The Android agent is a native Kotlin application located in `android-agent/`. It targets Android 8.0+ (API 26) and supports both touch devices and Android TV (Leanback).

## Supported Capabilities

- **Remote Screen Viewing & Control**: Live `MediaProjection` screen streaming with normalized touch input, tap, double-tap, long-press (right-click), drag/swipe gestures, scroll (`dx`/`dy`), text entry, and navigation keys (`Back`, `Home`, `Recents`, `D-Pad`, `Notifications`, `Lock`).
- **Notifications (Popups)**: Handles `ui.popup` (and legacy `notify.popup`) by posting a high-priority Android notification with expanded text and an optional tappable `http`/`https` link.
- **Terminal**: Interactive `/system/bin/sh` session.
- **File Manager**: Directory listing, upload, download, and ZIP archive creation.
- **Camera & Audio**: Camera2 preview and microphone capture where hardware and permissions allow.
- **System Info & Diagnostics**: Installed user applications (`apps.list`), accessible processes (`proc.list`), network diagnostics (`ping`, `dns`, `tcp`, `http`), and location (`loc.get`).
- **Clipboard**: Explicit on-demand read/write/clear (`clip.get`, `clip.set`, `clip.clear`).
- **Overlays & Restrictions**: Lock screen overlay, input lock (via Accessibility), and live screen casting overlay (requires Display Over Other Apps).
- **Power**: Screen lock via Device Admin (`dpm.lockNow()`).

## Required Permissions

Android enforces runtime permissions and special settings grants per capability:

| Feature | Android Permission / Setting |
| --- | --- |
| Background persistence | Ignore Battery Optimizations + Boot receiver |
| Screen viewing | Screen Capture (`MediaProjection`) |
| Remote input control & input lock | Accessibility Service (`Noduno Accessibility`) |
| Popup notifications | Notifications (`POST_NOTIFICATIONS` on Android 13+) |
| Lock screen & casting overlays | Display Over Other Apps (`SYSTEM_ALERT_WINDOW`) |
| File manager | All Files Access (`MANAGE_EXTERNAL_STORAGE`) on Android 11+ |
| Camera / Audio / Location | Standard runtime permissions |
| Lock screen power action | Device Admin receiver |

If a required permission is missing (for example Accessibility for input control or Notifications for popups), the agent returns an explicit error message to the Admin Console rather than failing silently.

## OS Limitations

- Non-rooted Android does not allow full `reboot`/`shutdown` or blocking hardware power buttons without Device Owner (MDM) provisioning.
- `/proc` visibility is restricted by SELinux on modern Android; `proc.list` returns only processes readable by the app UID.
- Background `MediaProjection` capture must be approved on the device screen by Android policy.

## Building

```sh
make android
```

The APK is copied to `bin/noduno-agent-android.apk` and automatically takes its `versionName` and `versionCode` from the root `VERSION` file.
