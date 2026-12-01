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
echo "built $OUT ($(stat -c %s "$OUT") bytes)"
