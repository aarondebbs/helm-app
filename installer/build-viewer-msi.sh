#!/usr/bin/env bash
# Build Helm-Viewer-Setup.msi (the administrator's remote-screen app) with wixl, then add launch conditions with msibuild.
# usage: build-viewer-msi.sh <version x.y.z> <Helm-Viewer.exe> <output.msi>
set -euo pipefail
VERSION=${1:?version}; EXE=${2:?viewer exe}; OUT=${3:?output msi}
HERE=$(cd "$(dirname "$0")" && pwd)
[[ $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "version must be x.y.z" >&2; exit 1; }
command -v wixl >/dev/null && command -v msibuild >/dev/null || { echo "install msitools (wixl, msibuild)" >&2; exit 1; }
q() { msibuild "$OUT" -q "$1"; }
OUT=$(realpath -m "$OUT")
rm -f "$OUT"
wixl -a x64 -D "VERSION=$VERSION" -D "ViewerExe=$EXE" -D "Icon=$HERE/../cmd/helm-viewer/icon.ico" -o "$OUT" "$HERE/viewer.wxs"
msibuild "$OUT" -q "INSERT INTO \`LaunchCondition\` (\`Condition\`,\`Description\`) VALUES ('Installed OR VersionNT >= 603','Helm Viewer needs Windows 8.1 or newer.')"
# A portable copy registers helm:// for its own user, and Windows prefers that to ours even when the copy is gone. Remove it.
# (Root 1 is HKEY_CURRENT_USER; "-" removes the whole key.)
msibuild "$OUT" -q "CREATE TABLE \`RemoveRegistry\` (\`RemoveRegistry\` CHAR(72) NOT NULL, \`Root\` SHORT NOT NULL, \`Key\` CHAR(255) NOT NULL LOCALIZABLE, \`Name\` CHAR(255) LOCALIZABLE, \`Component_\` CHAR(72) NOT NULL PRIMARY KEY \`RemoveRegistry\`)" 2>/dev/null || true
msibuild "$OUT" -q "INSERT INTO \`RemoveRegistry\` (\`RemoveRegistry\`,\`Root\`,\`Key\`,\`Name\`,\`Component_\`) VALUES ('OldUserLink',1,'Software\Classes\helm','-','ViewerProtocol')"
# wixl leaves the version of the program out, and Helm also replaces its programs without the installer. By its usual rules
# Windows Installer then keeps the program that is there, and removes it with the old version: nothing would be left. So name
# the version, and always copy the files (the a in amus).
q "UPDATE \`File\` SET \`Version\`='$VERSION.0', \`Language\`='1033' WHERE \`File\`='HelmViewerExe'"
q "INSERT INTO \`Property\` (\`Property\`,\`Value\`) VALUES ('REINSTALLMODE','amus')"
# The old version goes only once the new one can be rolled back, so an update that fails leaves the old one in place.
q "UPDATE \`InstallExecuteSequence\` SET \`Sequence\`=1501 WHERE \`Action\`='RemoveExistingProducts'"
# The task that keeps it up to date (cmd/helm-viewer/update_windows.go), and the clean-up when it is uninstalled for good.
# Type 3170: a program, run as SYSTEM while files are changed; its failure does not fail the installation.
msibuild "$OUT" -q "CREATE TABLE \`CustomAction\` (\`Action\` CHAR(72) NOT NULL, \`Type\` SHORT NOT NULL, \`Source\` CHAR(72), \`Target\` CHAR(255), \`ExtendedType\` LONG PRIMARY KEY \`Action\`)" >/dev/null 2>&1 || true
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('AddTask',3170,'INSTALLDIR','\"[INSTALLDIR]Helm-Viewer.exe\" --add-task')"
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('CleanTask',3170,'TARGETDIR','\"[System64Folder]schtasks.exe\" /delete /tn \"Helm Viewer update\" /f')"
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('CleanUpdates',3170,'TARGETDIR','\"[System64Folder]cmd.exe\" /c rd /s /q \"[INSTALLDIR]update\"')"
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('CleanTries',3170,'TARGETDIR','\"[System64Folder]reg.exe\" delete \"HKLM\SOFTWARE\Helm Viewer\" /f /reg:64')"
q "INSERT INTO \`InstallExecuteSequence\` (\`Action\`,\`Condition\`,\`Sequence\`) VALUES ('AddTask','NOT REMOVE',5850)"
n=3490
for a in CleanTask CleanUpdates CleanTries; do
  q "INSERT INTO \`InstallExecuteSequence\` (\`Action\`,\`Condition\`,\`Sequence\`) VALUES ('$a','REMOVE=\"ALL\" AND NOT UPGRADINGPRODUCTCODE',$n)"; n=$((n+1))
done
# Windows reads the tables in the order of their keys, which wixl and msibuild do not always keep.
(cd "$HERE/.." && go run ./tools/msisort "$OUT")
echo "built $OUT ($(stat -c %s "$OUT") bytes)"
