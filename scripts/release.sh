#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

DEFAULT_VER="$(tr -d '[:space:]' < VERSION)"
VER="${1:-$DEFAULT_VER}"
export ADMIN_VERSION="$VER"

echo "==> [1/4] Running Go tests..."
go test -count=1 ./tests/...

echo "==> [2/4] Building API, Agents, Desktop Admin, and /web WASM ($VER)..."
mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/api-linux-amd64 ./cmd/api
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o bin/agent-windows-amd64.exe ./cmd/agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o bin/agent-linux-amd64 ./cmd/agent
go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o bin/agent-darwin-arm64 ./cmd/agent
go build -trimpath -ldflags "-X noduno/pkg/buildinfo.Version=$VER" -o bin/admin ./cmd/admin
ADMIN_VERSION="$VER" sh scripts/package-admin.sh
if [ -x /opt/homebrew/bin/x86_64-w64-mingw32-gcc ]; then
  CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=/opt/homebrew/bin/x86_64-w64-mingw32-gcc go build -trimpath -ldflags "-H windowsgui -X noduno/pkg/buildinfo.Version=$VER" -o bin/admin-windows-amd64.exe ./cmd/admin
fi
sh scripts/build-web-admin.sh

if [ -d android-agent ]; then
  echo "==> [3/4] Building Android / Android TV Agent APK ($VER)..."
  ANDROID_HOME="${ANDROID_HOME:-/opt/homebrew/share/android-commandlinetools}"
  export ANDROID_HOME
  if [ -x android-agent/gradlew ]; then
    ./android-agent/gradlew -p android-agent assembleDebug -PnodunoVersion="$VER"
  else
    gradle -p android-agent assembleDebug -PnodunoVersion="$VER"
  fi
  cp -f android-agent/app/build/outputs/apk/debug/app-debug.apk bin/noduno-agent-android.apk
fi

echo "==> [4/4] Release artifacts ready in bin/ for version $VER"
ls -lh bin/
