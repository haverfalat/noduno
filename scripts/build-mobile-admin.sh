#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

# Packages cmd/admin directly into native mobile apps (Android APK / iOS app/IPA)
# using the single shared Fyne Go codebase - zero separate mobile UI to maintain.
VER="${ADMIN_VERSION:-2026.12.45}"
if ! command -v fyne >/dev/null 2>&1; then
  echo "Installing Fyne CLI..."
  go install fyne.io/fyne/v2/cmd/fyne@latest
fi

FYNE_BIN="$(command -v fyne || echo "$(go env GOPATH)/bin/fyne")"
export ANDROID_HOME="${ANDROID_HOME:-/opt/homebrew/share/android-commandlinetools}"

case "${1:-all}" in
  android)
    echo "Packaging Noduno Admin APK ($VER)..."
    "$FYNE_BIN" package -os android -appID hu.0xf.noduno.admin -appVersion "$VER" -name "Noduno Admin" -icon cmd/admin/assets/icon.png ./cmd/admin
    mv -f "Noduno Admin.apk" "bin/noduno-admin-$VER.apk" 2>/dev/null || true
    ;;
  ios)
    echo "Packaging Noduno Admin iOS app ($VER)..."
    "$FYNE_BIN" package -os ios -appID hu.0xf.noduno.admin -appVersion "$VER" -name "Noduno Admin" -icon cmd/admin/assets/icon.png ./cmd/admin
    mv -f "Noduno Admin.ipa" "bin/noduno-admin-$VER.ipa" 2>/dev/null || true
    ;;
  *)
    "$0" android
    "$0" ios
    ;;
esac
