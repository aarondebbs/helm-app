# Installing and updating Helm Cloud

Everything about getting the server running, adding PCs, updating and building from source. The short version is in the [README](../README.md).

Every release at <https://github.com/aarondebbs/helm-app/releases> carries the server for Windows and Linux, the agents and
installers, a signed `helm-release.json`, and a release log (what changed). You pick the version.

## Windows Server (2016 or newer) or Windows 10/11

Download **[Helm-Server.msi](https://github.com/aarondebbs/helm-app/releases/latest/download/Helm-Server.msi)** and run it
as an administrator (double-click, or `msiexec /i Helm-Server.msi /qn` for a silent install). It:

1. installs the program to `C:\Program Files\Helm Server` and keeps data in `C:\ProgramData\Helm`, locked to Administrators and the service,
2. creates the **HelmServer** Windows service (starts at boot, restarts itself if it stops, listens on `127.0.0.1:8787` only),
3. adds **Helm > Helm server setup** to the Start menu.

Then open **Helm server setup** from the Start menu once. It asks for an administrator password (hidden as you type),
prints the authenticator key to add to your app, and restarts the service. Open `http://127.0.0.1:8787` on that PC.
Uninstalling keeps your data; delete `C:\ProgramData\Helm` yourself to remove it.

Prefer a script? `Install-HelmServer.ps1` (same release) does the same from PowerShell and also lets you pick a version.
Its options: `-Version v0.15.0` (exact version) · `-Version latest` · `-List` · `-Listen 0.0.0.0:8787` (also opens the firewall) ·
`-Repo owner/name` · `-IncludePrerelease` · `-Uninstall` (`-PurgeData` deletes data too). Do not use both on one PC.

To publish it on the internet over HTTPS, install Tailscale on the server and run `tailscale funnel --bg 8787`.

## Raspberry Pi / Linux

```bash
sudo mkdir -p /opt/helm /var/lib/helm
# latest release; use helm-server-linux-amd64 on Intel/AMD, or replace "latest/download" with "download/v2.0.0" for an exact version
sudo curl -fL -o /opt/helm/helm-server https://github.com/aarondebbs/helm-app/releases/latest/download/helm-server-linux-arm64
sudo chmod 0755 /opt/helm/helm-server && sudo ln -sf /opt/helm/helm-server /usr/local/bin/helm-server
sudo curl -fL -o /etc/systemd/system/helm-server.service https://raw.githubusercontent.com/aarondebbs/helm-app/main/deploy/helm-server.service
sudo useradd --system --home /var/lib/helm --shell /usr/sbin/nologin helm; sudo chown -R helm:helm /opt/helm /var/lib/helm
sudo -u helm helm-server init-admin -data /var/lib/helm     # creates the admin and shows the authenticator key
sudo systemctl daemon-reload && sudo systemctl enable --now helm-server
```

## Updates and choosing a version later

Every Helm Cloud installs from the same public repository, so there is nothing to enter. In the console open **Settings →
Updates**: it shows the logo and the exact version you run, checks for a new version every hour, and under **Versions and
release logs** lists every release with its real change log. Each has **Install** (newer) or **Roll back to this** (older).
A backup is taken first, the file is verified against the release signature, and the server restarts by itself (PCs
reconnect within seconds). **Update PCs now** rolls the new agent out; PCs verify the signature before swapping.

When this server runs 2.0.7 or later, an update is tried once before it is installed, and undone when the new version stops
three times in a row or does not answer within five minutes: the server goes back to the previous version and raises an
alert. Agents do the same when the new agent does not start, keeps stopping or cannot reach the server for 30 minutes: Mac
and Linux from 2.0.7 on, Windows from 2.1.10 on. On Windows the previous agent watches the new one from outside, so it also
helps when an antivirus program removes the new file. An agent can only undo updates that start from one of these versions.
From 2.1.12 on, time in which the previous agent could not reach the server either does not count, so a good update stays
when your server is off for a while.

On a Mac the agent also updates the Helm app in the menu bar, which has the chat window and the screen capture. It does so
from 2.1.14 on, within about ten minutes after the new agent has connected, while someone is signed in and no remote screen
or chat is in use. The app comes out of the signed Mac package of the same version. When it does not stay open, the one
before is put back.

### Try new agents on a test PC first

Under **Settings → Updates → Try new versions on a test PC first**, choose one or more PCs of your own. A new agent then
goes to them first, and every other PC stays on the version it runs. *The other PCs follow* decides what happens next:

* **When I press Release** (the usual way): when the new agent has run well for an hour, you get an alert, and the other PCs
  wait until you press **Release**.
* **After 1 hour, 24 hours or 3 days without problems**: the other PCs follow by themselves.

"Runs well" means that the PC stayed connected for at least 30 minutes, the agent did not keep restarting, and it answered a
full inventory at the end. If the test PC goes back to the version before, or the agent keeps restarting or stops answering,
the version is stopped and you get an alert. The next version starts over. A released version is stopped as well when two PCs
take it back.

Without a test PC, new agents go to all PCs at once. **Update agent now** on a PC always installs the newest version there,
tested or not, and an installer that you download always contains the newest agent. PCs never get an agent version that this
server has just taken back itself.

Rolling back is safe for the program but an older version may not understand data a newer one saved; restore the
automatic backup (Settings, Backups) if something looks wrong.

## Publishing your own releases

Fork the repository, add the contents of `keys/release.key` as the repository secret `HELM_RELEASE_KEY` (create one with
`go run ./cmd/helm-sign keygen -out keys/release.key`; keep it private). Releases then build **automatically**: bump
`VERSION` and the top entry of `internal/server/web/changelog.js` and push to `main`. The workflow builds and tests
everything, signs it and publishes the release, using that changelog entry as the release notes. You can also run
**Actions → release** by hand with a tag such as `v2.0.2`. Settings in the console read from `aarondebbs/helm-app`;
a fork changes `officialRepo` in `internal/server/server.go`.


## Install from a build you made yourself

```
scp -r out deploy pi@raspberrypi:~/helm && ssh pi@raspberrypi
cd ~/helm && sudo ./deploy/install-server.sh
sudo -u helm /usr/local/bin/helm-server init-admin -data /var/lib/helm   # password + prints the 2FA setup key
sudo systemctl enable --now helm-server
sudo tailscale funnel --bg 8787                                          # https://<pi>.<tailnet>.ts.net
```

The server listens on `127.0.0.1:8787` only; Funnel provides HTTPS. Open the Funnel URL, sign in.
Forgot something? `helm-server reset-password -data …` / `reset-2fa -data …` (needs shell access to the Pi).

## Updates without GitHub

Bump `VERSION`, run `./build.sh`, copy `out/server-data/.` over `/var/lib/helm/`.

## Add a PC

Console → **Download agent**, choose Windows, Linux or macOS, and create the one-PC installer. On the PC, in an
**elevated** prompt:

```
msiexec /i https://<pi>.<tailnet>.ts.net/dl/Helm-Agent.msi /qn SERVER=https://<pi>.<tailnet>.ts.net TOKEN=hlm_…
```

The page shows the exact command for each OS and waits for the PC to appear. Optional `CONSENT=prompt_if_present|always_prompt|unattended`.
The token is deleted from the PC after use. The PC then waits for onboarding (see *Plans, onboarding and tokens*).

Remote-screen consent (default `prompt_if_present`): if someone is using the PC they get an Allow/Deny prompt and a banner
while you are connected. At the sign-in or lock screen, or when nobody has touched the mouse or keyboard for 5 minutes, it connects
directly. An administrator can also choose *Connect now* instead of waiting for the answer. With `always_prompt` the person at the
PC always decides; with `unattended` nobody is asked. Terminal and file access
do **not** prompt – they are admin functions that run as SYSTEM.

## Linux agent (Debian, Ubuntu, Raspberry Pi OS)

In the console open **Add a PC**, create a token and run the shown Linux command on the machine, e.g.
`curl -fsSL https://<your-helm>/dl/install-linux.sh | sudo bash -s -- --server https://<your-helm> --token <token>`.
Alternatively install `helm-agent-linux-<arch>.deb` (from `/dl/`) and run
`sudo helm-agent configure --server https://<your-helm> --token <token> && sudo systemctl enable --now helm-agent`.
The agent runs as a systemd service (root), self-updates (signed) and appears under Devices for approval.
Supported: inventory, processes, systemd services, journal logs, apt updates, terminal, files, power, messages (`wall`),
script runs (bash), backup copies (to a network share only with the `cifs-utils` package), security scan (dpkg software vs CVEs, listening ports, ~10 hardening checks, pending apt updates),
and software deployment (apt package names or uploaded `.deb`). Not available on Linux: remote screen, RDP tunnel, winget.
CVE matching uses upstream versions of Debian packages; distributions backport fixes, so results are "potentially affected"
and noisier than on Windows. Uninstall from the console (*Tools → Uninstall agent*) or `sudo apt purge helm-agent`.

## macOS agent

See [MACOS.md](MACOS.md). Add a PC -> macOS gives a personalised script or a .pkg plus `helm-enroll.conf`.

## Build

Needs Go ≥ 1.24, `wixl`/`msibuild` (package `msitools`) for the MSI.

```
./build.sh            # version from ./VERSION
```

Produces `out/`:

| path | what |
|---|---|
| `out/helm-server-linux-arm64` | server for the Pi (`-amd64` also built) |
| `out/server-data/dist/Helm-Agent.msi` | the installer (served at `/dl/Helm-Agent.msi`) |
| `out/server-data/releases/windows-*/` | signed binaries for agent self-update |
| `out/agent/*.exe` | raw agents |
| `keys/release.key` | **update-signing key. Keep private, back it up.** Created on first build. |

The matching public key is compiled into every agent. If you lose the key you must re-install the MSI on every PC;
if someone steals it they can push code to every PC.
