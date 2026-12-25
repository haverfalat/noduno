#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

APP="bin/Noduno Admin.app"
ICONSET="/tmp/noduno_admin.iconset"
rm -rf "$APP" "$ICONSET"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources" "$ICONSET"

VER="${ADMIN_VERSION:-$(tr -d '[:space:]' < VERSION)}"
go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o "$APP/Contents/MacOS/noduno-admin" ./cmd/admin

for sz in 16 32 128 256 512; do
  sips -z $sz $sz internal/admin/ui/assets/icon.png --out "$ICONSET/icon_${sz}x${sz}.png" >/dev/null
  sips -z $((sz*2)) $((sz*2)) internal/admin/ui/assets/icon.png --out "$ICONSET/icon_${sz}x${sz}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns"
rm -rf "$ICONSET"

cat > "$APP/Contents/Info.plist" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleIdentifier</key>
  <string>io.noduno.admin</string>
  <key>CFBundleName</key>
  <string>Noduno Admin</string>
  <key>CFBundleDisplayName</key>
  <string>Noduno Admin</string>
  <key>CFBundleExecutable</key>
  <string>noduno-admin</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon.icns</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSScreenCaptureUsageDescription</key>
  <string>Noduno Admin uses Screen Recording to cast your display or a selected window to managed devices.</string>
  <key>NSMicrophoneUsageDescription</key>
  <string>Noduno Admin uses your microphone for two-way voice talkback to managed devices.</string>
</dict>
</plist>
EOF

SIGN_ID="${NODUNO_SIGN_IDENTITY:-}"
if [ -z "$SIGN_ID" ]; then
  SIGN_ID=$(security find-identity -v -p codesigning 2>/dev/null | awk -F'"' '/Noduno Code Signing/{print $2; exit}')
fi
if [ -z "$SIGN_ID" ]; then
  SIGN_ID=$(security find-identity -v -p codesigning 2>/dev/null | awk -F'"' '/"/{print $2; exit}')
fi
if [ -z "$SIGN_ID" ]; then
  SIGN_ID="-"
fi
codesign --force --deep --sign "$SIGN_ID" --identifier io.noduno.admin "$APP" >/dev/null 2>&1 || true

echo "Packaged $APP"
