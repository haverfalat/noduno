#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

output=bin/web-admin
mkdir -p "$output"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
terminal_dir="$(go list -m -f '{{.Dir}}' github.com/fyne-io/terminal)"
if [ -z "$terminal_dir" ]; then
	go mod download github.com/fyne-io/terminal
	terminal_dir="$(go list -m -f '{{.Dir}}' github.com/fyne-io/terminal)"
fi
test -f "$terminal_dir/term_unix.go"
# Keep the upstream terminal renderer and replace its local shell hooks in a temporary module.
cp -R "$terminal_dir" "$scratch/terminal"
chmod -R u+w "$scratch/terminal"
rm "$scratch/terminal/term_unix.go"
cp scripts/web/terminal_wasm.go.txt "$scratch/terminal/term_wasm.go"
cp go.mod "$scratch/web.mod"
cp go.sum "$scratch/web.sum"
go mod edit -modfile "$scratch/web.mod" -replace "github.com/fyne-io/terminal=$scratch/terminal"
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath -modfile "$scratch/web.mod" -o "$scratch/noduno.wasm" ./cmd/admin
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" scripts/web/index.html scripts/web/boot.js scripts/web/manifest.json internal/admin/ui/assets/icon.png "$scratch/noduno.wasm" "$output/"
if command -v sha256sum >/dev/null 2>&1; then
	wasm_hash="$(sha256sum "$output/noduno.wasm")"
else
	wasm_hash="$(shasum -a 256 "$output/noduno.wasm")"
fi
wasm_sha="${wasm_hash%% *}"
cat > "$output/version.json" <<EOF
{"version":"${ADMIN_VERSION:-dev}","wasm_sha256":"$wasm_sha","built_at":"$(date -u +%Y-%m-%dT%H:%M:%SZ)"}
EOF
