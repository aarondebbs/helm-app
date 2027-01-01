#!/usr/bin/env bash
# Build Helm-Server.msi (the Windows server installer) with wixl (msitools) and post-process it with msibuild.
# usage: build-server-msi.sh <version x.y.z> <helm-server-windows-amd64.exe> <output.msi>
set -euo pipefail
VERSION=${1:?version}; EXE=${2:?server exe}; OUT=${3:?output msi}
HERE=$(cd "$(dirname "$0")" && pwd)
[[ $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "version must be x.y.z" >&2; exit 1; }
command -v wixl >/dev/null && command -v msibuild >/dev/null || { echo "install msitools (wixl, msibuild)" >&2; exit 1; }

OUT=$(realpath -m "$OUT")
rm -f "$OUT"
wixl -a x64 -D "VERSION=$VERSION" -D "ServerExe=$EXE" -o "$OUT" "$HERE/server.wxs"

q() { msibuild "$OUT" -q "$1"; }

# wixl leaves the version of the program out, and Helm also replaces its programs without the installer. By its usual rules
# Windows Installer then keeps the program that is there, and removes it with the old version: nothing would be left. So name
# the version, and always copy the files (the a in amus).
q "UPDATE \`File\` SET \`Version\`='$VERSION.0', \`Language\`='1033' WHERE \`File\`='HelmServerExe'"
q "INSERT INTO \`Property\` (\`Property\`,\`Value\`) VALUES ('REINSTALLMODE','amus')"

q "INSERT INTO \`LaunchCondition\` (\`Condition\`,\`Description\`) VALUES ('Installed OR VersionNT >= 603','Helm Server needs Windows 10 / Server 2012 R2 or newer.')"
q "INSERT INTO \`LaunchCondition\` (\`Condition\`,\`Description\`) VALUES ('Privileged','Helm Server must be installed by an administrator.')"

# custom actions (type 3170 = run exe from a directory, deferred, no impersonation, ignore failure)
S="[System64Folder]"
# only Administrators and the service may touch the data and program folders (same rules as the old PowerShell installer)
ACL="/inheritance:r /grant:r *S-1-5-18:(OI)(CI)F *S-1-5-32-544:(OI)(CI)F *S-1-5-19:(OI)(CI)M"
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('AclData',3170,'TARGETDIR','\"${S}icacls.exe\" \"[DATADIR].\" $ACL')"
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('AclProgram',3170,'TARGETDIR','\"${S}icacls.exe\" \"[INSTALLDIR].\" $ACL')"
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('SvcDelayed',3170,'TARGETDIR','\"${S}sc.exe\" config HelmServer start= delayed-auto')"
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('SvcRecovery',3170,'TARGETDIR','\"${S}sc.exe\" failure HelmServer reset= 86400 actions= restart/5000/restart/10000/restart/30000')"
q "INSERT INTO \`CustomAction\` (\`Action\`,\`Type\`,\`Source\`,\`Target\`) VALUES ('CleanRegistry',3170,'TARGETDIR','\"${S}reg.exe\" delete HKLM\\SOFTWARE\\Helm\\Server /f /reg:64')"
# after the files and the service exist (InstallServices 5800), before the service starts (StartServices 5900)
q "INSERT INTO \`InstallExecuteSequence\` (\`Action\`,\`Condition\`,\`Sequence\`) VALUES ('AclData','NOT REMOVE',5810)"
q "INSERT INTO \`InstallExecuteSequence\` (\`Action\`,\`Condition\`,\`Sequence\`) VALUES ('AclProgram','NOT REMOVE',5820)"
q "INSERT INTO \`InstallExecuteSequence\` (\`Action\`,\`Condition\`,\`Sequence\`) VALUES ('SvcDelayed','NOT REMOVE',5830)"
q "INSERT INTO \`InstallExecuteSequence\` (\`Action\`,\`Condition\`,\`Sequence\`) VALUES ('SvcRecovery','NOT REMOVE',5840)"
q "INSERT INTO \`InstallExecuteSequence\` (\`Action\`,\`Condition\`,\`Sequence\`) VALUES ('CleanRegistry','REMOVE=\"ALL\" AND NOT UPGRADINGPRODUCTCODE',3490)"
# Windows reads the tables in the order of their keys, which wixl and msibuild do not always keep.
(cd "$HERE/.." && go run ./tools/msisort "$OUT")
echo "built $OUT ($(stat -c %s "$OUT") bytes)"
