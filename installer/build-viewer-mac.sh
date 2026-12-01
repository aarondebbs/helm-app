#!/bin/bash
# Builds "Helm Viewer.app" for macOS from a universal binary. Usage: build-viewer-mac.sh <version> <binary> <output.zip>
# The app is a small AppleScript applet that registers helm:// links and starts the viewer program inside it.
set -euo pipefail
VERSION="$1"; BIN="$2"; OUT="$3"
WORK="$(mktemp -d)"; APP="$WORK/Helm Viewer.app"
cat > "$WORK/launch.applescript" <<'AS'
on run
	my start("")
end run
on open location theURL
	my start(theURL)
end open location
on start(theURL)
	set bin to (POSIX path of (path to me)) & "Contents/Resources/helm-viewer"
	do shell script quoted form of bin & " " & quoted form of theURL & " > /dev/null 2>&1 &"
end start
AS
osacompile -o "$APP" "$WORK/launch.applescript"
cp "$BIN" "$APP/Contents/Resources/helm-viewer"
chmod +x "$APP/Contents/Resources/helm-viewer"
PL="$APP/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleName Helm Viewer" "$PL" 2>/dev/null || /usr/libexec/PlistBuddy -c "Add :CFBundleName string Helm Viewer" "$PL"
/usr/libexec/PlistBuddy -c "Add :CFBundleIdentifier string app.helm.viewer" "$PL" 2>/dev/null || /usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier app.helm.viewer" "$PL"
/usr/libexec/PlistBuddy -c "Add :CFBundleShortVersionString string $VERSION" "$PL" 2>/dev/null || /usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $VERSION" "$PL"
/usr/libexec/PlistBuddy -c "Add :CFBundleURLTypes array" -c "Add :CFBundleURLTypes:0 dict" -c "Add :CFBundleURLTypes:0:CFBundleURLName string Helm remote screen" -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes array" -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes:0 string helm" "$PL"
# A signature of the "ad hoc" kind: it is not from a registered developer, so the first start needs right-click > Open.
codesign --force --deep -s - "$APP"
ditto -c -k --keepParent "$APP" "$OUT"
rm -rf "$WORK"
