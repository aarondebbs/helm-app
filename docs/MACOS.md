# macOS agent

**Status: written and unit-tested for parsers only. It has not been run on a real Mac.** Expect fixes.

- Supports macOS 12+, Intel and Apple silicon. Shell, processes, services (launchctl), software, updates (softwareupdate), security scan, logs, power, messages, files.
- Remote screen works through the menu-bar app (needs Screen Recording and Accessibility permission). The agent's automatic update does not replace that app: open the new `.pkg` to update it, then check that both permissions are still on. Helm Viewer for Mac syncs the clipboard. Not supported: winget.
- Install: *Add a PC -> macOS*. Script: `sudo bash install-macos.sh` (token baked in). Package: run the unsigned `.pkg` with `helm-enroll.conf` next to it (or in `/Users/Shared`).
- The .pkg is built only on a Mac (`installer/build-pkg.sh`); the GitHub workflow does this on a macOS runner.
- Gatekeeper: unsigned pkgs need right-click -> Open (or `sudo installer -pkg ... -target /`).
- Grant **Full Disk Access** to `/usr/local/bin/helm-agent` (System Settings -> Privacy & Security) for complete logs, file access, scans and turning on FileVault.
- Config: `/Library/Application Support/Helm/agent.conf`; LaunchDaemon `com.helm.agent`.
