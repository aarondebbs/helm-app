# macOS agent

- Supports macOS 12+, Intel and Apple silicon. Shell, processes, services (launchctl), software, updates (softwareupdate), security scan, logs, power, messages, files.
- Remote screen works through the menu-bar app (needs Screen Recording and Accessibility permission). The app asks for both when it first starts and when someone wants to see the screen; allow them for **HelmMenu** in System Settings -> Privacy & Security. The app updates itself along with the agent, and keeps both permissions. A Mac that comes from a version before 2.1.14 asks once more. Helm Viewer for Mac syncs the clipboard. Not supported: winget.
- Install: *Add a PC -> macOS*. Script: `sudo bash install-macos.sh` (token baked in). Package: run the unsigned `.pkg` with `helm-enroll.conf` next to it (or in `/Users/Shared`). The script installs the agent only; open the package once to add the menu-bar app with the chat window and the remote screen.
- The .pkg is built only on a Mac (`installer/build-pkg.sh`); the GitHub workflow does this on a macOS runner.
- The app and the agent are signed with Helm's own certificate, which is made from the release key (`installer/mac-identity.sh`). macOS does not know it, so it does not replace an Apple developer certificate for Gatekeeper; it keeps the permissions valid from one version to the next.
- Gatekeeper: unsigned pkgs need right-click -> Open (or `sudo installer -pkg ... -target /`).
- Grant **Full Disk Access** to `/usr/local/bin/helm-agent` (System Settings -> Privacy & Security) for complete logs, file access, scans and turning on FileVault.
- Config: `/Library/Application Support/Helm/agent.conf`; LaunchDaemon `com.helm.agent`.
