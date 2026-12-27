#!/usr/bin/env bash
# Build Helm-Viewer-Setup.msi (the administrator's remote-screen app) with wixl, then add launch conditions with msibuild.
# usage: build-viewer-msi.sh <version x.y.z> <Helm-Viewer.exe> <output.msi>
set -euo pipefail
VERSION=${1:?version}; EXE=${2:?viewer exe}; OUT=${3:?output msi}
HERE=$(cd "$(dirname "$0")" && pwd)
[[ $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "version must be x.y.z" >&2; exit 1; }
command -v wixl >/dev/null && command -v msibuild >/dev/null || { echo "install msitools (wixl, msibuild)" >&2; exit 1; }
rm -f "$OUT"
wixl -a x64 -D "VERSION=$VERSION" -D "ViewerExe=$EXE" -o "$OUT" "$HERE/viewer.wxs"
msibuild "$OUT" -q "INSERT INTO \`LaunchCondition\` (\`Condition\`,\`Description\`) VALUES ('Installed OR VersionNT >= 603','Helm Viewer needs Windows 8.1 or newer.')"
# A portable copy registers helm:// for its own user, and Windows prefers that to ours even when the copy is gone. Remove it.
# (Root 1 is HKEY_CURRENT_USER; "-" removes the whole key.)
msibuild "$OUT" -q "CREATE TABLE \`RemoveRegistry\` (\`RemoveRegistry\` CHAR(72) NOT NULL, \`Root\` SHORT NOT NULL, \`Key\` CHAR(255) NOT NULL LOCALIZABLE, \`Name\` CHAR(255) LOCALIZABLE, \`Component_\` CHAR(72) NOT NULL PRIMARY KEY \`RemoveRegistry\`)" 2>/dev/null || true
msibuild "$OUT" -q "INSERT INTO \`RemoveRegistry\` (\`RemoveRegistry\`,\`Root\`,\`Key\`,\`Name\`,\`Component_\`) VALUES ('OldUserLink',1,'Software\Classes\helm','-','ViewerProtocol')"
echo "built $OUT ($(stat -c %s "$OUT") bytes)"
