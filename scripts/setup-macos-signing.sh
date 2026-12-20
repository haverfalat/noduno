#!/bin/sh
set -eu

CERT_NAME="Noduno Code Signing"
if security find-identity -v -p codesigning 2>/dev/null | grep -q "$CERT_NAME"; then
  echo "Code signing identity '$CERT_NAME' already exists."
  exit 0
fi

TMP_DIR=$(mktemp -d)
trap 'rm -rf "$TMP_DIR"' EXIT

cat > "$TMP_DIR/cert.cfg" <<EOF
[ req ]
default_bits       = 2048
distinguished_name = dn
prompt             = no
[ dn ]
CN = $CERT_NAME
[ ext ]
keyUsage = digitalSignature
extendedKeyUsage = codeSigning
basicConstraints = CA:FALSE
EOF

openssl req -x509 -newkey rsa:2048 -nodes -days 3650 \
  -config "$TMP_DIR/cert.cfg" -extensions ext \
  -keyout "$TMP_DIR/key.pem" -out "$TMP_DIR/cert.pem" >/dev/null 2>&1

openssl pkcs12 -export -legacy -out "$TMP_DIR/cert.p12" \
  -inkey "$TMP_DIR/key.pem" -in "$TMP_DIR/cert.pem" -passout pass:noduno >/dev/null 2>&1 || \
openssl pkcs12 -export -out "$TMP_DIR/cert.p12" \
  -inkey "$TMP_DIR/key.pem" -in "$TMP_DIR/cert.pem" -passout pass:noduno >/dev/null 2>&1

security import "$TMP_DIR/cert.p12" -k ~/Library/Keychains/login.keychain-db -P noduno -T /usr/bin/codesign
security add-trusted-cert -d -r trustRoot -k ~/Library/Keychains/login.keychain-db "$TMP_DIR/cert.pem"
echo "Installed trusted '$CERT_NAME' certificate. Future Noduno Admin updates will preserve macOS TCC permissions."
