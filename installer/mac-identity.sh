#!/usr/bin/env bash
# Prepare the certificate that build-pkg.sh signs the Mac app and agent with. Needs macOS.
#   eval "$(installer/mac-identity.sh <release.key>)"
# It is made from the release key, so every release has the same one, and macOS keeps the app's Screen Recording and
# Accessibility permissions after an update. It lives in a keychain of its own, in a temporary folder.
set -euo pipefail
KEY=$1
D=$(mktemp -d); PASS=$(/usr/bin/openssl rand -hex 16); KC="$D/helm.keychain-db"
{
  (cd "$(dirname "$0")/.." && go run ./cmd/helm-sign mac-identity -key "$KEY" -out "$D")
  # the system's own openssl: macOS cannot read what newer ones write
  /usr/bin/openssl pkcs12 -export -inkey "$D/mac.key" -in "$D/mac.crt" -name "Helm Cloud Mac app" -out "$D/mac.p12" -passout "pass:$PASS"
  security create-keychain -p "$PASS" "$KC"
  security set-keychain-settings "$KC" # no time limit
  security unlock-keychain -p "$PASS" "$KC"
  security import "$D/mac.p12" -k "$KC" -P "$PASS" -T /usr/bin/codesign
  security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$PASS" "$KC" >/dev/null
  security list-keychains -d user -s "$KC" $(security list-keychains -d user | tr -d '"')
  rm -f "$D/mac.key" "$D/mac.p12"
} >&2
ID=$(security find-identity "$KC" | grep -oE '[0-9A-F]{40}' | head -1)
[[ $ID ]] || { echo "the certificate did not arrive in the keychain" >&2; exit 1; }
printf 'export HELM_MAC_IDENTITY=%q HELM_MAC_KEYCHAIN=%q\n' "$ID" "$KC"
